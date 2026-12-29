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

// TNT that burns and will explode.
type TNT struct {
	body
	fuse  int
	water bool // it also breaks blocks in water
}

// EntityPreExplodeEvent is called before the blocks are chosen.
type EntityPreExplodeEvent struct {
	Cancellable
	Entity Entity
	Radius float64
	Blocks bool // whether it breaks blocks
}

// ExplodeEvent is called before an explosion breaks blocks.
type ExplodeEvent struct {
	Cancellable
	World  *World
	Entity Entity // what explodes, or nil
	At     Vec3
	Blocks []world.BlockPos
	Yield  float64 // the chance of a block to drop, in percent
}

func (w *World) newTNT(at Vec3, fuse int) *TNT {
	t := &TNT{body: w.newBody("minecraft:tnt", "PrimedTnt", Location{Pos: at}, 0.98, 0.98, 0.04, 0.02), fuse: fuse}
	t.up, t.heavy = 0.49, true
	return t
}

// SpawnTNT makes burning TNT. The fuse is in ticks; normal is 80.
func (w *World) SpawnTNT(at Vec3, fuse int) *TNT {
	t := w.newTNT(at, fuse)
	if !w.spawn(t) {
		return nil
	}
	return t
}

// ignite makes a block of TNT burn.
func (w *World) ignite(p world.BlockPos, fuse int) {
	id := w.loaded(p)
	w.SetBlock(p, w.left(p))
	t := w.newTNT(Vec3{X: float64(p.X) + 0.5, Y: float64(p.Y), Z: float64(p.Z) + 0.5}, fuse)
	a := rand.Float64()*2*math.Pi - math.Pi
	t.motion = Vec3{X: -math.Sin(a) * 0.02, Y: 0.2, Z: -math.Cos(a) * 0.02}
	t.water = id.Name() == "minecraft:underwater_tnt"
	w.spawn(t)
	w.Sound(p, types.LevelSoundEvent_FUSE)
	w.Update(p)
}

func isTNT(id block.ID) bool {
	n := id.Name()
	return n == "minecraft:tnt" || n == "minecraft:underwater_tnt"
}

func (t *TNT) metadata(proto int64) map[int64]types.MetadataProperty {
	m := t.body.metadata(proto)
	m[types.EntityMetadataProperties_FLAGS] = types.NewLongMetadataProperty(t.flags() | 1<<types.EntityMetadataFlags_IGNITED)
	m[types.EntityMetadataProperties_VARIANT] = types.NewIntMetadataProperty(number(t.water))
	m[types.EntityMetadataProperties_FUSE_LENGTH] = types.NewIntMetadataProperty(int64(t.fuse))
	return m
}

func (t *TNT) tick() {
	if _, ok := t.fly(); !ok {
		return
	}
	if t.fuse--; t.fuse%5 == 0 {
		t.dirty = true
	}
	if t.fuse > 0 {
		t.broadcast()
		return
	}
	w, at := t.w, Vec3{X: t.pos.X, Y: t.pos.Y + 0.49, Z: t.pos.Z}
	t.Remove()
	e := Call(w.s, &EntityPreExplodeEvent{Entity: t, Radius: 4, Blocks: true})
	if !e.Cancelled() {
		w.explode(at, e.Radius, e.Blocks, t.water, t)
	}
}

func loadTNT(w *World, t *nbt.Compound, at Location) Entity {
	fuse := int(t.GetShort("Fuse"))
	if !t.Has("Fuse") {
		fuse = int(t.GetByte("Fuse", 80))
	}
	e := w.newTNT(at.Pos, max(1, fuse))
	e.motion, _ = vecTag(t, "Motion")
	return e
}

func (t *TNT) save() *nbt.Compound { return t.body.save().SetShort("Fuse", int64(t.fuse)) }

// Explode makes an explosion. That of TNT has a radius of 4. Without blocks it only hurts.
func (w *World) Explode(at Vec3, radius float64, blocks bool) {
	w.mine()
	if finite(at.X, at.Y, at.Z, radius) && radius > 0 {
		w.explode(at, math.Min(radius, 32), blocks, false, nil)
	}
}

