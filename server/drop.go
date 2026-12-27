package server

import (
	"math"
	"math/rand/v2"
	"slices"

	"apex/block"
	"apex/item"
	"apex/nbt"
	"apex/protocol"
	"apex/world"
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
	w        *World
	col      *column
	id       int64
	stack    item.Stack
	pos      Vec3 // the middle of its bottom
	motion   Vec3
	sentAt   Vec3
	sent     Vec3 // motion
	onGround bool
	removed  bool

	life  int // ticks until it's gone, -1 for never
	delay int // ticks until it can be picked up, -1 for never
	tag   *nbt.Compound
}

// DropItem puts an item in the world. It's nil if there's nothing to drop. With motion nil it hops a little, as from a broken block.
func (w *World) DropItem(pos Vec3, s item.Stack, motion *Vec3) *DroppedItem {
	if s.Empty() || w.closed || !finite(pos.X, pos.Y, pos.Z) {
		return nil
	}
	m := Vec3{X: rand.Float64()*0.2 - 0.1, Y: 0.2, Z: rand.Float64()*0.2 - 0.1}
	if motion != nil {
		m = *motion
	}
	d := w.newItem(pos, s, m)
	w.column(blockAt(pos).Chunk()).OtherChanged = true
	w.place(d)
	Call(w.s, &ItemSpawnEvent{Item: d})
	return d
}

func (w *World) newItem(pos Vec3, s item.Stack, motion Vec3) *DroppedItem {
	d := &DroppedItem{w: w, id: w.s.nextEntity, stack: s, pos: pos, motion: motion, sentAt: pos, sent: motion, life: itemLife, delay: 10}
	w.s.nextEntity++
	return d
}

// place adds a new item to its chunk, which must be loaded.
func (w *World) place(d *DroppedItem) {
	d.col = w.chunks[blockAt(d.pos).Chunk()]
	d.col.items[d] = struct{}{}
	w.items[d] = struct{}{}
	w.s.sendFor(d.col.watching(), d.addPackets)
}

// throw drops an item from the player's hands, forwards.
func (p *Player) throw(s item.Stack) {
	l := p.loc
	yaw, pitch := l.Yaw*math.Pi/180, l.Pitch*math.Pi/180
	motion := Vec3{X: -math.Sin(yaw) * math.Cos(pitch) * 0.4, Y: -math.Sin(pitch) * 0.4, Z: math.Cos(yaw) * math.Cos(pitch) * 0.4}
	p.swing()
	if d := l.World.DropItem(Vec3{X: l.Pos.X, Y: l.Pos.Y + 1.3, Z: l.Pos.Z}, s, &motion); d != nil {
		d.delay = 40
	}
}

// ID is the number of the item's entity.
func (d *DroppedItem) ID() int64 { return d.id }

// Item is what lies there.
func (d *DroppedItem) Item() item.Stack { return d.stack }

// Location is where it lies.
func (d *DroppedItem) Location() Location { return Location{World: d.w, Pos: d.pos} }

// Removed tells whether it's gone.
func (d *DroppedItem) Removed() bool { return d.removed }

// SetPickupDelay sets after how many ticks players can take the item; -1 for never.
func (d *DroppedItem) SetPickupDelay(ticks int) { d.delay = ticks }

// SetLife sets after how many ticks the item disappears; -1 for never.
func (d *DroppedItem) SetLife(ticks int) { d.life = ticks; d.col.OtherChanged = true }

// SetCount changes the size of the stack.
func (d *DroppedItem) SetCount(n int) {
	if n <= 0 {
		d.Remove()
	} else if !d.removed {
		d.stack.Count = n
		d.col.OtherChanged = true
		d.w.s.send(d.col.watching(), protocol.ActorEventPacket_Create(d.id, protocol.ActorEvent_ITEM_ENTITY_MERGE, int64(n), nil))
	}
}

// Remove takes the item out of the world.
func (d *DroppedItem) Remove() {
	if d.removed {
		return
	}
	d.w.s.send(d.col.watching(), protocol.RemoveActorPacket_Create(d.id))
	d.col.OtherChanged = true
	d.forget()
}

func (d *DroppedItem) forget() {
	d.removed = true
	delete(d.col.items, d)
	delete(d.w.items, d)
}

