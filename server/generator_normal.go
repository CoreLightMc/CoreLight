package server

import (
	"math"
	"slices"
	"sync"

	"corelight/block"
	"corelight/world"
)

// This file makes the same land as PocketMine does from the same seed, so that worlds that were begun there go on without a break.
// Only what reaches over the edge of a chunk can differ a little, because there it depended on which chunk was made first.

// pmRandom is PocketMine's random number generator.
type pmRandom struct{ x, y, z, w int64 }

func newPMRandom(seed int64) *pmRandom {
	return &pmRandom{
		123456789 ^ seed,
		(362436069 ^ seed<<17) | seed>>15&0x7fffffff,
		(521288629 ^ seed<<31) | seed>>1&0x7fffffff,
		(88675123 ^ seed<<18) | seed>>14&0x7fffffff,
	}
}

func (r *pmRandom) next() int64 {
	t := (r.x ^ r.x<<11) & 0xffffffff
	r.x, r.y, r.z = r.y, r.z, r.w
	r.w = (r.w ^ r.w>>19&0x7fffffff ^ (t ^ t>>8&0x7fffffff)) & 0xffffffff
	return r.w & 0x7fffffff
}

func (r *pmRandom) IntN(n int) int       { return int(r.next() % int64(n)) }
func (r *pmRandom) Int32N(n int32) int32 { return int32(r.IntN(int(n))) }
func (r *pmRandom) Float64() float64     { return float64(r.next()) / 0x7fffffff }
func (r *pmRandom) between(a, b int) int { return a + r.IntN(b+1-a) }

// simplex is noise that changes smoothly from place to place.
type simplex struct {
	octaves                int
	persistence, expansion float64
	x, y, z                float64
	perm                   [512]int
}

var grad3 = [12][3]float64{{1, 1, 0}, {-1, 1, 0}, {1, -1, 0}, {-1, -1, 0}, {1, 0, 1}, {-1, 0, 1}, {1, 0, -1}, {-1, 0, -1}, {0, 1, 1}, {0, -1, 1}, {0, 1, -1}, {0, -1, -1}}

func newSimplex(r *pmRandom, octaves int, persistence, expansion float64) *simplex {
	s := &simplex{octaves: octaves, persistence: persistence, expansion: expansion}
	s.x, s.y, s.z = r.Float64()*256, r.Float64()*256, r.Float64()*256
	for i := range 256 {
		s.perm[i] = r.IntN(256)
	}
	for i := range 256 {
		j := r.IntN(256-i) + i
		s.perm[i], s.perm[j] = s.perm[j], s.perm[i]
		s.perm[i+256] = s.perm[i]
	}
	r.next()
	return s
}

func (s *simplex) at3(x, y, z float64) float64 {
	const g = 1.0 / 6
	x, y, z = x+s.x, y+s.y, z+s.z
	skew := (x + y + z) * (1.0 / 3)
	i, j, k := int(x+skew), int(y+skew), int(z+skew)
	t := float64(i+j+k) * g
	x0, y0, z0 := x-(float64(i)-t), y-(float64(j)-t), z-(float64(k)-t)
	var a, b [3]int
	if x0 >= y0 {
		switch {
		case y0 >= z0:
			a, b = [3]int{1, 0, 0}, [3]int{1, 1, 0}
		case x0 >= z0:
			a, b = [3]int{1, 0, 0}, [3]int{1, 0, 1}
		default:
			a, b = [3]int{0, 0, 1}, [3]int{1, 0, 1}
		}
	} else {
		switch {
		case y0 < z0:
			a, b = [3]int{0, 0, 1}, [3]int{0, 1, 1}
		case x0 < z0:
			a, b = [3]int{0, 1, 0}, [3]int{0, 1, 1}
		default:
			a, b = [3]int{0, 1, 0}, [3]int{1, 1, 0}
		}
	}
	ii, jj, kk := i&255, j&255, k&255
	n := 0.0
	for c, at := range [4][3]int{{}, a, b, {1, 1, 1}} {
		f := float64(c) * g
		dx, dy, dz := x0-float64(at[0])+f, y0-float64(at[1])+f, z0-float64(at[2])+f
		if t := 0.6 - dx*dx - dy*dy - dz*dz; t > 0 {
			v := grad3[s.perm[ii+at[0]+s.perm[jj+at[1]+s.perm[kk+at[2]]]]%12]
			n += t * t * t * t * (v[0]*dx + v[1]*dy + v[2]*dz)
		}
	}
	return 32 * n
}