// blast finds the blocks that an explosion breaks.
func (w *World) blast(at Vec3, radius float64, inWater bool) (out []world.BlockPos) {
	seen := map[world.BlockPos]bool{}
	const rays, step = 16, 0.3
	for i := range rays {
		for j := range rays {
			for k := range rays {
				if i != 0 && i != rays-1 && j != 0 && j != rays-1 && k != 0 && k != rays-1 {
					continue
				}
				way := unit(Vec3{X: float64(i)/(rays-1)*2 - 1, Y: float64(j)/(rays-1)*2 - 1, Z: float64(k)/(rays-1)*2 - 1})
				p := at
				for force := radius * (0.7 + rand.Float64()*0.6); force > 0; force -= step * 0.75 {
					b := blockAt(p)
					id := w.loaded(b)
					if id == block.Missing || b.Y < world.MinY || b.Y >= world.MaxY {
						break
					}
					if id != block.Air() && !(inWater && id.Water()) {
						if force -= (id.Type().BlastResistance + 0.3) * step; force > 0 && !seen[b] {
							seen[b] = true
							out = append(out, b)
						}
					}
					p = Vec3{X: p.X + way.X*step, Y: p.Y + way.Y*step, Z: p.Z + way.Z*step}
				}
			}
		}
	}
	return out
}

// open is how much of a box can be seen from a place, from 0 to 1.
func (w *World) exposed(b box, from Vec3) float64 {
	free, all := 0, 0
	for _, x := range [3]float64{0.05, 0.5, 0.95} {
		for _, y := range [3]float64{0.05, 0.5, 0.95} {
			for _, z := range [3]float64{0.05, 0.5, 0.95} {
				all++
				if _, hit := w.RayBlock(Vec3{X: b.min.X + (b.max.X-b.min.X)*x, Y: b.min.Y + (b.max.Y-b.min.Y)*y, Z: b.min.Z + (b.max.Z-b.min.Z)*z}, from); !hit {
					free++
				}
			}
		}
	}
	return float64(free) / float64(all)
}

func (w *World) explode(at Vec3, radius float64, breaks, inWater bool, by Entity) {
	var blocks []world.BlockPos
	if breaks {
		blocks = w.blast(at, radius, inWater)
	}
	e := Call(w.s, &ExplodeEvent{World: w, Entity: by, At: at, Blocks: blocks, Yield: math.Min(100, 100/radius)})
	if e.Cancelled() {
		return
	}
	size := radius * 2
	impact := func(b box, feet Vec3) (float64, Vec3) {
		far := Distance(feet, at) / size
		if far > 1 {
			return 0, Vec3{}
		}
		f := (1 - far) * w.exposed(b, at)
		way := unit(Vec3{X: feet.X - at.X, Y: feet.Y - at.Y, Z: feet.Z - at.Z})
		return f, Vec3{X: way.X * f, Y: way.Y * f, Z: way.Z * f}
	}
	hurt := func(f float64) float64 { return math.Floor((f*f+f)/2*8*size + 1) }
	for _, p := range w.here() {
		if p.dead || p.mode == Spectator {
			continue
		}
		if f, push := impact(p.box(), p.loc.Pos); f > 0 {
			p.Damage(hurt(f), ByExplosion)
			if p.Alive() && p.loc.World == w && !(p.mode == Creative && p.flying) {
				p.SetMotion(push)
			}
		}
	}
	for _, o := range w.EntitiesNear(at, size+1) {
		b := o.get()
		if o == by || b.removed {
			continue
		}
		f, push := impact(b.box(), b.pos)
		if f <= 0 {
			continue
		}
		switch o := o.(type) {
		case *NPC, *FloatingText:
			continue
		case *Mob:
			o.Damage(hurt(f), ByExplosion)
		case strikable:
			o.struck(nil)
			continue
		case *DroppedItem:
			o.hurt(hurt(f))
		}
		if !b.removed {
			b.SetMotion(Vec3{X: b.motion.X + push.X, Y: b.motion.Y + push.Y, Z: b.motion.Z + push.Z})
		}
	}

	changed := make([]world.BlockPos, 0, len(e.Blocks))
	var lit []world.BlockPos
	for _, p := range e.Blocks {
		id := w.loaded(p)
		if id == block.Missing || id == block.Air() {
			continue
		}
		if isTNT(id) {
			lit = append(lit, p)
			continue
		}
		var items []item.Stack
		if rand.Float64()*100 < e.Yield {
			items = w.drops(p, id, item.Stack{})
		}
		items = append(items, w.contents(p, id)...)
		w.set(p, block.Air())
		w.spill(p, items)
		changed = append(changed, p)
	}
	for _, p := range lit {
		w.ignite(p, 10+rand.IntN(21))
	}
	w.Update(changed...)
	w.s.send(w.watching(blockAt(at)), packet.LevelEventPacket_StandardParticle(types.ParticleIds_HUGE_EXPLODE_SEED, 0, at, 0),
		packet.LevelSoundEventPacket_NonActorSound(types.LevelSoundEvent_EXPLODE, at, false, -1))
}

// ---- fire

// setFire lights the air at a place, if there is some.
func (w *World) setFire(p world.BlockPos) bool {
	if w.loaded(p) != block.Air() {
		return false
	}
	id := block.Of("fire")
	if soulEarth(w.loaded(side(p, block.Down))) {
		id = block.Of("soul_fire")
	}
	w.SetBlock(p, id)
	w.Update(p)
	return true
}

