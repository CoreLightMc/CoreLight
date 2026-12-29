package server

import (
	"math"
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
func (s *simplex) noiseBox(pos world.ChunkPos, from, height int) func(x, y, z int) float64 {
	high := height/8 + 1
	points := make([]float64, 5*5*high)
	for x := range 5 {
		for z := range 5 {
			for y := range high {
				points[(x*5+z)*high+y] = s.noise3(float64(int(pos.X)*16+x*4), float64(from+y*8), float64(int(pos.Z)*16+z*4))
			}
		}
	}
	return func(x, y, z int) float64 {
		y -= from
		if y >= height {
			return points[(x/4*5+z/4)*high+high-1] // only asked for at the very top
		}
		px, py, pz := x/4, y/8, z/4
		at := func(a, b, c int) float64 { return points[((px+a)*5+pz+c)*high+py+b] }
		dx, dy, dz := float64(x%4)/4, float64(y%8)/8, float64(z%4)/4
		mix := func(b, c int) float64 { return at(0, b, c)*(1-dx) + at(1, b, c)*dx }
		low := mix(0, 0)*(1-dz) + mix(0, 1)*dz
		top := mix(1, 0)*(1-dz) + mix(1, 1)*dz
		return (1-dy)*low + dy*top
	}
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
	extras map[world.ChunkPos]func() []extra
	oldB   []world.ChunkPos
	oldE   []world.ChunkPos
}

type extra struct {
	at world.BlockPos
	id block.ID
}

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
	return &landscape{seed: seed, bases: map[world.ChunkPos]func() *world.Chunk{}, extras: map[world.ChunkPos]func() []extra{}}
}

func (l *landscape) base(pos world.ChunkPos) *world.Chunk {
	return remember(&l.mu, l.bases, &l.oldB, pos, func() *world.Chunk { return l.ground(pos) })
}

// landView is the ground of a chunk and its neighbours with what one chunk has put there.
type landView struct {
	l   *landscape
	mid world.ChunkPos
	set map[world.BlockPos]block.ID
	out []extra
	top map[[2]int32]int32 // the highest block that was put there
}

func (v *landView) at(p world.BlockPos) block.ID {
	if id, ok := v.set[p]; ok {
		return id
	}
	c := p.Chunk()
	if p.Y < world.MinY || p.Y >= world.MaxY || c.X < v.mid.X-1 || c.X > v.mid.X+1 || c.Z < v.mid.Z-1 || c.Z > v.mid.Z+1 {
		return block.Missing
	}
	return v.l.base(c).Block(uint8(p.X&15), p.Y, uint8(p.Z&15), 0)
}

func (v *landView) put(p world.BlockPos, id block.ID) {
	v.set[p] = id
	v.out = append(v.out, extra{p, id})
	if k := [2]int32{p.X, p.Z}; id != block.Air() {
		if y, ok := v.top[k]; !ok || p.Y > y {
			v.top[k] = p.Y
		}
	}
}

func (v *landView) highest(x, z int32) int32 {
	c := world.BlockPos{X: x, Z: z}.Chunk()
	y := v.l.base(c).Highest(uint8(x&15), uint8(z&15))
	if t, ok := v.top[[2]int32{x, z}]; ok {
		y = max(y, t)
	}
	return y
}

func (l *landscape) extra(pos world.ChunkPos) []extra {
	return remember(&l.mu, l.extras, &l.oldE, pos, func() []extra {
		v := &landView{l: l, mid: pos, set: map[world.BlockPos]block.ID{}, top: map[[2]int32]int32{}}
		l.things(l, pos, l.random(pos), v)
		return v.out
	})
}

func (l *landscape) random(pos world.ChunkPos) *pmRandom {
	return newPMRandom(0xdeadbeef ^ int64(pos.X)<<8 ^ int64(pos.Z) ^ l.seed)
}