func (s *simplex) at2(x, y float64) float64 {
	const root = 1.7320508075688772
	const f, g = 0.5 * (root - 1), (3 - root) / 6
	x, y = x+s.x, y+s.y
	skew := (x + y) * f
	i, j := int(x+skew), int(y+skew)
	t := float64(i+j) * g
	x0, y0 := x-(float64(i)-t), y-(float64(j)-t)
	a := [2]int{0, 1}
	if x0 > y0 {
		a = [2]int{1, 0}
	}
	n := 0.0
	for c, at := range [3][2]int{{}, a, {1, 1}} {
		dx, dy := x0-float64(at[0])+float64(c)*g, y0-float64(at[1])+float64(c)*g
		if t := 0.5 - dx*dx - dy*dy; t > 0 {
			v := grad3[s.perm[i&255+at[0]+s.perm[j&255+at[1]]]%12]
			n += t * t * t * t * (v[0]*dx + v[1]*dy)
		}
	}
	return 70 * n
}

// sum adds up the octaves, for a result from -1 to 1.
func (s *simplex) sum(at func(freq float64) float64) float64 {
	result, amp, freq, most := 0.0, 1.0, 1.0, 0.0
	for range s.octaves {
		result += at(freq) * amp
		most += amp
		freq *= 2
		amp *= s.persistence
	}
	return result / most
}

func (s *simplex) noise2(x, z float64) float64 {
	x, z = x*s.expansion, z*s.expansion
	return s.sum(func(f float64) float64 { return s.at2(x*f, z*f) })
}

func (s *simplex) noise3(x, y, z float64) float64 {
	x, y, z = x*s.expansion, y*s.expansion, z*s.expansion
	return s.sum(func(f float64) float64 { return s.at3(x*f, y*f, z*f) })
}

// noiseBox is the noise of a chunk from a height up. It's only computed at some points, and between them it's a mixture.
type noiseBox struct {
	points             []float64
	from, height, high int
	place              [2]int
	column             []float64 // the points over each other at that place
}

func (s *simplex) noiseBox(pos world.ChunkPos, from, height int) *noiseBox {
	high := height/8 + 1
	points := make([]float64, 5*5*high)
	for x := range 5 {
		for z := range 5 {
			for y := range high {
				points[(x*5+z)*high+y] = s.noise3(float64(int(pos.X)*16+x*4), float64(from+y*8), float64(int(pos.Z)*16+z*4))
			}
		}
	}
	return &noiseBox{points, from, height, high, [2]int{-1, -1}, make([]float64, high)}
}

// at must be asked for the places of a column one after the other to be fast.
func (n *noiseBox) at(x, y, z int) float64 {
	y -= n.from
	if y >= n.height {
		return n.points[(x/4*5+z/4)*n.high+n.high-1] // only asked for at the very top
	}
	if n.place != [2]int{x, z} {
		n.place = [2]int{x, z}
		a := n.points[(x/4*5+z/4)*n.high:][:n.high]
		b := n.points[((x/4+1)*5+z/4)*n.high:][:n.high]
		c := n.points[(x/4*5+z/4+1)*n.high:][:n.high]
		d := n.points[((x/4+1)*5+z/4+1)*n.high:][:n.high]
		dx, dz := float64(x%4)/4, float64(z%4)/4
		for i := range n.column {
			n.column[i] = (a[i]*(1-dx)+b[i]*dx)*(1-dz) + (c[i]*(1-dx)+d[i]*dx)*dz
		}
	}
	dy := float64(y%8) / 8
	return (1-dy)*n.column[y/8] + dy*n.column[y/8+1]
}