func soulEarth(id block.ID) bool {
	return id != block.Missing && (id.Name() == "minecraft:soul_sand" || id.Name() == "minecraft:soul_soil")
}

func (w *World) burnsAt(p world.BlockPos) bool {
	o := w.loaded(p)
	return o != block.Missing && o.Burns()
}

func (w *World) burnsBeside(p world.BlockPos) bool {
	for f := block.Down; f <= block.East; f++ {
		if w.burnsAt(side(p, f)) {
			return true
		}
	}
	return false
}

// fireChanged is what fire does when something beside it changes.
func (w *World) fireChanged(p world.BlockPos, id block.ID) bool {
	below := w.loaded(side(p, block.Down))
	soul := soulEarth(below)
	if below == block.Missing {
		return false
	}
	if id.Name() == "minecraft:soul_fire" {
		if !soul {
			w.SetBlock(p, block.Air())
		}
		return !soul
	}
	switch {
	case soul:
		w.SetBlock(p, block.Of("soul_fire"))
		return true
	case below.Holds(block.Up) != block.HoldsAll && !w.burnsBeside(p):
		w.SetBlock(p, block.Air())
		return true
	}
	now := id
	for f := block.Up; f <= block.East; f++ {
		now = now.WithBit("minecraft:connection_"+f.String(), w.burnsAt(side(p, f)))
	}
	if now != id {
		w.change(p, now)
	}
	w.Schedule(p, 30+rand.Int64N(11))
	return false
}

// fire burns on, goes out or spreads.
func (w *World) fire(p world.BlockPos, id block.ID) {
	below := w.loaded(side(p, block.Down))
	if below == block.Missing {
		return
	}
	now := id
	if id.Age() < 15 && chance(1, 3) {
		now = id.Grown(id.Age() + 1)
	}
	spreads := true
	if !below.BurnsOn() {
		if now.Age() == 15 {
			if !below.Burns() && chance(1, 4) {
				spreads, now = false, block.Air()
			}
		} else if !w.burnsBeside(p) {
			spreads = false
			if below.Transparent() || now.Age() > 3 {
				now = block.Air()
			}
		}
	}
	if now == block.Air() {
		w.SetBlock(p, now)
		w.Update(p)
		return
	}
	if now != id {
		w.change(p, now)
	}
	w.Schedule(p, 30+rand.Int64N(11))
	if !spreads || !w.s.ticks(id) {
		return
	}
	for f := block.Down; f <= block.East; f++ {
		bound := 300
		if f <= block.Up {
			bound = 350
		}
		w.burn(side(p, f), p, bound, now.Age())
	}
	for y := int32(-1); y <= 4; y++ {
		bound := 100
		if y > 1 {
			bound += int(y-1) * 100
		}
		for x := int32(-1); x <= 1; x++ {
			for z := int32(-1); z <= 1; z++ {
				to := p.Add(x, y, z)
				if x == 0 && y == 0 && z == 0 || w.loaded(to) != block.Air() {
					continue
				}
				most := 0
				for f := block.Down; f <= block.East; f++ {
					if o := w.loaded(side(to, f)); o != block.Missing {
						most = max(most, o.Type().FlameEncouragement)
					}
				}
				if most == 0 {
					continue
				}
				if c := (most + 40 + w.Difficulty()*7) / (now.Age() + 30); c > 0 && rand.IntN(bound) <= c {
					w.spread(to, block.Of("fire").Grown(min(15, now.Age()+rand.IntN(5)>>2)), p)
				}
			}
		}
	}
}

// burn lets fire eat a block, with some luck.
func (w *World) burn(p, fire world.BlockPos, bound, age int) {
	id := w.loaded(p)
	if id == block.Missing || rand.IntN(bound+1) >= id.Type().Flammability {
		return
	}
	if Call(w.s, &BlockBurnEvent{World: w, Pos: p, Block: id, Fire: fire}).Cancelled() || w.loaded(p) != id {
		return
	}
	if isTNT(id) {
		w.ignite(p, 80)
		return
	}
	items := w.contents(p, id)
	if rand.IntN(age+10) < 5 {
		w.SetBlock(p, block.Of("fire").Grown(min(15, age+rand.IntN(5)>>2)))
	} else {
		w.SetBlock(p, block.Air())
	}
	w.spill(p, items)
	w.Update(p)
}

