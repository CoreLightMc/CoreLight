package server

import (
	"math"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/types"
)

const farthest = 7 // blocks that water flows from its source on flat land

// pace is how long a liquid takes for a block, and how much weaker it gets there.
func pace(id block.ID) (ticks int64, weaker int) {
	if id.Lava() {
		return 30, 2
	}
	return 5, 1
}

// liquidChanged is called when something has changed at a liquid or next to it.
func (w *World) liquidChanged(p world.BlockPos, id block.ID) {
	if !w.harden(p, id) {
		ticks, _ := pace(id)
		w.Schedule(p, ticks)
	}
}

// harden turns lava that touches water into stone.
func (w *World) harden(p world.BlockPos, id block.ID) bool {
	if !id.Lava() {
		return false
	}
	depth, falling := id.Depth()
	if falling {
		return false
	}
	var ice bool
	for f := block.Up; f <= block.East; f++ {
		q := side(p, f)
		switch o := w.loaded(q); {
		case o == block.Missing:
		case o.Water():
			switch {
			case depth == 0:
				return w.collide(p, block.Of("obsidian"), q)
			case depth <= 4:
				return w.collide(p, block.Of("cobblestone"), q)
			}
		case o.Name() == "minecraft:blue_ice":
			ice = true
		}
	}
	if ice {
		if below := side(p, block.Down); w.loaded(below).Name() == "minecraft:soul_soil" {
			return w.collide(p, block.Of("basalt"), below)
		}
	}
	return false
}

func (w *World) collide(p world.BlockPos, id block.ID, cause world.BlockPos) bool {
	if !w.form(p, id, cause) {
		return false
	}
	w.Sound(p, types.LevelSoundEvent_FIZZ)
	return true
}

// strength is the depth of a liquid beside another one of the same kind, or -1.
func strength(id, beside block.ID) int {
	if beside == block.Missing || !id.SameLiquid(beside) {
		return -1
	}
	d, falling := beside.Depth()
	if falling {
		return 0
	}
	return d
}

// open tells whether a liquid can flow to a place.
func (w *World) open(p world.BlockPos) bool {
	if p.Y < world.MinY || p.Y >= world.MaxY {
		return false
	}
	id := w.loaded(p)
	return id != block.Missing && id.Washes() && !id.Source()
}

// flow is one step of water or lava: it dries up if nothing comes after, and goes on down or to the sides.
func (w *World) flow(p world.BlockPos, id block.ID) {
	_, weaker := pace(id)
	depth, falling := id.Depth()
	belowAt := side(p, block.Down)
	below := w.loaded(belowAt)
	if !id.Source() {
		least, sources := -1, 0
		for f := block.North; f <= block.East; f++ {
			o := w.loaded(side(p, f))
			if d := strength(id, o); d >= 0 {
				if o.Source() {
					sources++
				}
				if least < 0 || d < least {
					least = d
				}
			}
		}
		next := least + weaker
		if next > farthest || least < 0 {
			next = -1
		}
		above := w.loaded(side(p, block.Up))
		down := above != block.Missing && above.SameLiquid(id)
		if sources >= 2 && id.Water() && below != block.Missing && (below.Solid() || below.Water() && below.Source()) {
			next, down = 0, false
		}
		if down != falling || !down && next != depth {
			if !down && next < 0 {
				w.SetBlock(p, block.Air())
				w.Update(p)
				return
			}
			depth, falling = max(0, next), down
			if down {
				depth = 0
			}
			id = id.Flowing(depth, falling)
			w.SetBlock(p, id)
			w.Update(p)
			if w.loaded(p) != id {
				return
			}
			below = w.loaded(belowAt)
		}
	}
	w.flowTo(belowAt, id.Flowing(depth, true), p)
	if id.Source() || below != block.Missing && !below.Washes() {
		next := depth + weaker
		if falling {
			next = 1
		}
		if next <= farthest {
			for _, f := range w.easiest(p, 4/weaker) {
				w.flowTo(side(p, f), id.Flowing(next, false), p)
			}
		}
	}
	if w.loaded(p) == id {
		w.harden(p, id)
	}
}

func (w *World) flowTo(p world.BlockPos, id block.ID, from world.BlockPos) {
	if !w.open(p) {
		return
	}
	was := w.loaded(p)
	if was.Water() && id.Lava() {
		w.collide(p, block.Of("stone"), from)
		return
	}
	if was.Liquid() {
		return
	}
	e := Call(w.s, &BlockSpreadEvent{BlockChange: w.becomes(p, id), Source: from})
	if e.Cancelled() || w.loaded(p) != was {
		return
	}
	if was != block.Air() {
		w.fallApart(p, was)
	}
	w.SetBlock(p, e.New)
	w.Update(p)
}

// easiest returns the sides from which the way down is shortest.
func (w *World) easiest(p world.BlockPos, most int) (out []block.Face) {
	var costs [4]int
	least := 1000
	for i := range costs {
		f := block.North + block.Face(i)
		to := side(p, f)
		switch {
		case !w.open(to):
			costs[i] = 1000
			continue
		case w.drains(to):
			costs[i], most = 0, 0
		case most > 0:
			costs[i] = w.wayDown(to, 1, most, f.Opposite(), f.Opposite())
			most = min(most, costs[i])
		default:
			costs[i] = 999
		}
		least = min(least, costs[i])
	}
	for i, c := range costs {
		if c == least && c < 1000 {
			out = append(out, block.North+block.Face(i))
		}
	}
	return out
}

// drains tells whether a liquid would fall down there.
func (w *World) drains(p world.BlockPos) bool {
	below := w.loaded(side(p, block.Down))
	return p.Y > world.MinY && below != block.Missing && below.Washes()
}