// ---- biomes

type oreKind struct {
	id, in          block.ID
	count, size     int
	lowest, highest int
}

type biome struct {
	id        uint32
	low, high float64
	cover     []block.ID
	tree      string
	trees     int // -1 for none
	grass     int
	ores      []oreKind
}

const (
	oceanBiome = iota
	plainsBiome
	desertBiome
	hillsBiome
	forestBiome
	taigaBiome
	swampBiome
	riverBiome
	icePlainsBiome
	smallHillsBiome
	birchForestBiome
)

var landBiomes = sync.OnceValue(func() []biome {
	n := func(names ...string) (out []block.ID) {
		for _, v := range names {
			out = append(out, block.Of(v))
		}
		return out
	}
	grass := n("grass_block", "dirt", "dirt", "dirt", "dirt")
	snow := n("snow_layer", "grass_block", "dirt", "dirt", "dirt")
	emerald := []oreKind{{block.Of("emerald_ore"), block.Of("stone"), 11, 1, 0, 32}}
	return []biome{
		oceanBiome:       {0, 46, 58, n("gravel", "gravel", "gravel", "gravel", "gravel"), "", -1, 5, nil},
		plainsBiome:      {1, 63, 68, grass, "", -1, 12, nil},
		desertBiome:      {2, 63, 74, n("sand", "sand", "sandstone", "sandstone", "sandstone"), "", -1, -1, nil},
		hillsBiome:       {3, 63, 127, grass, "oak", 1, 1, emerald},
		forestBiome:      {4, 63, 81, grass, "oak", 5, 3, nil},
		taigaBiome:       {5, 63, 81, snow, "spruce", 10, 1, nil},
		swampBiome:       {6, 62, 63, grass, "", -1, -1, nil},
		riverBiome:       {7, 58, 62, n("dirt", "dirt", "dirt", "dirt", "dirt"), "", -1, 5, nil},
		icePlainsBiome:   {12, 63, 74, snow, "", -1, 5, nil},
		smallHillsBiome:  {20, 63, 97, grass, "oak", 1, 1, emerald},
		birchForestBiome: {27, 63, 81, grass, "birch", 5, 3, nil},
	}
})

func pickBiome(temperature, rain float64) int {
	one := func(a, b float64, cold, mild, hot int) int {
		switch {
		case temperature < a:
			return cold
		case temperature < b:
			return mild
		}
		return hot
	}
	switch {
	case rain < 0.25:
		return one(0.7, 0.85, oceanBiome, riverBiome, swampBiome)
	case rain < 0.60:
		return one(0.25, 0.75, icePlainsBiome, plainsBiome, desertBiome)
	case rain < 0.80:
		return one(0.25, 0.75, taigaBiome, forestBiome, birchForestBiome)
	}
	return one(0.20, 0.40, hillsBiome, smallHillsBiome, riverBiome)
}

// ---- the generator

// landscape makes land in two steps. The ground of a chunk depends on nothing else. What grows on it, and ores, also reach into the
// chunks beside it, so for a finished chunk those of its neighbours are looked at too.
type landscape struct {
	seed   int64
	ground func(world.ChunkPos) *world.Chunk
	things func(l *landscape, pos world.ChunkPos, r *pmRandom, v *landView)
	start  world.BlockPos

	mu     sync.Mutex
	bases  map[world.ChunkPos]func() *world.Chunk
	extras map[world.ChunkPos]func() *extras
	oldB   []world.ChunkPos
	oldE   []world.ChunkPos
}

// extra is a block that a chunk puts somewhere.
type extra struct {
	at uint32 // number of the cube, then x, z and y in it with 4 bits each
	id block.ID
}

