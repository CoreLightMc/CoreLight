package fakeplayers

import (
	"container/heap"
	"math"
	"slices"
	"strings"
	"sync/atomic"

	"corelight/block"
	"corelight/server"
	"corelight/world"
)

// kind is what a bot needs to know about a block.
type kind struct {
	low, high [3]float64
	wall      bool // players bump into it
	bad       bool // it hurts or holds players
	water     bool
	full      bool // a whole cube
	natural   bool // the bots may dig it
}

// kinds remembers what was found out, because walking asks for many blocks.
type kinds struct{ list []atomic.Pointer[kind] }

var harmful = []string{"fire", "soul_fire", "cactus", "magma", "campfire", "soul_campfire", "sweet_berry_bush", "powder_snow", "web", "portal", "end_portal", "wither_rose"}

var natural = []string{"grass_block", "dirt", "coarse_dirt", "podzol", "stone", "cobblestone", "granite", "diorite", "andesite", "deepslate", "sandstone", "netherrack",
	"coal_ore", "iron_ore", "copper_ore", "clay", "moss_block"}

func (k *kinds) of(id block.ID) *kind {
	if int(id) < len(k.list) {
		if v := k.list[id].Load(); v != nil {
			return v
		}
	}
	v := describe(id)
	if int(id) < len(k.list) {
		k.list[id].Store(v)
	}
	return v
}

func describe(id block.ID) *kind {
	name := id.Vanilla()
	v := &kind{water: id.Water(), bad: id.Lava() || slices.Contains(harmful, name)}
	if !id.Solid() || id.Liquid() {
		return v
	}
	low, high, ok := id.Box()
	switch {
	case strings.HasSuffix(name, "door") && !strings.HasSuffix(name, "trapdoor"):
		if id.Open() {
			return v
		}
		low, high, ok = [3]float64{}, [3]float64{1, 1, 1}, true
	case strings.HasSuffix(name, "fence_gate") && id.Open():
		return v
	case strings.HasSuffix(name, "fence"), strings.HasSuffix(name, "_wall"), strings.HasSuffix(name, "fence_gate"):
		high[1] = 1.5
	}
	if !ok {
		return v
	}
	v.low, v.high, v.wall = low, high, true
	v.full = low == [3]float64{} && high == [3]float64{1, 1, 1}
	v.natural = v.full && id.Breakable() && (slices.Contains(natural, name) || strings.HasSuffix(name, "_log"))
	return v
}

// land is the world around one bot. It may only be used in the world's loop, and never loads chunks.
type land struct {
	w *server.World
	k *kinds
}

var nowhere = &kind{wall: true, high: [3]float64{1, 1, 1}, bad: true}

func (l land) at(p world.BlockPos) *kind {
	if !l.w.Loaded(p) {
		return nowhere
	}
	return l.k.of(l.w.Block(p))
}

const (
	halfWidth = 0.3
	tall      = 1.8
	eyes      = 1.62
	step      = 0.6
)

// touches calls f for all walls that a player at v would touch if they went on by d, until it returns false.
func (l land) touches(v, d server.Vec3, f func(low, high server.Vec3)) {
	x0, x1 := math.Min(v.X, v.X+d.X)-halfWidth, math.Max(v.X, v.X+d.X)+halfWidth
	y0, y1 := math.Min(v.Y, v.Y+d.Y), math.Max(v.Y, v.Y+d.Y)+tall
	z0, z1 := math.Min(v.Z, v.Z+d.Z)-halfWidth, math.Max(v.Z, v.Z+d.Z)+halfWidth
	for x := cell(x0); x <= cell(x1); x++ {
		for z := cell(z0); z <= cell(z1); z++ {
			for y := cell(y0) - 1; y <= cell(y1); y++ { // a fence reaches into the block above
				k := l.at(world.BlockPos{X: x, Y: y, Z: z})
				if !k.wall {
					continue
				}
				low := server.Vec3{X: float64(x) + k.low[0], Y: float64(y) + k.low[1], Z: float64(z) + k.low[2]}
				high := server.Vec3{X: float64(x) + k.high[0], Y: float64(y) + k.high[1], Z: float64(z) + k.high[2]}
				f(low, high)
			}
		}
	}
}

// slide moves a player who stands at v by d, as far as the walls let them: first up or down, then to the sides.
func (l land) slide(v, d server.Vec3) (to server.Vec3) {
	const gap = 1e-7
	type box struct{ low, high server.Vec3 }
	var boxes [64]box
	n := 0
	l.touches(v, d, func(low, high server.Vec3) {
		if n < len(boxes) {
			boxes[n] = box{low, high}
			n++
		}
	})
	inX := func(b *box) bool { return v.X+halfWidth > b.low.X+gap && v.X-halfWidth < b.high.X-gap }
	inY := func(b *box) bool { return v.Y+tall > b.low.Y+gap && v.Y < b.high.Y-gap }
	inZ := func(b *box) bool { return v.Z+halfWidth > b.low.Z+gap && v.Z-halfWidth < b.high.Z-gap }
	clip := func(d, low, high, wallLow, wallHigh float64) float64 {
		if d > 0 && high <= wallLow+gap {
			return math.Max(0, math.Min(d, wallLow-high))
		}
		if d < 0 && low >= wallHigh-gap {
			return math.Min(0, math.Max(d, wallHigh-low))
		}
		return d
	}
	for i := range boxes[:n] {
		if b := &boxes[i]; inX(b) && inZ(b) {
			d.Y = clip(d.Y, v.Y, v.Y+tall, b.low.Y, b.high.Y)
		}
	}
	v.Y += d.Y
	for i := range boxes[:n] {
		if b := &boxes[i]; inY(b) && inZ(b) {
			d.X = clip(d.X, v.X-halfWidth, v.X+halfWidth, b.low.X, b.high.X)
		}
	}
	v.X += d.X
	for i := range boxes[:n] {
		if b := &boxes[i]; inY(b) && inX(b) {
			d.Z = clip(d.Z, v.Z-halfWidth, v.Z+halfWidth, b.low.Z, b.high.Z)
		}
	}
	v.Z += d.Z
	return v
}

