package server

import (
	"math"
	"math/rand/v2"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// FallingBlock is sand, gravel, an anvil, ... on its way down.
type FallingBlock struct {
	body
	id     block.ID
	fallen float64
}

// EntityBlockChangeEvent is called when an entity becomes a block, such as sand that has landed. If it's cancelled, the entity just disappears.
type EntityBlockChangeEvent struct {
	BlockChange
	Entity Entity
}

func (w *World) newFalling(at Vec3, id block.ID) *FallingBlock {
	f := &FallingBlock{body: w.newBody("minecraft:falling_block", "FallingSand", Location{Pos: at}, 0.98, 0.98, 0.04, 0.02), id: id}
	f.up, f.heavy = 0.49, true
	return f
}

// SpawnFallingBlock lets a block fall from somewhere. The place itself isn't changed.
func (w *World) SpawnFallingBlock(at Vec3, id block.ID) *FallingBlock {
	f := w.newFalling(at, id)
	if !w.spawn(f) {
		return nil
	}
	return f
}

// Block is what falls.
func (f *FallingBlock) Block() block.ID { return f.id }

// drop lets a block fall if there is nothing under it.
func (w *World) drop(p world.BlockPos, id block.ID) bool {
	below := side(p, block.Down)
	if o := w.loaded(below); below.Y < world.MinY || o == block.Missing || !o.Replaceable() {
		return false
	}
	f := w.newFalling(Vec3{X: float64(p.X) + 0.5, Y: float64(p.Y), Z: float64(p.Z) + 0.5}, id)
	if !w.spawn(f) {
		return false
	}
	w.SetBlock(p, w.left(p))
	return true
}

func (f *FallingBlock) metadata(proto int64) map[int64]types.MetadataProperty {
	m := f.body.metadata(proto)
	m[types.EntityMetadataProperties_VARIANT] = types.NewIntMetadataProperty(int64(int32(block.ForProtocol(int32(proto)).Network(f.id))))
	return m
}

func (f *FallingBlock) tick() {
	w, before := f.w, f.pos.Y
	if _, ok := f.fly(); !ok {
		return
	}
	f.fallen += math.Max(0, before-f.pos.Y)
	at := blockAt(Vec3{X: f.pos.X, Y: f.pos.Y + 0.49, Z: f.pos.Z})
	now, wet := f.id, false
	if hardened, ok := powder(f.id); ok {
		if _, wet = w.waterBeside(at); wet || w.loaded(at) != block.Missing && w.loaded(at).Water() {
			now, wet = hardened, true
		}
	}
	if !f.onGround && !wet {
		f.broadcast()
		return
	}
	if f.onGround {
		now = f.hit(now)
	}
	f.Remove()
	old := w.loaded(at)
	switch {
	case now == block.Air():
		w.Sound(at, types.LevelSoundEvent_BREAK)
	case old == block.Missing || !old.Replaceable() || f.onGround && math.Abs(f.pos.Y-float64(at.Y)) > 0.001:
		w.spill(at, item.Drops(f.id, item.Stack{}))
		w.blockSound(at, types.LevelSoundEvent_BREAK, f.id)
	default:
		e := Call(w.s, &EntityBlockChangeEvent{BlockChange: w.becomes(at, now), Entity: f})
		if e.Cancelled() || w.loaded(at) != old {
			return
		}
		if old != block.Air() && !old.Liquid() {
			w.fallApart(at, old)
		}
		w.SetBlock(at, e.New)
		w.Update(at)
		if f.onGround {
			w.blockSound(at, types.LevelSoundEvent_LAND, e.New)
		}
	}
}

// hit is what an anvil does to those under it, and to itself.
func (f *FallingBlock) hit(id block.ID) block.ID {
	stages := [...]string{"minecraft:anvil", "minecraft:chipped_anvil", "minecraft:damaged_anvil"}
	stage := -1
	for i, n := range stages {
		if id.Name() == n {
			stage = i
		}
	}
	far := math.Round(f.fallen) - 1
	if stage < 0 || far <= 0 {
		return id
	}
	w := f.w
	for _, p := range w.here() {
		if p.box().touches(f.box()) {
			p.Damage(math.Min(far*2, 40), ByFallingBlock)
		}
	}
	w.around(f.pos, 2, func(e Entity) {
		if m, ok := e.(*Mob); ok && m.box().touches(f.box()) {
			m.Damage(math.Min(far*2, 40), ByFallingBlock)
		}
	})
	if rand.Float64() < 0.05+far*0.05 {
		if stage == 2 {
			return block.Air()
		}
		if face, ok := id.Facing(); ok {
			return block.Of(stages[stage+1]).WithFacing(face)
		}
		return block.Of(stages[stage+1])
	}
	return id
}

func loadFalling(w *World, t *nbt.Compound, at Location) Entity {
	tag := t.GetCompoundTag("FallingBlock")
	if tag == nil {
		return nil
	}
	id, err := block.FromNBT(tag)
	if err != nil {
		return nil
	}
	f := w.newFalling(at.Pos, id)
	f.motion, _ = vecTag(t, "Motion")
	return f
}

func (f *FallingBlock) save() *nbt.Compound {
	return f.body.save().SetTag("FallingBlock", f.id.Data().NBT())
}