func (d *DroppedItem) shown(v Vec3) Vec3 { return Vec3{X: v.X, Y: v.Y + itemSize/2, Z: v.Z} }

func (d *DroppedItem) addPackets(proto int64) []protocol.Packet {
	m := d.motion
	flags := int64(1)<<protocol.EntityMetadataFlags_AFFECTED_BY_GRAVITY | int64(1)<<protocol.EntityMetadataFlags_HAS_COLLISION
	return []protocol.Packet{protocol.AddItemActorPacket_Create(d.id, d.id, looseItem(proto, d.stack), d.shown(d.pos), &m, map[int64]protocol.MetadataProperty{
		protocol.EntityMetadataProperties_FLAGS:               protocol.NewLongMetadataProperty(flags),
		protocol.EntityMetadataProperties_BOUNDING_BOX_HEIGHT: protocol.NewFloatMetadataProperty(itemSize),
		protocol.EntityMetadataProperties_BOUNDING_BOX_WIDTH:  protocol.NewFloatMetadataProperty(itemSize),
		protocol.EntityMetadataProperties_SCALE:               protocol.NewFloatMetadataProperty(1),
	}, false)}
}

// watching returns the players in the game who have the chunk.
func (c *column) watching() []*Player {
	var out []*Player
	for p := range c.viewers {
		if p.Online() {
			out = append(out, p)
		}
	}
	return out
}

func (p *Player) showItems(c *column) {
	for d := range c.items {
		p.Send(d.addPackets(p.Protocol())...)
	}
}

func (p *Player) hideItems(c *column) {
	for d := range c.items {
		p.Send(protocol.RemoveActorPacket_Create(d.id))
	}
}

// ---- movement

type box struct{ min, max Vec3 }

func itemBox(v Vec3) box {
	const h = itemSize / 2
	return box{Vec3{X: v.X - h, Y: v.Y, Z: v.Z - h}, Vec3{X: v.X + h, Y: v.Y + itemSize, Z: v.Z + h}}
}

// obstacles returns the blocks that touch a box. ok is false if a chunk there isn't loaded.
func (w *World) obstacles(b box) (out []box, ok bool) {
	lo, hi := blockAt(b.min), blockAt(b.max)
	for x := lo.X; x <= hi.X; x++ {
		for z := lo.Z; z <= hi.Z; z++ {
			c := w.chunks[world.BlockPos{X: x, Z: z}.Chunk()]
			if c == nil {
				return nil, false
			}
			for y := max(lo.Y, world.MinY); y <= min(hi.Y, world.MaxY-1); y++ {
				if id := c.Block(uint8(x&15), y, uint8(z&15), 0); id != block.Air() {
					if h := id.Height(); h > 0 {
						fx, fy, fz := float64(x), float64(y), float64(z)
						out = append(out, box{Vec3{X: fx, Y: fy, Z: fz}, Vec3{X: fx + 1, Y: fy + h, Z: fz + 1}})
					}
				}
			}
		}
	}
	return out, true
}

// clip shortens a way along one axis so that it ends at a wall. The other two axes tell whether the wall is in the way.
func clip(way, min, max, wallMin, wallMax float64, inTheWay bool) float64 {
	const e = 1e-7
	switch {
	case !inTheWay:
	case way > 0 && max <= wallMin+e:
		return math.Min(way, math.Max(0, wallMin-max))
	case way < 0 && min >= wallMax-e:
		return math.Max(way, math.Min(0, wallMax-min))
	}
	return way
}

func overlap(aMin, aMax, bMin, bMax float64) bool { return aMin < bMax-1e-7 && aMax > bMin+1e-7 }

