package server

import (
	"corelight/block"
	"corelight/world"
)

// tree collects the blocks of a tree. It's used in worlds, and when land is made.
type tree struct {
	dice
	look   func(world.BlockPos) block.ID
	blocks map[world.BlockPos]block.ID
	order  []world.BlockPos // in which the blocks came
}

// dice is a source of random numbers.
type dice interface {
	IntN(n int) int
	Int32N(n int32) int32
	Float64() float64
}

func newTree(r dice, look func(world.BlockPos) block.ID) *tree {
	return &tree{dice: r, look: look, blocks: map[world.BlockPos]block.ID{}}
}

func (t *tree) put(p world.BlockPos, id block.ID) {
	if _, ok := t.blocks[p]; !ok {
		t.order = append(t.order, p)
	}
	t.blocks[p] = id
}

func (t *tree) at(p world.BlockPos) block.ID {
	if id, ok := t.blocks[p]; ok {
		return id
	}
	return t.look(p)
}

// room tells whether a tree may grow through a block.
func room(id block.ID) bool {
	return id != block.Missing && (id.Replaceable() || id.Sapling() || id.Leaves() || id.Name() == "minecraft:azalea" || id.Name() == "minecraft:flowering_azalea")
}

func (t *tree) leaf(p world.BlockPos, id block.ID) {
	if o := t.at(p); o != block.Missing && !o.Solid() {
		t.put(p, id)
	}
}

// fits tells whether a tree of that height has enough space.
func (t *tree) fits(p world.BlockPos, height int) bool {
	r := int32(0)
	for y := 0; y < height+3; y++ {
		if y == 1 || y == height {
			r++
		}
		for x := -r; x <= r; x++ {
			for z := -r; z <= r; z++ {
				if at := p.Add(x, int32(y), z); at.Y >= world.MaxY || !room(t.at(at)) {
					return false
				}
			}
		}
	}
	return true
}

// grow makes a tree whose lowest log is at p. It returns false if there's no room, or no such tree.
func (t *tree) grow(kind string, p world.BlockPos) bool {
	switch kind {
	case "oak":
		return t.plain(p, "oak", 4+t.IntN(3))
	case "birch":
		more := 0
		if t.IntN(39) == 0 {
			more = 5
		}
		return t.plain(p, "birch", 5+t.IntN(3)+more)
	case "jungle":
		return t.plain(p, "jungle", 8)
	case "spruce":
		return t.spruce(p)
	case "acacia":
		return t.acacia(p)
	case "azalea", "flowering_azalea":
		return t.azalea(p)
	case "crimson_fungus", "warped_fungus":
		return t.fungus(p, kind == "crimson_fungus")
	}
	return false
}

func (t *tree) trunk(p world.BlockPos, kind string, height int) block.ID {
	t.put(side(p, block.Down), block.Of("dirt"))
	for y := range height {
		if at := p.Add(0, int32(y), 0); room(t.at(at)) {
			t.put(at, block.Of(kind+"_log"))
		}
	}
	return block.Of(kind + "_leaves")
}

func (t *tree) plain(p world.BlockPos, kind string, height int) bool {
	if !t.fits(p, height) {
		return false
	}
	leaves := t.trunk(p, kind, height-1)
	for y := -3; y <= 0; y++ {
		mid := int32(1 - y/2)
		for x := -mid; x <= mid; x++ {
			for z := -mid; z <= mid; z++ {
				if (x == mid || x == -mid) && (z == mid || z == -mid) && (y == 0 || t.IntN(2) == 0) {
					continue
				}
				t.leaf(p.Add(x, int32(height+y), z), leaves)
			}
		}
	}
	return true
}

func (t *tree) spruce(p world.BlockPos) bool {
	height := 6 + t.IntN(4)
	if !t.fits(p, height) {
		return false
	}
	leaves := t.trunk(p, "spruce", height-t.IntN(3))
	size := height - 1 - t.IntN(2)
	widest, radius := int32(2+t.IntN(2)), int32(t.IntN(2))
	most, least := int32(1), int32(0)
	for y := 0; y <= size; y++ {
		for x := -radius; x <= radius; x++ {
			for z := -radius; z <= radius; z++ {
				if radius > 0 && (x == radius || x == -radius) && (z == radius || z == -radius) {
					continue
				}
				t.leaf(p.Add(x, int32(height-y), z), leaves)
			}
		}
		if radius >= most {
			radius, least = least, 1
			most = min(most+1, widest)
		} else {
			radius++
		}
	}
	return true
}

