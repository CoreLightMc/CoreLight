package server

import (
	"math"
	"math/rand/v2"
	"strings"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

const (
	itemSize    = 0.25
	itemGravity = 0.04
	itemDrag    = 0.02
	itemLife    = 5 * 60 * TicksPerSecond
	neverAge    = math.MinInt16 // how the game saves an item that stays
)

// DroppedItem is an item lying in a world.
type DroppedItem struct {
	body
	stack item.Stack
	life  int // ticks until it's gone, -1 for never
	delay int // ticks until it can be picked up, -1 for never
	harm  float64
}

// DropItem puts an item in the world. It's nil if there's nothing to drop. With motion nil it hops a little, as from a broken block.
func (w *World) DropItem(pos Vec3, s item.Stack, motion *Vec3) *DroppedItem {
	if s.Empty() {
		return nil
	}
	m := Vec3{X: rand.Float64()*0.2 - 0.1, Y: 0.2, Z: rand.Float64()*0.2 - 0.1}
	if motion != nil {
		m = *motion
	}
	d := w.newItem(pos, s, m)
	if !w.spawn(d) {
		return nil
	}
	w.noteMove(nil, d.col, item.Stack{}, s)
	emit(w, &ItemSpawnEvent{Item: d})
	return d
}

func (w *World) newItem(pos Vec3, s item.Stack, motion Vec3) *DroppedItem {
	d := &DroppedItem{body: w.newBody("minecraft:item", "Item", Location{Pos: pos}, itemSize, itemSize, itemGravity, itemDrag), stack: s, life: itemLife, delay: 10}
	d.up, d.motion, d.goods = itemSize/2, motion, true
	return d
}

// throw drops an item from the player's hands, forwards.
func (p *Player) throw(s item.Stack) {
	l := p.loc
	yaw, pitch := l.Yaw*math.Pi/180, l.Pitch*math.Pi/180
	motion := Vec3{X: -math.Sin(yaw) * math.Cos(pitch) * 0.4, Y: -math.Sin(pitch) * 0.4, Z: math.Cos(yaw) * math.Cos(pitch) * 0.4}
	p.swing()
	if d := l.World.DropItem(Vec3{X: l.Pos.X, Y: l.Pos.Y + 1.3, Z: l.Pos.Z}, s, &motion); d != nil {
		d.delay = 40
		p.exchange(d.col)
	}
}

// Remove takes it out of the world.
func (d *DroppedItem) Remove() {
	if !d.removed && d.col != nil {
		d.w.noteMove(nil, d.col, d.stack, item.Stack{}) // a plugin may give it to someone
	}
	d.body.Remove()
}

// Item is what lies there.
func (d *DroppedItem) Item() item.Stack { return d.stack }

// SetPickupDelay sets after how many ticks players can take the item; -1 for never.
func (d *DroppedItem) SetPickupDelay(ticks int) { d.delay = ticks }

// SetLife sets after how many ticks the item disappears; -1 for never.
func (d *DroppedItem) SetLife(ticks int) { d.life = ticks; d.changed() }

// SetCount changes the size of the stack.
func (d *DroppedItem) SetCount(n int) {
	if n <= 0 {
		d.Remove()
	} else if !d.removed {
		d.stack.Count = n
		d.changed()
		d.w.s.send(d.col.watching(), packet.ActorEventPacket_Create(d.id, types.ActorEvent_ITEM_ENTITY_MERGE, int64(n), nil))
	}
}

func (d *DroppedItem) addPackets(proto int64) []packet.Packet {
	m := d.motion
	flags := int64(1)<<types.EntityMetadataFlags_AFFECTED_BY_GRAVITY | int64(1)<<types.EntityMetadataFlags_HAS_COLLISION
	return []packet.Packet{packet.AddItemActorPacket_Create(d.id, d.id, looseItem(proto, d.stack), d.shown(d.pos), &m, map[int64]types.MetadataProperty{
		types.EntityMetadataProperties_FLAGS:               types.NewLongMetadataProperty(flags),
		types.EntityMetadataProperties_BOUNDING_BOX_HEIGHT: types.NewFloatMetadataProperty(itemSize),
		types.EntityMetadataProperties_BOUNDING_BOX_WIDTH:  types.NewFloatMetadataProperty(itemSize),
		types.EntityMetadataProperties_SCALE:               types.NewFloatMetadataProperty(1),
	}, false)}
}

func (d *DroppedItem) tick() {
	moved, ok := d.fly()
	if !ok {
		return
	}
	d.broadcast()
	if d.burn(); d.removed {
		return
	}
	if d.delay > 0 {
		d.delay--
	}
	if moved && d.w.now%2 == 0 && d.merge() {
		return
	}
	if d.life >= 0 {
		if d.life--; d.life <= 0 {
			if emit(d.w, &ItemDespawnEvent{Item: d}).Cancelled() {
				d.life = itemLife
			} else {
				d.Remove()
				return
			}
		}
	}
	if d.delay != 0 {
		return
	}
	d.w.playersNear(d.pos, 2, func(p *Player) bool {
		if v := p.loc.Pos; p.touchable(d.w) && math.Abs(v.X-d.pos.X) < 1.3+itemSize/2 && math.Abs(v.Z-d.pos.Z) < 1.3+itemSize/2 &&
			d.pos.Y < v.Y+2.3 && d.pos.Y+itemSize > v.Y-0.5 {
			d.pickUp(p)
		}
		return !d.removed
	})
}

// hurt destroys the item after a while.
func (d *DroppedItem) hurt(n float64) {
	if d.harm += n; d.harm >= 5 {
		d.Remove()
	}
}

// burn is what lava and fire do to it.
func (d *DroppedItem) burn() {
	at := blockAt(Vec3{X: d.pos.X, Y: d.pos.Y + 0.05, Z: d.pos.Z})
	switch id := d.w.loaded(at); {
	case id == block.Missing || id == block.Air() || strings.HasPrefix(d.stack.Name, "minecraft:netherite_") || d.stack.Name == "minecraft:ancient_debris":
	case id.Lava():
		d.hurt(4)
	case id.Fire() || id.Name() == "minecraft:cactus":
		d.hurt(1)
	default:
		return
	}
}

// touchable tells whether the player can pick things up here.
func (p *Player) touchable(w *World) bool {
	return p.joined.Load() && !p.closed.Load() && !p.dead && p.mode != Spectator && p.loc.World == w
}

// merge puts the item together with an equal one nearby. It returns true if this one is gone.
func (d *DroppedItem) merge() bool {
	if d.delay < 0 || d.life < 0 || d.stack.Count >= d.stack.MaxCount() {
		return false
	}
	at := blockAt(d.pos)
	for x := (at.X - 1) >> 4; x <= (at.X+1)>>4; x++ {
		for z := (at.Z - 1) >> 4; z <= (at.Z+1)>>4; z++ {
			c := d.w.chunks[world.ChunkPos{X: x, Z: z}]
			if c == nil {
				continue
			}
			for _, e := range c.entities {
				const near = itemSize + 0.5
				o, ok := e.(*DroppedItem)
				if !ok || o == d || o.delay < 0 || o.life < 0 || math.Abs(o.pos.X-d.pos.X) > near || math.Abs(o.pos.Y-d.pos.Y) > near ||
					math.Abs(o.pos.Z-d.pos.Z) > near || !o.stack.SameType(d.stack) || o.stack.Count+d.stack.Count > d.stack.MaxCount() {
					continue
				}
				from, into := d, o
				if d.stack.Count > o.stack.Count {
					from, into = o, d
				}
				into.delay, into.life = max(into.delay, from.delay), max(into.life, from.life)
				n := into.stack.Count + from.stack.Count
				from.col.join(into.col)
				from.Remove()
				into.SetCount(n)
				return from == d
			}
		}
	}
	return false
}

func (d *DroppedItem) pickUp(p *Player) {
	into := p.inv
	if p.offHand.Item(0).SameType(d.stack) && p.offHand.Room(d.stack) > 0 {
		into = p.offHand
	}
	fits := into.Room(d.stack) > 0
	if !fits && p.mode != Creative {
		return
	}
	if emit(p, &PlayerPickupItemEvent{Player: p, Item: d}).Cancelled() || d.removed {
		return
	}
	p.s.send(d.col.watching(), packet.TakeItemActorPacket_Create(p.id, d.id))
	pos, s, c := d.pos, d.stack, d.col
	d.Remove()
	p.exchange(c)
	left := into.Add(s)
	if p.mode != Creative {
		for _, s := range left {
			d.w.DropItem(pos, s, &Vec3{})
		}
	}
}

// ---- saving

func loadItem(w *World, t *nbt.Compound, at Location) Entity {
	s, _, err := item.Load(t.GetCompoundTag("Item"))
	if err != nil || s.Empty() {
		return nil
	}
	motion, _ := vecTag(t, "Motion")
	d := w.newItem(at.Pos, s, motion)
	if age := int(t.GetShort("Age")); age == neverAge {
		d.life = -1
	} else {
		d.life = max(1, itemLife-age)
	}
	d.delay = max(-1, int(t.GetShort("PickupDelay")))
	return d
}

func (d *DroppedItem) save() *nbt.Compound {
	t := d.body.save()
	if d.tag == nil {
		t.SetString("Owner", "").SetString("Thrower", "").SetShort("Health", 5)
	}
	age := itemLife - d.life
	if d.life < 0 {
		age = neverAge
	}
	return t.SetTag("Item", d.stack.Save(-1)).SetShort("Age", int64(max(age, neverAge))).SetShort("PickupDelay", int64(d.delay))
}