// move is one tick of flying and falling. It returns whether the item has moved.
func (d *DroppedItem) move() bool {
	d.motion.Y = d.motion.Y*(1-itemDrag) - itemGravity
	d.motion.X *= 1 - itemDrag
	d.motion.Z *= 1 - itemDrag
	b, way := itemBox(d.pos), d.motion
	sweep := box{Vec3{X: b.min.X + math.Min(0, way.X), Y: b.min.Y + math.Min(0, way.Y), Z: b.min.Z + math.Min(0, way.Z)},
		Vec3{X: b.max.X + math.Max(0, way.X), Y: b.max.Y + math.Max(0, way.Y), Z: b.max.Z + math.Max(0, way.Z)}}
	walls, ok := d.w.obstacles(sweep)
	if !ok { // the land there isn't loaded: wait
		d.motion = Vec3{}
		return false
	}
	for _, o := range walls {
		way.Y = clip(way.Y, b.min.Y, b.max.Y, o.min.Y, o.max.Y, overlap(b.min.X, b.max.X, o.min.X, o.max.X) && overlap(b.min.Z, b.max.Z, o.min.Z, o.max.Z))
	}
	b.min.Y, b.max.Y = b.min.Y+way.Y, b.max.Y+way.Y
	for _, o := range walls {
		way.X = clip(way.X, b.min.X, b.max.X, o.min.X, o.max.X, overlap(b.min.Y, b.max.Y, o.min.Y, o.max.Y) && overlap(b.min.Z, b.max.Z, o.min.Z, o.max.Z))
	}
	b.min.X, b.max.X = b.min.X+way.X, b.max.X+way.X
	for _, o := range walls {
		way.Z = clip(way.Z, b.min.Z, b.max.Z, o.min.Z, o.max.Z, overlap(b.min.Y, b.max.Y, o.min.Y, o.max.Y) && overlap(b.min.X, b.max.X, o.min.X, o.max.X))
	}
	d.onGround = way.Y != d.motion.Y && d.motion.Y < 0
	if way.X != d.motion.X {
		d.motion.X = 0
	}
	if way.Y != d.motion.Y {
		d.motion.Y = 0
	}
	if way.Z != d.motion.Z {
		d.motion.Z = 0
	}
	if d.onGround {
		d.motion.X *= 0.6
		d.motion.Z *= 0.6
	}
	for _, m := range []*float64{&d.motion.X, &d.motion.Z} {
		if math.Abs(*m) < 0.001 {
			*m = 0
		}
	}
	d.pos = Vec3{X: d.pos.X + way.X, Y: d.pos.Y + way.Y, Z: d.pos.Z + way.Z}
	return way != Vec3{}
}

func (w *World) tickItems() {
	if len(w.items) == 0 {
		return
	}
	players := slices.DeleteFunc(w.Players(), func(p *Player) bool { return p.mode == Spectator })
	for d := range w.items {
		if !d.removed {
			d.tick(players)
		}
	}
}