// light uses flint and steel, a fire charge or a burning sword on a block. done is false if the item isn't one.
func (p *Player) light(pos world.BlockPos, id block.ID, face block.Face) (done bool) {
	w, held := p.loc.World, p.HeldItem()
	sword := held.Enchantment(item.FireAspect) > 0
	n := id.Vanilla()
	charge := held.Name == "minecraft:fire_charge"
	if !charge && held.Name != "minecraft:flint_and_steel" && !sword {
		return false
	}
	switch {
	case isTNT(id):
		w.ignite(pos, 80)
	case (n == "campfire" || n == "soul_campfire") && id.Bit("extinguished"):
		if !w.lightCampfire(pos, id, true) {
			return true
		}
	case strings.HasSuffix(n, "candle") || strings.HasSuffix(n, "candle_cake"):
		if id.Bit("lit") {
			return true
		}
		w.change(pos, id.WithBit("lit", true))
	case sword:
		return false
	default:
		at := side(pos, face)
		if at.Y < world.MinY || at.Y >= world.MaxY || w.loaded(at) != block.Air() {
			return true
		}
		e := Call(p.s, &BlockPlaceEvent{Player: p, World: w, Pos: at, Block: block.Of("fire"), Item: held, Against: pos})
		if e.Cancelled() || !p.HeldItem().Equal(held) || !w.setFire(at) {
			return true
		}
	}
	w.Sound(pos, types.LevelSoundEvent_IGNITE)
	if charge {
		p.useUp(held)
	} else if p.mode != Creative {
		p.wearHeld(held.Wear(1))
	}
	return true
}

// lightByShot is a burning arrow that hits a block.
func (w *World) lightByShot(p world.BlockPos) {
	switch id := w.loaded(p); {
	case id == block.Missing:
	case isTNT(id):
		w.ignite(p, 80)
	case (id.Name() == "minecraft:campfire" || id.Name() == "minecraft:soul_campfire") && id.Bit("extinguished"):
		w.lightCampfire(p, id, true)
	}
}

// ---- pressure plates

// PressurePlateUpdateEvent is called when a pressure plate changes. On is whether something stands on it.
type PressurePlateUpdateEvent struct {
	BlockChange
	On []Entity
	By []*Player
}

func plateBox(p world.BlockPos) box {
	v := Vec3{X: float64(p.X), Y: float64(p.Y), Z: float64(p.Z)}
	return box{Vec3{X: v.X + 0.125, Y: v.Y, Z: v.Z + 0.125}, Vec3{X: v.X + 0.875, Y: v.Y + 0.25, Z: v.Z + 0.875}}
}

// press wakes the pressure plates under a box.
func (w *World) press(b box) {
	lo, hi := blockAt(Vec3{X: b.min.X, Y: b.min.Y + 0.001, Z: b.min.Z}), blockAt(Vec3{X: b.max.X, Y: b.min.Y + 0.001, Z: b.max.Z})
	for x := lo.X; x <= hi.X; x++ {
		for z := lo.Z; z <= hi.Z; z++ {
			p := world.BlockPos{X: x, Y: lo.Y, Z: z}
			if id := w.loaded(p); id != block.Missing && id.Plate() && id.Int("redstone_signal") == 0 && plateBox(p).touches(b) {
				w.plate(p, id)
			}
		}
	}
}

func (w *World) plate(p world.BlockPos, id block.ID) {
	in := plateBox(p)
	var players []*Player
	var others []Entity
	for _, q := range w.here() {
		if q.mode != Spectator && !q.dead && q.box().touches(in) {
			players = append(players, q)
		}
	}
	n := id.Name()
	living := strings.Contains(n, "stone")
	w.around(middle(p), 3, func(e Entity) {
		if _, mob := e.(*Mob); (mob || !living) && !e.Removed() && e.get().box().touches(in) {
			others = append(others, e)
		}
	})
	count, old := len(players)+len(others), id.Int("redstone_signal")
	now, pause := 0, int64(20)
	switch {
	case strings.HasSuffix(n, "heavy_weighted_pressure_plate"):
		now, pause = min(15, (count+9)/10), 10
	case strings.HasSuffix(n, "light_weighted_pressure_plate"):
		now, pause = min(15, count), 10
	case count > 0:
		now = 15
	}
	if now != old {
		e := Call(w.s, &PressurePlateUpdateEvent{BlockChange: w.becomes(p, id.WithInt("redstone_signal", now)), On: others, By: players})
		if w.loaded(p) != id {
			return
		}
		if !e.Cancelled() {
			w.change(p, e.New)
			if old == 0 {
				w.Sound(p, types.LevelSoundEvent_PRESSURE_PLATE_CLICK_ON)
			} else if now == 0 {
				w.Sound(p, types.LevelSoundEvent_PRESSURE_PLATE_CLICK_OFF)
			}
		}
	}
	if now > 0 {
		w.Schedule(p, pause)
	}
}