// extras are what a chunk puts into itself and into those around it.
type extras [9][]extra

// cube has the blocks of a cube, ordered like in world.PalettedFrom.
type cube [4096]block.ID

var cubes = sync.Pool{New: func() any { return new(cube) }}

// remember computes something for a chunk once, and forgets the oldest results after a while.
func remember[T any](mu *sync.Mutex, m map[world.ChunkPos]func() T, old *[]world.ChunkPos, pos world.ChunkPos, make func() T) T {
	mu.Lock()
	f, ok := m[pos]
	if !ok {
		if len(*old) >= 1024 {
			delete(m, (*old)[0])
			*old = (*old)[1:]
		}
		f = sync.OnceValue(make)
		m[pos] = f
		*old = append(*old, pos)
	}
	mu.Unlock()
	return f()
}

func newLandscape(seed int64) *landscape {
	return &landscape{seed: seed, bases: map[world.ChunkPos]func() *world.Chunk{}, extras: map[world.ChunkPos]func() *extras{}}
}

func (l *landscape) base(pos world.ChunkPos) *world.Chunk {
	return remember(&l.mu, l.bases, &l.oldB, pos, func() *world.Chunk { return l.ground(pos) })
}

// landView is the ground of a chunk and its neighbours with what one chunk has put there.
type landView struct {
	l    *landscape
	mid  world.ChunkPos
	near [9]*world.Chunk           // the ground, as far as it was needed
	set  [9 * world.SubCount]*cube // what was put there; the ID is one higher, and 0 is nothing. nil if there's nothing at all.
	top  [48][48]int32             // the highest block that was put there, above MinY; 0 is nothing
	out  extras
}

// find returns which of the 9 chunks has a place, and where it is in there.
func (v *landView) find(p world.BlockPos) (chunk int, at uint32, ok bool) {
	x, z := p.X>>4-v.mid.X+1, p.Z>>4-v.mid.Z+1
	if p.Y < world.MinY || p.Y >= world.MaxY || uint32(x) > 2 || uint32(z) > 2 {
		return 0, 0, false
	}
	y := uint32(p.Y - world.MinY)
	return int(x*3 + z), y>>4<<12 | uint32(p.X&15)<<8 | uint32(p.Z&15)<<4 | y&15, true
}

func (v *landView) ground(chunk int) *world.Chunk {
	if v.near[chunk] == nil {
		v.near[chunk] = v.l.base(world.ChunkPos{X: v.mid.X + int32(chunk/3) - 1, Z: v.mid.Z + int32(chunk%3) - 1})
	}
	return v.near[chunk]
}

func (v *landView) at(p world.BlockPos) block.ID {
	chunk, at, ok := v.find(p)
	if !ok {
		return block.Missing
	}
	if c := v.set[chunk*world.SubCount+int(at>>12)]; c != nil && c[at&4095] != 0 {
		return c[at&4095] - 1
	}
	return v.ground(chunk).Block(uint8(p.X&15), p.Y, uint8(p.Z&15), 0)
}

func (v *landView) put(p world.BlockPos, id block.ID) {
	chunk, at, ok := v.find(p)
	if !ok {
		return
	}
	c := &v.set[chunk*world.SubCount+int(at>>12)]
	if *c == nil {
		*c = cubes.Get().(*cube)
		clear((*c)[:])
	}
	(*c)[at&4095] = id + 1
	v.out[chunk] = append(v.out[chunk], extra{at, id})
	if id != block.Air() {
		top := v.topAt(p.X, p.Z)
		*top = max(*top, p.Y-world.MinY+1)
	}
}

func (v *landView) topAt(x, z int32) *int32 {
	return &v.top[x-(v.mid.X-1)*16][z-(v.mid.Z-1)*16]
}