func (d *DroppedItem) tick(players []*Player) {
	moved := d.move()
	if moved {
		if d.pos.Y < world.MinY-16 {
			d.Remove()
			return
		}
		d.changeColumn()
	}
	if to := d.pos; dist2(to, d.sentAt) > 1e-4 || d.sentAt != to && d.motion == (Vec3{}) {
		d.sentAt = to
		var flags int64
		if d.onGround {
			flags = protocol.MoveActorAbsolutePacket_FLAG_GROUND
		}
		d.w.s.send(d.col.watching(), protocol.MoveActorAbsolutePacket_Create(d.id, d.shown(to), 0, 0, 0, flags))
	}
	if dist2(d.motion, d.sent) > 0.0025 || d.sent != d.motion && d.motion == (Vec3{}) {
		d.sent = d.motion
		d.w.s.send(d.col.watching(), protocol.SetActorMotionPacket_Create(d.id, d.motion, 0))
	}
	if d.delay > 0 {
		d.delay--
	}
	if moved && d.w.s.tick%2 == 0 && d.merge() {
		return
	}
	if d.life >= 0 {
		if d.life--; d.life <= 0 {
			if Call(d.w.s, &ItemDespawnEvent{Item: d}).Cancelled() {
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
	for _, p := range players {
		if v := p.loc.Pos; !p.closed && !p.dead && p.loc.World == d.w && math.Abs(v.X-d.pos.X) < 1.3+itemSize/2 && math.Abs(v.Z-d.pos.Z) < 1.3+itemSize/2 &&
			d.pos.Y < v.Y+2.3 && d.pos.Y+itemSize > v.Y-0.5 {
			if d.pickUp(p); d.removed {
				return
			}
		}
	}
}

func (d *DroppedItem) changeColumn() {
	c := d.w.chunks[blockAt(d.pos).Chunk()]
	if c == d.col || c == nil {
		return
	}
	old := d.col
	delete(old.items, d)
	c.items[d] = struct{}{}
	d.col = c
	old.OtherChanged, c.OtherChanged = true, true
	var come []*Player
	for _, p := range c.watching() {
		if _, ok := old.viewers[p]; !ok {
			come = append(come, p)
		}
	}
	d.w.s.sendFor(come, d.addPackets)
	for _, p := range old.watching() {
		if _, ok := c.viewers[p]; !ok {
			p.Send(protocol.RemoveActorPacket_Create(d.id))
		}
	}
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
			for o := range c.items {
				const near = itemSize + 0.5
				if o == d || o.delay < 0 || o.life < 0 || math.Abs(o.pos.X-d.pos.X) > near || math.Abs(o.pos.Y-d.pos.Y) > near ||
					math.Abs(o.pos.Z-d.pos.Z) > near || !o.stack.SameType(d.stack) || o.stack.Count+d.stack.Count > d.stack.MaxCount() {
					continue
				}
				from, into := d, o
				if d.stack.Count > o.stack.Count {
					from, into = o, d
				}
				into.delay, into.life = max(into.delay, from.delay), max(into.life, from.life)
				n := into.stack.Count + from.stack.Count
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
	if Call(p.s, &PlayerPickupItemEvent{Player: p, Item: d}).Cancelled() || d.removed {
		return
	}
	p.s.send(d.col.watching(), protocol.TakeItemActorPacket_Create(p.id, d.id))
	pos, s := d.pos, d.stack
	d.Remove()
	left := into.Add(s)
	if p.mode != Creative {
		for _, s := range left {
			d.w.DropItem(pos, s, &Vec3{})
		}
	}
}

// ---- saving

// takeItems makes the saved items of a chunk real.
func (w *World) takeItems(c *column) {
	c.Entities = slices.DeleteFunc(c.Entities, func(t *nbt.Compound) bool {
		id := t.GetString("identifier")
		if id == "" {
			id = t.GetString("id")
		}
		if id != "Item" && id != "minecraft:item" {
			return false
		}
		s, _, err := item.Load(t.GetCompoundTag("Item"))
		pos, ok := vecTag(t, "Pos")
		if err != nil || s.Empty() || !ok || w.chunks[blockAt(pos).Chunk()] != c {
			return false // leave it as it is
		}
		motion, _ := vecTag(t, "Motion")
		d := w.newItem(pos, s, motion)
		d.tag = t
		if age := int(t.GetShort("Age")); age == neverAge {
			d.life = -1
		} else {
			d.life = max(1, itemLife-age)
		}
		d.delay = max(-1, int(t.GetShort("PickupDelay")))
		w.place(d)
		return true
	})
}

func vecTag(t *nbt.Compound, name string) (v Vec3, ok bool) {
	l := t.GetListTag(name)
	if l == nil || len(l.Values) != 3 {
		return v, false
	}
	for i, to := range []*float64{&v.X, &v.Y, &v.Z} {
		switch n := l.Values[i].(type) {
		case nbt.Float:
			*to = float64(n)
		case nbt.Double:
			*to = float64(n)
		}
	}
	return v, finite(v.X, v.Y, v.Z)
}

func (d *DroppedItem) save() *nbt.Compound {
	t := d.tag.Clone()
	if t == nil {
		t = nbt.NewCompound().SetString("identifier", "Item").SetString("Owner", "").SetString("Thrower", "").SetShort("Health", 5).
			SetTag("Rotation", nbt.NewList(nbt.Float(0), nbt.Float(0)))
	}
	age := itemLife - d.life
	if d.life < 0 {
		age = neverAge
	}
	return t.SetTag("Item", d.stack.Save(-1)).SetShort("Age", int64(max(age, neverAge))).SetShort("PickupDelay", int64(d.delay)).
		SetTag("Pos", nbt.NewList(nbt.Double(d.pos.X), nbt.Double(d.pos.Y), nbt.Double(d.pos.Z))).
		SetTag("Motion", nbt.NewList(nbt.Double(d.motion.X), nbt.Double(d.motion.Y), nbt.Double(d.motion.Z)))
}