func (t *tree) acacia(p world.BlockPos) bool {
	if !t.fits(p, 5) {
		return false
	}
	height := 5 + t.IntN(3) + t.IntN(3)
	first := height - 1 - t.IntN(4)
	leaves, log := t.trunk(p, "acacia", first+1), block.Of("acacia_log")
	branch := func(from int, f block.Face, sideways, length int) world.BlockPos {
		at := p.Add(0, int32(from), 0)
		for i := range length {
			at = side(at, block.Up)
			if i < sideways {
				at = side(at, f)
			}
			if o := t.at(at); o == block.Missing || !room(o) && o != log {
				break
			}
			t.put(at, log)
		}
		return at
	}
	layer := func(at world.BlockPos, radius, far int32) {
		for x := -radius; x <= radius; x++ {
			for z := -radius; z <= radius; z++ {
				if to := at.Add(x, 0, z); max(x, -x)+max(z, -z) <= far {
					if o := t.at(to); o != block.Missing && o.Replaceable() {
						t.put(to, leaves)
					}
				}
			}
		}
	}
	f := block.Horizontal[t.IntN(4)]
	tip := branch(first, f, 1+t.IntN(3), height-first)
	layer(tip, 3, 5)
	layer(side(tip, block.Up), 2, 2)
	if g := block.Horizontal[t.IntN(4)]; g != f {
		n := 1 + t.IntN(3)
		tip = branch(first-t.IntN(2), g, n, n)
		layer(tip, 2, 3)
		layer(side(tip, block.Up), 1, 2)
	}
	return true
}

func (t *tree) azalea(p world.BlockPos) bool {
	if !t.fits(p, 4+t.IntN(3)) {
		return false
	}
	height := min(4+t.IntN(2), 5)
	t.put(side(p, block.Down), block.Of("dirt_with_roots"))
	f := block.Horizontal[t.IntN(4)]
	aside := min(2, height-2)
	straight := min(height-aside, 3)
	total := straight + aside + 1
	at := p
	var ends []world.BlockPos
	for i := range total {
		if i >= straight {
			at = side(at, f)
		}
		if room(t.at(at)) {
			t.put(at, block.Of("oak_log"))
		}
		if i >= 3 {
			ends = append(ends, at)
		}
		if i < straight+aside-1 {
			at = side(at, block.Up)
		}
	}
	for _, end := range ends {
		for range 50 {
			to := end.Add(t.Int32N(3)-t.Int32N(3), t.Int32N(2)-t.Int32N(2), t.Int32N(3)-t.Int32N(3))
			if o := t.at(to); o != block.Missing && room(o) {
				leaves := "azalea_leaves"
				if t.IntN(4) == 0 {
					leaves = "azalea_leaves_flowered"
				}
				t.put(to, block.Of(leaves))
			}
		}
	}
	return true
}

func (t *tree) fungus(p world.BlockPos, crimson bool) bool {
	stem, hat := block.Of("warped_stem"), block.Of("warped_wart_block")
	if crimson {
		stem, hat = block.Of("crimson_stem"), block.Of("nether_wart_block")
	}
	light := block.Of("shroomlight")
	height := t.IntN(9) + 4
	if t.IntN(12) == 0 {
		height *= 2
	}
	wide := int32(0)
	if t.Float64() < 0.06 {
		wide = 1
	}
	room := func(at world.BlockPos) bool {
		id := t.at(at)
		if id == block.Missing || at.Y < world.MinY || at.Y >= world.MaxY {
			return false
		}
		n := id.Name()
		return id.Replaceable() || n == "minecraft:crimson_fungus" || n == "minecraft:warped_fungus" || id == hat
	}
	for x := -wide; x <= wide; x++ {
		for z := -wide; z <= wide; z++ {
			for y := range height {
				if at := p.Add(x, int32(y), z); (wide == 0 || x == 0 || z == 0 || t.Float64() < 0.1) && room(at) {
					t.put(at, stem)
				}
			}
		}
	}
	vines := func(at world.BlockPos) {
		n := t.IntN(5) + 1
		if t.IntN(7) == 0 {
			n *= 2
		}
		for i := range n {
			if at = side(at, block.Down); !room(at) || t.at(at) == hat {
				return
			}
			t.put(at, block.Of("weeping_vines").Grown(min(25, 23+i)))
		}
	}
	put := func(at world.BlockPos, lamp, hats, vine float64) {
		if t.Float64() < lamp {
			t.put(at, light)
		} else if t.Float64() < hats {
			t.put(at, hat)
			if crimson && t.Float64() < vine {
				vines(at)
			}
		}
	}
	size := min(t.IntN(1+height/3)+5, height)
	from := height - size
	for y := from; y <= height; y++ {
		r := int32(1)
		if y < height-t.IntN(3) {
			r = 2
		}
		if size > 8 && y < from+4 {
			r = 3
		}
		r += wide
		for x := -r; x <= r; x++ {
			for z := -r; z <= r; z++ {
				edgeX, edgeZ := x == r || x == -r, z == r || z == -r
				inside := !edgeX && !edgeZ && y != height
				at := p.Add(x, int32(y), z)
				switch {
				case !room(at):
				case y < from+3:
					if !inside {
						if t.at(side(at, block.Down)) == hat {
							t.put(at, hat)
						} else if t.Float64() < 0.15 {
							t.put(at, hat)
							if crimson && t.IntN(11) == 0 {
								vines(at)
							}
						}
					}
				case inside:
					put(at, 0.1, 0.2, 0.1)
				case edgeX && edgeZ:
					put(at, 0.01, 0.7, 0.083)
				default:
					put(at, 0.0005, 0.98, 0.07)
				}
			}
		}
	}
	return true
}