func (v *landView) highest(x, z int32) int32 {
	chunk, _, _ := v.find(world.BlockPos{X: x, Z: z})
	return max(v.ground(chunk).Highest(uint8(x&15), uint8(z&15)), *v.topAt(x, z)+world.MinY-1)
}

func (l *landscape) extra(pos world.ChunkPos) *extras {
	return remember(&l.mu, l.extras, &l.oldE, pos, func() *extras {
		v := &landView{l: l, mid: pos}
		l.things(l, pos, l.random(pos), v)
		for _, c := range v.set {
			if c != nil {
				cubes.Put(c)
			}
		}
		out := new(extras)
		for i, e := range v.out {
			out[i] = slices.Clone(e) // without spare room, because it's kept for a while
		}
		return out
	})
}

func (l *landscape) random(pos world.ChunkPos) *pmRandom {
	return newPMRandom(0xdeadbeef ^ int64(pos.X)<<8 ^ int64(pos.Z) ^ l.seed)
}

func (l *landscape) chunk(pos world.ChunkPos) *world.Chunk {
	c := l.base(pos).Clone()
	var changed [world.SubCount]*cube
	var old, id block.ID // of the last comparison
	keeps, known := false, false
	for x := range int32(3) {
		for z := range int32(3) {
			for _, e := range l.extra(world.ChunkPos{X: pos.X + x - 1, Z: pos.Z + z - 1})[8-(x*3+z)] {
				i := e.at >> 12
				if changed[i] == nil {
					changed[i] = cubes.Get().(*cube)
					if s := c.Subs[i]; len(s.Layers) > 0 {
						world.Unpack(s.Layers[0], (*[4096]block.ID)(changed[i]))
					} else {
						for j := range changed[i] {
							changed[i][j] = block.Air()
						}
					}
				}
				at := &changed[i][e.at&4095]
				if !known || old != *at || id != e.id {
					old, id, known = *at, e.id, true
					keeps = old.Log() && !id.Log() || !id.Solid() && old.Solid() // the trees of two chunks grow into each other
				}
				if !keeps {
					*at = e.id
				}
			}
		}
	}
	for i, b := range changed {
		if b != nil {
			c.Subs[i].Layers = []*world.Paletted{world.PalettedFrom((*[4096]block.ID)(b))}
			cubes.Put(b)
		}
	}
	c.Populated = true
	c.BlocksChanged, c.BiomesChanged = true, true // saved, so that it stays as it is
	return c
}

func (l *landscape) spawn() world.BlockPos { return l.start }

// findSpawn looks for dry land.
func (l *landscape) findSpawn() {
	l.start = world.BlockPos{X: 8, Y: 100, Z: 8}
	for r := int32(0); r <= 24; r++ {
		for x := -r; x <= r; x++ {
			for z := -r; z <= r; z++ {
				if x != -r && x != r && z != -r && z != r {
					continue
				}
				c := l.chunk(world.ChunkPos{X: x * 4, Z: z * 4})
				y := c.Highest(8, 8)
				if id := c.Block(8, y, 8, 0); y < 62 || !id.Solid() || id.Leaves() || id.Log() {
					continue
				}
				l.start = world.BlockPos{X: x*64 + 8, Y: y + 1, Z: z*64 + 8}
				return
			}
		}
	}
}

func (l *landscape) ores(pos world.ChunkPos, r *pmRandom, v *landView, kinds []oreKind) {
	for _, k := range kinds {
		for range k.count {
			x := r.between(int(pos.X)*16, int(pos.X)*16+15)
			y := r.between(k.lowest, k.highest)
			z := r.between(int(pos.Z)*16, int(pos.Z)*16+15)
			if v.at(world.BlockPos{X: int32(x), Y: int32(y), Z: int32(z)}) == k.in {
				l.ore(x, y, z, k, r, v)
			}
		}
	}
}