func cell(v float64) int32 { return int32(math.Floor(v)) }

func blockOf(v server.Vec3) world.BlockPos {
	return world.BlockPos{X: cell(v.X), Y: cell(v.Y + 1e-4), Z: cell(v.Z)}
}

// free tells whether the body of a player fits into a block.
func (l land) free(p world.BlockPos) bool {
	k := l.at(p)
	return !k.bad && (!k.wall || k.high[1] <= step)
}

// stands tells whether a player can be there with their feet: on the ground or swimming.
func (l land) stands(p world.BlockPos) bool {
	if p.Y <= world.MinY || p.Y >= world.MaxY-2 || !l.free(p) || !l.free(p.Add(0, 1, 0)) {
		return false
	}
	if k := l.at(p); k.wall || k.water {
		return true
	}
	under := l.at(p.Add(0, -1, 0))
	return under.wall && !under.bad && under.high[1] >= 0.5 && under.high[1] <= 1
}

// ground looks for a place to stand near a height.
func (l land) ground(p world.BlockPos, up, down int32) (world.BlockPos, bool) {
	for d := int32(0); d <= max(up, down); d++ {
		if q := p.Add(0, d, 0); d <= up && l.stands(q) {
			return q, true
		}
		if q := p.Add(0, -d, 0); d <= down && l.stands(q) {
			return q, true
		}
	}
	return p, false
}

// ---- finding the way

const maxSearch = 500 // places that one search looks at; that's far less than a millisecond

type place struct {
	at         world.BlockPos
	from       int32 // index in the list of places, -1 for the start
	cost, hope float64
	index      int32
}

type open []*place

func (o open) Len() int           { return len(o) }
func (o open) Less(i, j int) bool { return o[i].hope < o[j].hope }
func (o open) Swap(i, j int)      { o[i], o[j] = o[j], o[i] }
func (o *open) Push(v any)        { *o = append(*o, v.(*place)) }
func (o *open) Pop() any {
	n := len(*o) - 1
	v := (*o)[n]
	*o = (*o)[:n]
	return v
}

func far(a, b world.BlockPos) float64 {
	return math.Hypot(float64(a.X-b.X), float64(a.Z-b.Z)) + 0.5*math.Abs(float64(a.Y-b.Y))
}

// way finds a way on foot. If there is none, or it's too long, it leads as near as it can.
func (l land) way(from, to world.BlockPos, near float64) []world.BlockPos {
	first := &place{at: from, from: -1, hope: far(from, to)}
	list := []*place{first}
	seen := map[world.BlockPos]*place{from: first}
	todo := open{first}
	done := map[world.BlockPos]bool{}
	best := first
	for n := 0; len(todo) > 0 && n < maxSearch; n++ {
		p := heap.Pop(&todo).(*place)
		if done[p.at] {
			continue
		}
		done[p.at] = true
		if far(p.at, to) < far(best.at, to) {
			best = p
		}
		if far(p.at, to) <= near {
			break
		}
		high := l.free(p.at.Add(0, 2, 0)) // room to jump
		for dx := int32(-1); dx <= 1; dx++ {
			for dz := int32(-1); dz <= 1; dz++ {
				if dx == 0 && dz == 0 {
					continue
				}
				q, cost := p.at.Add(dx, 0, dz), 1.0
				if dx != 0 && dz != 0 { // not through corners
					cost = math.Sqrt2
					if !l.open(p.at.Add(dx, 0, 0)) || !l.open(p.at.Add(0, 0, dz)) {
						continue
					}
				}
				switch {
				case l.stands(q):
				case high && dx*dz == 0 && l.stands(q.Add(0, 1, 0)) && l.free(q.Add(0, 2, 0)):
					q, cost = q.Add(0, 1, 0), 1.6
				case l.open(q):
					found := false
					for d := int32(1); d <= 3 && !found; d++ {
						if found = l.stands(q.Add(0, -d, 0)); found {
							q, cost = q.Add(0, -d, 0), cost+0.4*float64(d)
						} else if !l.free(q.Add(0, -d, 0)) {
							break
						}
					}
					if !found {
						continue
					}
				default:
					continue
				}
				if l.at(q).water {
					cost += 4
				}
				cost += p.cost
				if old := seen[q]; done[q] || old != nil && old.cost <= cost {
					continue
				}
				next := &place{at: q, from: p.index, cost: cost, hope: cost + far(q, to), index: int32(len(list))}
				list = append(list, next)
				seen[q] = next
				heap.Push(&todo, next)
			}
		}
	}
	var out []world.BlockPos
	for p := best; p.from >= 0; p = list[p.from] {
		out = append(out, p.at)
	}
	slices.Reverse(out)
	return out
}

func (l land) open(p world.BlockPos) bool { return l.free(p) && l.free(p.Add(0, 1, 0)) }