func (w *World) wayDown(p world.BlockPos, far, most int, back, last block.Face) int {
	cost := 999
	for f := block.North; f <= block.East; f++ {
		if f == back || f == last {
			continue
		}
		to := side(p, f)
		if !w.open(to) {
			continue
		}
		if w.drains(to) {
			return far
		}
		if far < most {
			cost = min(cost, w.wayDown(to, far+1, most, back, f.Opposite()))
		}
	}
	return cost
}

// current is the direction in which a liquid flows, as a vector of the length 1, or nothing for still water.
func (w *World) current(p world.BlockPos, id block.ID) Vec3 {
	mine := strength(id, id)
	var v Vec3
	for f := block.North; f <= block.East; f++ {
		q := side(p, f)
		o := w.loaded(q)
		d := strength(id, o)
		if d < 0 {
			if o == block.Missing || !o.Washes() {
				continue
			}
			if d = strength(id, w.loaded(side(q, block.Down))); d < 0 {
				continue
			}
			d += 8
		}
		x, _, z := f.Offset()
		v.X += float64(x) * float64(d-mine)
		v.Z += float64(z) * float64(d-mine)
	}
	if _, falling := id.Depth(); falling {
		for f := block.North; f <= block.East; f++ {
			if q := side(p, f); !w.open(q) || !w.open(side(q, block.Up)) {
				v = unit(v)
				v.Y -= 6
				break
			}
		}
	}
	return unit(v)
}

func unit(v Vec3) Vec3 {
	l := math.Sqrt(dist2(v, Vec3{}))
	if l == 0 {
		return Vec3{}
	}
	return Vec3{X: v.X / l, Y: v.Y / l, Z: v.Z / l}
}

// drift lets an entity go with the water that it lies in.
func (b *body) drift() {
	at := blockAt(Vec3{X: b.pos.X, Y: b.pos.Y + 0.05, Z: b.pos.Z})
	id := b.w.loaded(at)
	if id == block.Missing || !id.Liquid() {
		return
	}
	v := b.w.current(at, id)
	b.motion.X += v.X * 0.014
	b.motion.Y += v.Y * 0.014
	b.motion.Z += v.Z * 0.014
}

// ---- buckets

// pour uses a bucket or a glass bottle on a block. done is false if the item isn't one, or nothing can be done with it there.
func (p *Player) pour(pos world.BlockPos, id block.ID, face block.Face) (done bool) {
	w, held := p.loc.World, p.HeldItem()
	switch held.Name {
	case "minecraft:bucket":
		full, sound := "", ""
		switch {
		case id.Water() && id.Source():
			full, sound = "water_bucket", types.LevelSoundEvent_BUCKET_FILL_WATER
		case id.Lava() && id.Source():
			full, sound = "lava_bucket", types.LevelSoundEvent_BUCKET_FILL_LAVA
		case id.Name() == "minecraft:powder_snow":
			full, sound = "powder_snow_bucket", types.LevelSoundEvent_BUCKET_FILL_POWDER_SNOW
		default:
			return false
		}
		e := Call(p.s, &PlayerBucketFillEvent{Player: p, World: w, Pos: pos, Block: id, Bucket: held, Result: item.Must(full, 1)})
		if !e.Cancelled() && w.Block(pos) == id && p.swap(held, e.Result) {
			w.SetBlock(pos, block.Air())
			w.Update(pos)
			w.Sound(pos, sound)
		}
		return true
	case "minecraft:glass_bottle":
		if !id.Water() || !id.Source() {
			return false
		}
		if p.swap(held, item.Must("potion", 1)) {
			w.Sound(pos, types.LevelSoundEvent_BUCKET_FILL_WATER)
		}
		return true
	case "minecraft:water_bucket", "minecraft:lava_bucket", "minecraft:powder_snow_bucket":
		now, sound := block.Of("flowing_water"), types.LevelSoundEvent_BUCKET_EMPTY_WATER
		switch held.Name {
		case "minecraft:lava_bucket":
			now, sound = block.Of("flowing_lava"), types.LevelSoundEvent_BUCKET_EMPTY_LAVA
		case "minecraft:powder_snow_bucket":
			now, sound = block.Of("powder_snow"), types.LevelSoundEvent_BUCKET_EMPTY_POWDER_SNOW
		}
		at := pos
		if !id.Replaceable() {
			at = side(pos, face)
		}
		if at.Y < world.MinY || at.Y >= world.MaxY {
			return true
		}
		was := w.loaded(at)
		if was == block.Missing || !was.Replaceable() {
			return true
		}
		e := Call(p.s, &PlayerBucketEmptyEvent{Player: p, World: w, Pos: at, Block: now, Bucket: held, Result: item.Must("bucket", 1)})
		if !e.Cancelled() && w.Block(at) == was && p.swap(held, e.Result) {
			if !was.Liquid() && was != block.Air() {
				w.fallApart(at, was)
			}
			w.SetBlock(at, e.Block)
			w.Update(at)
			w.Sound(at, sound)
		}
		return true
	}
	return false
}

// swap uses up one of the held items and gives the player another one for it. In the creative mode the hand stays as it is.
func (p *Player) swap(held, for1 item.Stack) bool {
	if p.closed.Load() || !p.HeldItem().Equal(held) {
		return false
	}
	if p.mode == Creative {
		p.view.sendAll = true // the client has changed its hand already
		return true
	}
	if held.Count <= 1 {
		p.SetHeldItem(for1)
		return true
	}
	p.SetHeldItem(held.WithCount(held.Count - 1))
	if !for1.Empty() {
		p.Give(for1)
	}
	return true
}

// useUp takes one of the held items away, except in the creative mode.
func (p *Player) useUp(held item.Stack) bool { return p.swap(held, item.Stack{}) }