func (l *landscape) ore(x, y, z int, k oreKind, r *pmRandom, v *landView) {
	size := float64(k.size)
	sin, cos := math.Sincos(r.Float64() * math.Pi)
	dx, dz := cos*size/8, sin*size/8
	x1, x2, z1, z2 := float64(x)+8+dx, float64(x)+8-dx, float64(z)+8+dz, float64(z)+8-dz
	y1 := float64(y + r.IntN(3) + 2)
	y2 := float64(y + r.IntN(3) + 2)
	for n := 0; n <= k.size; n++ {
		f := float64(n)
		cx, cy, cz := x1+(x2-x1)*f/size, y1+(y2-y1)*f/size, z1+(z2-z1)*f/size
		radius := ((math.Sin(f*(math.Pi/size))+1)*r.Float64()*size/16 + 1) / 2
		square := func(at int, c float64) float64 { d := (float64(at) + 0.5 - c) / radius; return d * d }
		for xx := int(cx - radius); xx <= int(cx+radius); xx++ {
			dx := square(xx, cx)
			for yy := max(1, int(cy-radius)); yy <= int(cy+radius); yy++ {
				dxy := dx + square(yy, cy)
				if dxy >= 1 {
					continue
				}
				for zz := int(cz - radius); zz <= int(cz+radius); zz++ {
					if dxy+square(zz, cz) < 1 {
						if p := (world.BlockPos{X: int32(xx), Y: int32(yy), Z: int32(zz)}); v.at(p) == k.in {
							v.put(p, k.id)
						}
					}
				}
			}
		}
	}
}

// ---- the normal world

const seaLevel = 62

func newNormal(seed int64) *landscape {
	l := newLandscape(seed)
	noise := newSimplex(newPMRandom(seed), 4, 1.0/4, 1.0/32)
	r := newPMRandom(seed)
	temperature, rain := newSimplex(r, 2, 1.0/16, 1.0/512), newSimplex(r, 2, 1.0/16, 1.0/512)
	var chosen [64 * 64]*biome
	for i := range 64 {
		for j := range 64 {
			chosen[i+j<<6] = &landBiomes()[pickBiome(float64(i)/63, float64(j)/63)]
		}
	}
	biomeAt := func(x, z int) *biome {
		h := int64(x)*2345803 ^ int64(z)*9236449 ^ seed
		h = int64(math.Mod(float64(h)*float64(h+223), 1<<63))
		dx, dz := int(h>>20&3), int(h>>22&3)
		if dx == 3 {
			dx = 1
		}
		if dz == 3 {
			dz = 1
		}
		fx, fz := float64(x+dx-1), float64(z+dz-1)
		return chosen[int((temperature.noise2(fx, fz)+1)/2*63)+int((rain.noise2(fx, fz)+1)/2*63)<<6]
	}
	l.ground = func(pos world.ChunkPos) *world.Chunk { return normalGround(pos, noise, biomeAt) }
	ores := []oreKind{}
	stone := block.Of("stone")
	for _, o := range []struct {
		name                 string
		count, size, highest int
	}{{"coal_ore", 20, 16, 128}, {"iron_ore", 20, 8, 64}, {"redstone_ore", 8, 7, 16}, {"lapis_ore", 1, 6, 32}, {"gold_ore", 2, 8, 32}, {"diamond_ore", 1, 7, 16},
		{"dirt", 20, 32, 128}, {"gravel", 10, 16, 128}} {
		ores = append(ores, oreKind{block.Of(o.name), stone, o.count, o.size, 0, o.highest})
	}
	l.things = func(l *landscape, pos world.ChunkPos, r *pmRandom, v *landView) {
		l.ores(pos, r, v, ores)
		b := &landBiomes()[plainsBiome]
		id := l.base(pos).Biome(7, 7, 7)
		for i := range landBiomes() {
			if landBiomes()[i].id == id {
				b = &landBiomes()[i]
			}
		}
		if b.trees >= 0 {
			for range r.IntN(2) + b.trees {
				x := int32(r.between(int(pos.X)*16, int(pos.X)*16+16))
				z := int32(r.between(int(pos.Z)*16, int(pos.Z)*16+16))
				for y := v.highest(x, z); y >= 0; y-- {
					p := world.BlockPos{X: x, Y: y, Z: z}
					if o := v.at(p); o.Earth() {
						t := newTree(r, v.at)
						if t.grow(b.tree, side(p, block.Up)) {
							for _, at := range t.order {
								v.put(at, t.blocks[at])
							}
						}
						break
					} else if o != block.Air() && o.Name() != "minecraft:snow_layer" {
						break
					}
				}
			}
		}
		if b.grass >= 0 {
			for range r.IntN(2) + b.grass {
				x := int32(r.between(int(pos.X)*16, int(pos.X)*16+15))
				z := int32(r.between(int(pos.Z)*16, int(pos.Z)*16+15))
				for y := v.highest(x, z); y >= 0; y-- {
					p := world.BlockPos{X: x, Y: y, Z: z}
					o := v.at(p)
					if o == block.Air() || o.Leaves() || o.Name() == "minecraft:snow_layer" {
						continue
					}
					up := side(p, block.Up)
					if now := v.at(up); o.Name() == "minecraft:grass_block" && (now == block.Air() || now.Name() == "minecraft:snow_layer") {
						v.put(up, block.Of("short_grass"))
					}
					break
				}
			}
		}
		l.ores(pos, r, v, b.ores)
	}
	l.findSpawn()
	return l
}