func (l *landscape) chunk(pos world.ChunkPos) *world.Chunk {
	c := l.base(pos).Clone()
	for x := pos.X - 1; x <= pos.X+1; x++ {
		for z := pos.Z - 1; z <= pos.Z+1; z++ {
			for _, e := range l.extra(world.ChunkPos{X: x, Z: z}) {
				if e.at.Chunk() != pos {
					continue
				}
				bx, bz := uint8(e.at.X&15), uint8(e.at.Z&15)
				if old := c.Block(bx, e.at.Y, bz, 0); old.Log() && !e.id.Log() || !e.id.Solid() && old.Solid() {
					continue // the trees of two chunks grow into each other
				}
				c.SetBlock(bx, e.at.Y, bz, 0, e.id)
			}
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
			for yy := max(1, int(cy-radius)); yy <= int(cy+radius); yy++ {
				if square(xx, cx)+square(yy, cy) >= 1 {
					continue
				}
				for zz := int(cz - radius); zz <= int(cz+radius); zz++ {
					if p := (world.BlockPos{X: int32(xx), Y: int32(yy), Z: int32(zz)}); square(xx, cx)+square(yy, cy)+square(zz, cz) < 1 && v.at(p) == k.in {
						v.put(p, k.id)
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
	first := world.NewPaletted(near[0][0].id)
	for x := range uint8(16) {
		for z := range uint8(16) {
			if id := near[x+pad][z+pad].id; id != near[0][0].id {
				for y := range uint8(16) {
					first.Set(x, y, z, id)
				}
			}
		}
	}
	for _, s := range c.Subs {
		s.Biomes = first.Clone()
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
	at := noise.noiseBox(pos, from, to-from)
	stone, water, bedrock := block.Of("stone"), block.Of("water"), block.Of("bedrock")
	full := from >> 4
	for y := range full { // whole subchunks of stone
		c.Subs[y-world.MinY>>4].Layers = []*world.Paletted{world.NewPaletted(uint32(stone))}
	}
	for x := range 16 {
		for z := range 16 {
			set := func(y int, id block.ID) { c.SetBlock(uint8(x), int32(y), uint8(z), 0, id) }
			set(0, bedrock)
			a, b := low[x][z], high[x][z]
			half := (b - a) / 2
			for y := full * 16; float64(y) < a; y++ {
				set(y, stone)
			}
			for y := int(math.Floor(a)); float64(y) <= math.Max(b, seaLevel); y++ {
				v := -1.0
				if y <= to {
					v = at(x, y, z) - 1/half*(float64(y)-half-a)
				}
				if v > 0 {
					set(y, stone)
				} else if y <= seaLevel {
					set(y, water)
				}
			}
			cover(c, uint8(x), uint8(z), near[x+pad][z+pad].cover)
		}
	}
	return c
}

// cover puts grass, sand, ... on the stone.
func cover(c *world.Chunk, x, z uint8, with []block.ID) {
	y := c.Highest(x, z)
	for ; y > 0 && c.Block(x, y, z, 0).Transparent(); y-- {
	}
	if !with[0].Solid() {
		y++
	}
	y = min(127, y)
	for i, id := range with {
		at := y - int32(i)
		if at < 0 {
			return
		}
		old := c.Block(x, at, z, 0)
		if old == block.Air() && id.Solid() {
			return
		}
		if old.Liquid() && !id.Solid() {
			continue
		}
		c.SetBlock(x, at, z, 0, id)
	}
}

// ---- the Nether

func newNether(seed int64) *landscape {
	l := newLandscape(seed)
	noise := newSimplex(newPMRandom(seed), 4, 1.0/4, 1.0/64)
	bedrock, rack, lava := block.Of("bedrock"), block.Of("netherrack"), block.Of("lava")
	l.ground = func(pos world.ChunkPos) *world.Chunk {
		c := world.NewChunk(8)
		at := noise.noiseBox(pos, 0, 128)
		for i := range 8 {
			c.Subs[i-world.MinY>>4].Layers = []*world.Paletted{world.PalettedOf(func(bx, by, bz uint8) uint32 {
				x, y, z := int(bx), i*16+int(by), int(bz)
				switch {
				case y == 0 || y == 127:
					return uint32(bedrock)
				case math.Abs(float64(64-y))/64-at(x, y, z)-0.5 > 0:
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