// smooth is how much the land beside a place counts for its height.
var smooth = func() (k [5]float64) {
	for i := range k {
		d := 0.5 * float64(i-2)
		k[i] = math.Sqrt(4) * math.Exp(-(d*d)/2)
	}
	return k
}()

func normalGround(pos world.ChunkPos, noise *simplex, biomeAt func(x, z int) *biome) *world.Chunk {
	const pad = 2
	c := world.NewChunk(oceanBiome)
	var near [16 + 2*pad][16 + 2*pad]*biome
	one := true
	for x := range near {
		for z := range near[x] {
			near[x][z] = biomeAt(int(pos.X)*16+x-pad, int(pos.Z)*16+z-pad)
			one = one && near[x][z] == near[0][0]
		}
	}
	if one {
		c = world.NewChunk(near[0][0].id)
	} else {
		all := world.PalettedOf(func(x, _, z uint8) uint32 { return near[x+pad][z+pad].id })
		for _, s := range c.Subs {
			s.Biomes = all.Clone()
		}
	}

	var low, high [16][16]float64
	weights := 0.0
	for _, k := range smooth {
		weights += k
	}
	var lowX, highX [16][16 + 2*pad]float64
	for x := range 16 {
		for z := range 16 + 2*pad {
			for i, k := range smooth {
				lowX[x][z] += (near[x+i][z].low - 1) * k
				highX[x][z] += near[x+i][z].high * k
			}
			lowX[x][z] /= weights
			highX[x][z] /= weights
		}
	}
	lowest, highest := math.Inf(1), math.Inf(-1)
	for x := range 16 {
		for z := range 16 {
			if one {
				low[x][z], high[x][z] = near[0][0].low-1, near[0][0].high
			} else {
				for i, k := range smooth {
					low[x][z] += lowX[x][z+i] * k
					high[x][z] += highX[x][z+i] * k
				}
				low[x][z] /= weights
				high[x][z] /= weights
			}
			lowest, highest = math.Min(lowest, low[x][z]), math.Max(highest, high[x][z])
		}
	}
	from, to := int(math.Floor(math.Floor(lowest)/8))*8, int(math.Ceil(math.Ceil(highest)/8))*8
	box := noise.noiseBox(pos, from, to-from)
	air, stone, water, bedrock := block.Air(), block.Of("stone"), block.Of("water"), block.Of("bedrock")
	full := from >> 4 << 4 // it's all stone up to there
	land := lands.Get().(*[256][landTop]block.ID)
	defer lands.Put(land)
	for x := range 16 {
		for z := range 16 {
			col := land[x<<4|z][:]
			for y := range col {
				col[y] = air
			}
			for y := range full {
				col[y] = stone
			}
			col[0] = bedrock
			a, b := low[x][z], high[x][z]
			half := (b - a) / 2
			for y := full; float64(y) < a; y++ {
				col[y] = stone
			}
			for y := int(math.Floor(a)); float64(y) <= math.Max(b, seaLevel); y++ {
				v := -1.0
				if y <= to {
					v = box.at(x, y, z) - 1/half*(float64(y)-half-a)
				}
				if v > 0 {
					col[y] = stone
				} else if y <= seaLevel {
					col[y] = water
				}
			}
			cover(col, near[x+pad][z+pad].cover, air, water)
		}
	}
	var blocks [4096]block.ID
	for i := range landTop / 16 {
		some := false
		for j := range land {
			part := land[j][i*16:][:16]
			copy(blocks[j*16:], part)
			for _, id := range part {
				some = some || id != air
			}
		}
		if some {
			c.Subs[i-world.MinY>>4].Layers = []*world.Paletted{world.PalettedFrom(&blocks)}
		}
	}
	return c
}

// landTop is above the highest place that the ground of a normal world can reach.
const landTop = 128

var lands = sync.Pool{New: func() any { return new([256][landTop]block.ID) }}

// cover puts grass, sand, ... on the stone of a column.
func cover(col []block.ID, with []block.ID, air, water block.ID) {
	y := len(col) - 1
	for ; y > 0 && (col[y] == air || col[y] == water); y-- {
	}
	if !with[0].Solid() {
		y++
	}
	y = min(len(col)-1, y)
	for i, id := range with {
		at := y - i
		if at < 0 {
			return
		}
		if col[at] == air && id.Solid() {
			return
		}
		if col[at] == water && !id.Solid() {
			continue
		}
		col[at] = id
	}
}

// ---- the Nether

func newNether(seed int64) *landscape {
	l := newLandscape(seed)
	noise := newSimplex(newPMRandom(seed), 4, 1.0/4, 1.0/64)
	bedrock, rack, lava := block.Of("bedrock"), block.Of("netherrack"), block.Of("lava")
	l.ground = func(pos world.ChunkPos) *world.Chunk {
		c := world.NewChunk(8)
		noise := noise.noiseBox(pos, 0, 128)
		for i := range 8 {
			c.Subs[i-world.MinY>>4].Layers = []*world.Paletted{world.PalettedOf(func(bx, by, bz uint8) uint32 {
				x, y, z := int(bx), i*16+int(by), int(bz)
				switch {
				case y == 0 || y == 127:
					return uint32(bedrock)
				case math.Abs(float64(64-y))/64-noise.at(x, y, z)-0.5 > 0:
					return uint32(rack)
				case y <= 32:
					return uint32(lava)
				}
				return uint32(block.Air())
			})}
		}
		return c
	}
	ores := []oreKind{{block.Of("quartz_ore"), rack, 16, 14, 10, 117}}
	l.things = func(l *landscape, pos world.ChunkPos, r *pmRandom, v *landView) { l.ores(pos, r, v, ores) }
	l.start = world.BlockPos{X: 8, Y: 64, Z: 8}
	for r := int32(0); r < 400; r++ { // the nearest cave
		p := world.ChunkPos{X: r % 20, Z: r / 20}
		c := l.base(p)
		for y := int32(34); y < 110; y++ {
			if c.Block(8, y-1, 8, 0) == rack && c.Block(8, y, 8, 0) == block.Air() && c.Block(8, y+1, 8, 0) == block.Air() {
				l.start = world.BlockPos{X: p.X*16 + 8, Y: y, Z: p.Z*16 + 8}
				return l
			}
		}
	}
	return l
}
