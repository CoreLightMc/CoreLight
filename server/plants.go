package server

import (
	"math/rand/v2"
	"strings"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

func chance(one, of int) bool { return rand.IntN(of) < one }

// around picks a block near another one: up to one away to the sides, and from low to high above it.
func around(p world.BlockPos, low, high int32) world.BlockPos {
	return p.Add(rand.Int32N(3)-1, low+rand.Int32N(high-low+1), rand.Int32N(3)-1)
}

// RandomTick is what may happen to a block at a random moment: a plant grows, ice melts, fire spreads.
func (w *World) RandomTick(p world.BlockPos) {
	id := w.loaded(p)
	if id == block.Missing || !id.Ticks() {
		return
	}
	up := side(p, block.Up)
	n := id.Vanilla()
	switch n {
	case "grass_block":
		above := w.loaded(up)
		dim := above != block.Missing && above.LightFilter() >= 2
		if dim && !w.bright(up, 4) {
			w.spread(p, block.Of("dirt"), p)
		} else if w.bright(up, 9) {
			for range 4 {
				to := around(p, -3, 1)
				if w.loaded(to).Is(block.Of("dirt")) {
					if over := side(to, block.Up); w.loaded(over) != block.Missing && w.loaded(over).LightFilter() < 2 && w.bright(over, 4) {
						w.spread(to, id, p)
					}
				}
			}
		}
	case "mycelium":
		if to := around(p, -2, 2); w.loaded(to).Is(block.Of("dirt")) && w.loaded(side(to, block.Up)).Transparent() {
			w.spread(to, id, p)
		}
	case "crimson_nylium", "warped_nylium":
		if above := w.loaded(up); above != block.Missing && !above.Transparent() {
			w.spread(p, block.Of("netherrack"), p)
			return
		}
		for range 4 {
			if to := around(p, -2, 0); w.loaded(to).Is(block.Of("netherrack")) && w.loaded(side(to, block.Up)).Transparent() {
				w.spread(to, id, p)
			}
		}
	case "farmland":
		w.farmland(p, id)
	case "wheat", "beetroot", "carrots", "potatoes":
		if id.Age() < 7 && w.cropGrows(p, id) {
			w.grow(p, id.Grown(id.Age()+1), nil)
		}
	case "melon_stem", "pumpkin_stem":
		w.stem(p, id)
	case "torchflower_crop":
		if w.cropGrows(p, id) {
			w.grow(p, nextTorchflower(id), nil)
		}
	case "pitcher_crop":
		if !id.Bit("upper_block_bit") && w.cropGrows(p, id) {
			w.growPitcher(p, id, nil)
		}
	case "nether_wart":
		if id.Age() < 3 && chance(1, 11) {
			w.grow(p, id.Grown(id.Age()+1), nil)
		}
	case "sweet_berry_bush":
		if id.Age() < 3 && chance(1, 3) {
			w.grow(p, id.Grown(id.Age()+1), nil)
		}
	case "cocoa":
		if id.Age() < 2 && chance(1, 5) {
			w.grow(p, id.Grown(id.Age()+1), nil)
		}
	case "reeds":
		w.reeds(p, id)
	case "cactus":
		w.cactus(p, id, chance)
	case "bamboo", "bamboo_sapling":
		switch {
		case id.Bit("age_bit"):
			if !w.bright(p, 9) || !w.growBamboo(p, id, 12+int(uint32(p.X*73856093^p.Z*19349663)%5), 1, nil) {
				w.change(p, id.WithBit("age_bit", false))
			}
		case w.loaded(up).Replaceable():
			w.change(p, id.WithBit("age_bit", true))
		}
	case "cave_vines", "cave_vines_body_with_berries", "cave_vines_head_with_berries":
		w.caveVines(p, id)
	case "twisting_vines", "weeping_vines":
		if id.Age() < 25 && chance(1, 10) && w.loaded(side(p, vineWay(id))).Replaceable() {
			w.growVine(p, id, 1, nil)
		}
	case "chorus_flower":
		w.chorus(p, id)
	case "ice":
		if w.lampBeside(p, 12) {
			w.melt(p, block.Of("water"))
		}
	case "frosted_ice":
		w.frostedIce(p, id)
	case "snow_layer":
		if w.lightAt(p, true, false, 12) >= 12 {
			w.melt(p, block.Air())
		}
	case "budding_amethyst":
		if chance(1, 5) {
			w.amethyst(p)
		}
	case "fire":
		w.fire(p, id)
	case "lit_redstone_ore", "lit_deepslate_redstone_ore":
		w.change(p, block.Of(strings.TrimPrefix(n, "lit_")))
	default:
		switch {
		case id.Leaves():
			w.leaves(p, id)
		case id.Sapling():
			if chance(1, 7) && w.bright(p, 8) {
				if id.Property("age_bit") != nil && !id.Bit("age_bit") {
					w.change(p, id.WithBit("age_bit", true))
				} else {
					w.growTree(p, id, nil)
				}
			}
		}
	}
}

// lampBeside tells whether light comes to one of the blocks around.
func (w *World) lampBeside(p world.BlockPos, level int) bool {
	for f := block.Down; f <= block.East; f++ {
		if w.lightAt(side(p, f), true, false, level) >= level {
			return true
		}
	}
	return false
}

// ---- fields

func (w *World) farmland(p world.BlockPos, id block.ID) {
	wet := false
	for y := int32(0); y <= 1 && !wet; y++ {
		for x := int32(-4); x <= 4 && !wet; x++ {
			for z := int32(-4); z <= 4; z++ {
				if o := w.loaded(p.Add(x, y, z)); o == block.Missing || o.Water() { // it doesn't dry out at the edge of the loaded land
					wet = true
					break
				}
			}
		}
	}
	old, now := id.Int("moisturized_amount"), 7
	if !wet {
		now = old - 1
	}
	switch {
	case now < 0:
		w.SetBlock(p, block.Of("dirt"))
		w.Update(p)
	case now != old:
		e := Call(w.s, &FarmlandHydrationEvent{World: w, Pos: p, Old: old, New: now})
		if !e.Cancelled() && w.loaded(p) == id {
			w.change(p, id.WithInt("moisturized_amount", max(0, min(7, e.New))))
		}
	}
}

// cropGrows tells whether a crop gets on: faster on wet farmland and in rows, and only with light.
func (w *World) cropGrows(p world.BlockPos, id block.ID) bool {
	speed := 1.0
	field := func(at world.BlockPos, wet, dry float64) bool {
		f := w.loaded(at)
		if f == block.Missing || f.Name() != "minecraft:farmland" {
			return false
		}
		if f.Int("moisturized_amount") > 0 {
			speed += wet
		} else {
			speed += dry
		}
		return true
	}
	field(side(p, block.Down), 3, 1)
	xRow, zRow, mixed := false, false, false
	for x := int32(-1); x <= 1; x++ {
		for z := int32(-1); z <= 1; z++ {
			if x == 0 && z == 0 || !field(p.Add(x, -1, z), 0.75, 0.25) {
				continue
			}
			if o := w.loaded(p.Add(x, 0, z)); o != block.Missing && o.Is(id) {
				switch {
				case x == 0:
					zRow = true
				case z == 0:
					xRow = true
				default:
					mixed = true
				}
			}
		}
	}
	if mixed || xRow && zRow {
		speed /= 2
	}
	return rand.IntN(int(25/speed)+1) == 0 && w.brightByDay(p, 9)
}

func (w *World) stem(p world.BlockPos, id block.ID) {
	if id.Int("facing_direction") > 1 || !w.cropGrows(p, id) {
		return
	}
	if id.Age() < 7 {
		w.grow(p, id.Grown(id.Age()+1), nil)
		return
	}
	fruit := stemFruit(id)
	for _, f := range block.Horizontal {
		if o := w.loaded(side(p, f)); o != block.Missing && o.Is(fruit) {
			return
		}
	}
	f := block.Horizontal[rand.IntN(4)]
	at := side(p, f)
	if below := w.loaded(side(at, block.Down)); w.loaded(at) == block.Air() && below != block.Missing && below.Earth() && w.grow(at, fruit, nil) && w.loaded(p) == id {
		w.change(p, id.WithInt("facing_direction", int(f)))
	}
}

func stemFruit(id block.ID) block.ID {
	if id.Name() == "minecraft:melon_stem" {
		return block.Of("melon_block")
	}
	return block.Of("pumpkin")
}

func nextTorchflower(id block.ID) block.ID {
	if id.Age() > 0 {
		return block.Of("torchflower")
	}
	return id.Grown(1)
}

func (w *World) growPitcher(p world.BlockPos, id block.ID, by *Player) bool {
	if id.Bit("upper_block_bit") {
		p = side(p, block.Down)
		if id = w.loaded(p); id == block.Missing || id.Name() != "minecraft:pitcher_crop" {
			return false
		}
	}
	age := id.Age() + 1
	if age > 4 {
		return false
	}
	if age < 3 {
		return w.grow(p, id.Grown(age), by)
	}
	up := side(p, block.Up)
	if o := w.loaded(up); o != block.Air() && (o == block.Missing || !o.Is(id)) {
		return false
	}
	now := id.Grown(age)
	return w.growAll(p, map[world.BlockPos]block.ID{p: now.WithBit("upper_block_bit", false), up: now.WithBit("upper_block_bit", true)}, by)
}

// growAll lets a plant of several blocks grow.
func (w *World) growAll(p world.BlockPos, blocks map[world.BlockPos]block.ID, by *Player) bool {
	if len(blocks) == 0 {
		return false
	}
	was := w.loaded(p)
	e := Call(w.s, &StructureGrowEvent{World: w, Pos: p, Blocks: blocks, Player: by})
	if e.Cancelled() || w.loaded(p) != was {
		return false
	}
	changed := make([]world.BlockPos, 0, len(e.Blocks))
	for at, id := range e.Blocks {
		if at.Y >= world.MinY && at.Y < world.MaxY && w.loaded(at) != block.Missing && w.loaded(at) != id {
			w.set(at, id)
			changed = append(changed, at)
		}
	}
	w.Update(changed...)
	return true
}

// ---- plants that grow high

func (w *World) reeds(p world.BlockPos, id block.ID) {
	if below := w.loaded(side(p, block.Down)); below == block.Missing || below.Is(id) {
		return
	}
	if !id.Stays(w.near(p)) {
		w.Break(p)
		return
	}
	if id.Age() < 15 {
		w.change(p, id.Grown(id.Age()+1))
	} else {
		w.growReeds(p, id, nil)
	}
}

func (w *World) growReeds(p world.BlockPos, id block.ID, by *Player) (grew bool) {
	for y := int32(1); y < 3; y++ {
		at := p.Add(0, y, 0)
		if o := w.loaded(at); o == block.Air() {
			if !w.grow(at, id.Grown(0), by) {
				break
			}
			grew = true
		} else if o == block.Missing || !o.Is(id) {
			break
		}
	}
	if now := w.loaded(p); now.Is(id) {
		w.change(p, id.Grown(0))
	}
	return grew
}

func (w *World) cactus(p world.BlockPos, id block.ID, bloomChance func(int, int) bool) {
	up := side(p, block.Up)
	if w.loaded(up) != block.Air() || up.Y >= world.MaxY {
		return
	}
	height := int32(1)
	for height < 3 && w.loaded(p.Add(0, -height, 0)).Is(id) {
		height++
	}
	if t, ok := block.Lookup("cactus_flower"); ok && id.Age() == 9 {
		free := true
		for _, f := range block.Horizontal {
			if o := w.loaded(side(up, f)); o == block.Missing || o.Solid() {
				free = false
			}
		}
		one := 10
		if height >= 3 {
			one = 25
		}
		if free && bloomChance(one, 100) {
			if w.grow(up, t.States[0], nil) && w.loaded(p) == id {
				w.change(p, id.Grown(0))
			}
			return
		}
	}
	if id.Age() < 15 {
		w.change(p, id.Grown(id.Age()+1))
		return
	}
	w.change(p, id.Grown(0))
	if height < 3 {
		w.grow(up, id.Grown(0), nil)
	}
}

// growBamboo lets a bamboo, or its sapling, grow at its top.
func (w *World) growBamboo(p world.BlockPos, id block.ID, highest, amount int, by *Player) bool {
	up := side(p, block.Up)
	if o := w.loaded(up); o == block.Missing || !o.Replaceable() || up.Y >= world.MaxY {
		return false
	}
	leaves := func(b block.ID, size string) block.ID { return b.WithText("bamboo_leaf_size", size) }
	if id.Name() == "minecraft:bamboo_sapling" {
		b := block.Of("bamboo").WithBit("age_bit", false).WithText("bamboo_stalk_thickness", "thin")
		return w.growAll(p, map[world.BlockPos]block.ID{p: leaves(b, "no_leaves"), up: leaves(b, "small_leaves")}, by)
	}
	height := 1
	for w.loaded(p.Add(0, -int32(height), 0)).Is(id) {
		if height++; height >= highest {
			return false
		}
	}
	now := height + amount
	stem := leaves(id.WithBit("age_bit", false), "no_leaves")
	if now >= 4 {
		stem = stem.WithText("bamboo_stalk_thickness", "thick")
	}
	small, large := leaves(stem, "small_leaves"), leaves(stem, "large_leaves")
	var parts []block.ID // from the top down
	switch {
	case now == 2:
		parts = []block.ID{small}
	case now == 3:
		parts = []block.ID{small, small}
	case now == 4:
		parts = []block.ID{large, small, stem, stem}
	case now > 4:
		parts = []block.ID{large, large, small}
		for range min(amount, now-3) {
			parts = append(parts, stem)
		}
	}
	blocks := map[world.BlockPos]block.ID{}
	for i, b := range parts {
		at := p.Add(0, int32(amount-i), 0)
		if o := w.loaded(at); o == block.Missing || !o.Is(id) && !o.Replaceable() {
			return false
		}
		blocks[at] = b
	}
	return w.growAll(p, blocks, by)
}

// vineWay is where the vines of the Nether grow.
func vineWay(id block.ID) block.Face {
	if id.Name() == "minecraft:weeping_vines" {
		return block.Down
	}
	return block.Up
}

func (w *World) growVine(p world.BlockPos, id block.ID, amount int, by *Player) bool {
	way := vineWay(id)
	for o := w.loaded(side(p, way)); o != block.Missing && o.Is(id); o = w.loaded(side(p, way)) {
		p, id = side(p, way), o
	}
	blocks := map[world.BlockPos]block.ID{}
	at := p
	for i := range amount {
		at = side(at, way)
		if o := w.loaded(at); o == block.Missing || !o.Replaceable() || at.Y < world.MinY || at.Y >= world.MaxY {
			break
		}
		blocks[at] = id.Grown(min(25, id.Age()+i+1))
	}
	return w.growAll(p, blocks, by)
}

// caveVine is a cave vine with the right end.
func (w *World) caveVine(p world.BlockPos, age int, berries bool) block.ID {
	n := "cave_vines"
	if berries {
		n = "cave_vines_head_with_berries"
		if below := w.loaded(side(p, block.Down)); below != block.Missing && strings.HasPrefix(below.Name(), "minecraft:cave_vines") {
			n = "cave_vines_body_with_berries"
		}
	}
	return block.Of(n).Grown(age)
}

func (w *World) caveVines(p world.BlockPos, id block.ID) {
	berries := id.Name() != "minecraft:cave_vines"
	if now := w.caveVine(p, id.Age(), berries); now != id {
		w.SetBlock(p, now)
	}
	if down := side(p, block.Down); id.Age() < 25 && chance(1, 10) && w.loaded(down) == block.Air() {
		w.grow(down, w.caveVine(down, id.Age()+1, chance(1, 9)), nil)
	}
}

func (w *World) chorus(p world.BlockPos, id block.ID) {
	if id.Age() >= 5 {
		return
	}
	is := func(at world.BlockPos, name string) bool {
		o := w.loaded(at)
		return o != block.Missing && o.Name() == "minecraft:"+name
	}
	free := func(at world.BlockPos, except block.Face) bool {
		for _, f := range block.Horizontal {
			if f != except && w.loaded(side(at, f)) != block.Air() {
				return false
			}
		}
		return true
	}
	stem, onStone := 0, false
	for ; stem < 5; stem++ {
		if at := p.Add(0, -int32(stem)-1, 0); !is(at, "chorus_plant") {
			onStone = is(at, "end_stone")
			break
		}
	}
	tries := 4
	if onStone {
		tries = 5
	}
	up := side(p, block.Up)
	blocks := map[world.BlockPos]block.ID{}
	high := up.Y < world.MaxY && w.loaded(up) == block.Air() && w.loaded(side(up, block.Up)) == block.Air() && free(up, block.Up) &&
		(w.loaded(side(p, block.Down)) == block.Air() || stem < 5 && (stem <= 1 || stem <= rand.IntN(tries)))
	if high {
		blocks[up] = id
	} else {
		for range rand.IntN(tries) {
			f := block.Horizontal[rand.IntN(4)]
			if at := side(p, f); w.loaded(at) == block.Air() && w.loaded(side(at, block.Down)) == block.Air() && free(at, f.Opposite()) {
				blocks[at] = id.Grown(id.Age() + 1)
			}
		}
	}
	if len(blocks) == 0 {
		w.change(p, id.Grown(5))
		w.Sound(p, types.LevelSoundEvent_CHORUSDEATH)
		return
	}
	blocks[p] = block.Of("chorus_plant")
	if w.growAll(p, blocks, nil) {
		w.Sound(p, types.LevelSoundEvent_CHORUSGROW)
	}
}

// ---- trees

// leaves without a tree near them fall apart.
func (w *World) leaves(p world.BlockPos, id block.ID) {
	if id.Bit("persistent_bit") || !id.Bit("update_bit") {
		return
	}
	alive := w.woodNear(p)
	if !alive && hasHandlers[LeavesDecayEvent](w.s) {
		alive = Call(w.s, &LeavesDecayEvent{World: w, Pos: p, Block: id}).Cancelled()
		if w.loaded(p) != id {
			return
		}
	}
	if alive {
		w.change(p, id.WithBit("update_bit", false))
	} else {
		w.Break(p)
	}
}

// woodNear looks for a log to which leaves lead, at most six blocks away.
func (w *World) woodNear(p world.BlockPos) bool {
	seen := map[world.BlockPos]struct{}{p: {}}
	now := []world.BlockPos{p}
	for far := 0; far <= 4; far++ {
		var next []world.BlockPos
		for _, at := range now {
			for f := block.Down; f <= block.East; f++ {
				to := side(at, f)
				if _, ok := seen[to]; ok {
					continue
				}
				seen[to] = struct{}{}
				switch o := w.loaded(to); {
				case o == block.Missing || o.Log():
					return true
				case o.Leaves():
					next = append(next, to)
				}
			}
		}
		now = next
	}
	return false
}

func (w *World) growTree(p world.BlockPos, id block.ID, by *Player) bool {
	t := newTree(rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())), w.loaded)
	if !t.grow(strings.TrimSuffix(id.Vanilla(), "_sapling"), p) {
		return false
	}
	return w.growAll(p, t.blocks, by)
}

// ---- ice, corals and crystals

func (w *World) frostedIce(p world.BlockPos, id block.ID) {
	near := 0
	for x := int32(-1); x <= 1; x++ {
		for z := int32(-1); z <= 1; z++ {
			if x != 0 || z != 0 {
				if o := w.loaded(p.Add(x, 0, z)); o != block.Missing && o.Is(id) {
					near++
				}
			}
		}
	}
	light := false
	if near < 4 || chance(1, 3) {
		for f := block.Down; f <= block.East && !light; f++ {
			light = w.bright(side(p, f), 12-id.Age())
		}
	}
	if !light {
		w.Schedule(p, 20+rand.Int64N(21))
		return
	}
	if w.thaw(p, id) {
		for f := block.Down; f <= block.East; f++ {
			if o := w.loaded(side(p, f)); o != block.Missing && o.Is(id) {
				w.thaw(side(p, f), o)
			}
		}
	}
}

func (w *World) thaw(p world.BlockPos, id block.ID) (gone bool) {
	if id.Age() >= 3 {
		w.melt(p, block.Of("water"))
		return true
	}
	w.change(p, id.Grown(id.Age()+1))
	w.Schedule(p, 20+rand.Int64N(21))
	return false
}

// coral dies without water.
func (w *World) coral(p world.BlockPos, id block.ID) {
	n := id.Vanilla()
	dead, ok := block.Lookup("dead_" + n)
	if strings.HasPrefix(n, "dead_") || !ok || w.left(p).Water() {
		return
	}
	for f := block.Down; f <= block.East; f++ {
		if o := w.loaded(side(p, f)); o == block.Missing || o.Water() {
			return
		}
	}
	now := dead.States[0]
	for name := range id.Data().States {
		now = now.With(name, id.Property(name))
	}
	if e := Call(w.s, &BlockDeathEvent{BlockChange: w.becomes(p, now)}); !e.Cancelled() && w.loaded(p) == id {
		w.change(p, e.New)
	}
}

func (w *World) amethyst(p world.BlockPos) {
	f := block.Face(rand.IntN(6))
	at := side(p, f)
	next := map[string]string{"air": "small_amethyst_bud", "small_amethyst_bud": "medium_amethyst_bud", "medium_amethyst_bud": "large_amethyst_bud",
		"large_amethyst_bud": "amethyst_cluster"}
	o := w.loaded(at)
	if o == block.Missing || at.Y < world.MinY || at.Y >= world.MaxY {
		return
	}
	name, ok := next[o.Vanilla()]
	if !ok {
		return
	}
	if o != block.Air() {
		if is, _ := o.Facing(); is != f {
			return
		}
	}
	w.grow(at, block.Of(name).WithFacing(f), nil)
}

// ---- bone meal

// fertilize uses bone meal on a plant, or puts a bamboo on another one. done is false if nothing can be done with the item there.
func (p *Player) fertilize(pos world.BlockPos, id block.ID) (done bool) {
	w, held := p.loc.World, p.HeldItem()
	n := id.Vanilla()
	if held.Name == "minecraft:bamboo" && (n == "bamboo" || n == "bamboo_sapling") {
		top, tid := w.top(pos, id)
		if w.growBamboo(top, tid, world.MaxY-world.MinY, 1, p) {
			p.useUp(held)
			return true
		}
		return false
	}
	if held.Name != "minecraft:bone_meal" {
		return false
	}
	used, plant := false, true
	switch n {
	case "wheat", "beetroot", "carrots", "potatoes", "melon_stem", "pumpkin_stem":
		used = id.Age() < 7 && w.grow(pos, id.Grown(min(7, id.Age()+2+rand.IntN(4))), p)
	case "torchflower_crop":
		used = w.grow(pos, nextTorchflower(id), p)
	case "pitcher_crop":
		used = w.growPitcher(pos, id, p)
	case "sweet_berry_bush":
		used = id.Age() < 3 && w.grow(pos, id.Grown(id.Age()+1), p)
	case "pink_petals", "wildflowers":
		if n := id.Int("growth"); n < 3 {
			used = w.grow(pos, id.WithInt("growth", n+1), p)
		} else {
			w.spill(pos, []item.Stack{item.PickBlock(id, 1)})
			used = true
		}
	case "cocoa":
		used = id.Age() < 2 && w.grow(pos, id.Grown(id.Age()+1), p)
	case "reeds":
		for o := w.loaded(side(pos, block.Down)); o != block.Missing && o.Is(id); o = w.loaded(side(pos, block.Down)) {
			pos, id = side(pos, block.Down), o
		}
		used = w.growReeds(pos, id, p)
	case "bamboo", "bamboo_sapling":
		top, tid := w.top(pos, id)
		used = w.growBamboo(top, tid, 12+int(uint32(pos.X*73856093^pos.Z*19349663)%5), 1+rand.IntN(2), p)
	case "cave_vines":
		used = w.grow(pos, w.caveVine(pos, id.Age(), true), p)
	case "twisting_vines", "weeping_vines":
		used = w.growVine(pos, id, 1+rand.IntN(5), p)
	case "grass_block":
		if used = w.loaded(side(pos, block.Up)) == block.Air(); used {
			w.growGrass(pos, 8, 2)
		}
	case "crimson_nylium", "warped_nylium":
		if used = w.loaded(side(pos, block.Up)) == block.Air(); used {
			w.growNylium(pos, n == "crimson_nylium")
		}
	default:
		switch {
		case id.Sapling(), n == "azalea", n == "flowering_azalea", n == "crimson_fungus", n == "warped_fungus":
			used = w.growTree(pos, id, p)
		default:
			plant = false
		}
	}
	if used {
		p.useUp(held)
		at := middle(pos)
		w.s.send(w.watching(pos), packet.LevelEventPacket_Create(types.LevelEvent_BONE_MEAL_USE, 15, &at))
	}
	return plant
}

// top is the highest part of a plant.
func (w *World) top(p world.BlockPos, id block.ID) (world.BlockPos, block.ID) {
	for o := w.loaded(side(p, block.Up)); o != block.Missing && o.Is(id); o = w.loaded(side(p, block.Up)) {
		p, id = side(p, block.Up), o
	}
	return p, id
}

var meadow = [...]string{"dandelion", "poppy", "short_grass", "short_grass", "short_grass", "short_grass"}

func (w *World) growGrass(p world.BlockPos, count int, radius int32) {
	for range count {
		at := p.Add(rand.Int32N(2*radius+1)-radius, 1, rand.Int32N(2*radius+1)-radius)
		if w.loaded(at) == block.Air() && w.loaded(side(at, block.Down)).Name() == "minecraft:grass_block" {
			w.SetBlock(at, block.Of(meadow[rand.IntN(len(meadow))]))
		}
	}
}

func (w *World) growNylium(p world.BlockPos, crimson bool) {
	plants := []string{"warped_roots", "warped_roots", "warped_roots", "nether_sprouts", "nether_sprouts", "warped_fungus", "crimson_fungus"}
	if crimson {
		plants = []string{"crimson_roots", "crimson_roots", "crimson_roots", "crimson_fungus", "warped_fungus"}
	}
	for x := int32(-2); x <= 2; x++ {
		for z := int32(-2); z <= 2; z++ {
			at, id := p.Add(x, 1, z), block.Of(plants[rand.IntN(len(plants))])
			if chance(1, 3) && w.loaded(at) == block.Air() && id.Stays(w.near(at)) {
				w.SetBlock(at, id)
			}
		}
	}
}

// ---- how plants and others react to a change beside them

// react is what a block does when something next to it, or the block itself, has changed. It returns true if it has become something else.
func (w *World) react(p world.BlockPos, id block.ID) bool {
	n := id.Vanilla()
	switch n {
	case "farmland", "grass_path":
		if above := w.loaded(side(p, block.Up)); above != block.Missing && above.Solid() {
			w.SetBlock(p, block.Of("dirt"))
			return true
		}
	case "melon_stem", "pumpkin_stem":
		if f := block.Face(id.Int("facing_direction")); f >= block.North {
			if o := w.loaded(side(p, f)); o != block.Missing && !o.Is(stemFruit(id)) {
				w.change(p, id.WithInt("facing_direction", 0))
			}
		}
	case "beacon":
		w.Schedule(p, 80)
	case "bed":
		if _, _, ok := w.bedParts(p, id); !ok {
			w.SetBlock(p, block.Air())
			return true
		}
	case "sponge":
		return w.soak(p)
	case "wet_sponge":
		if w.Nether() {
			w.SetBlock(p, block.Of("sponge"))
			w.levelEvent(p, types.LevelEvent_PARTICLE_EVAPORATE, 0)
			w.Sound(p, types.LevelSoundEvent_FIZZ)
			return true
		}
	case "frosted_ice":
		w.Schedule(p, 20+rand.Int64N(21))
	case "redstone_ore", "deepslate_redstone_ore":
		w.change(p, block.Of("lit_"+n))
	case "fire", "soul_fire":
		return w.fireChanged(p, id)
	case "campfire", "soul_campfire":
		if above := w.loaded(side(p, block.Up)); !id.Bit("extinguished") && above != block.Missing && above.Water() {
			w.lightCampfire(p, id, false)
		}
	case "cauldron":
		if above := w.loaded(side(p, block.Up)); above != block.Missing && above.Water() && (id.Int("fill_level") == 0 || id.Text("cauldron_liquid") == "water" && id.Int("fill_level") < 6) {
			w.fillCauldron(p, id, "water", 6)
		}
	default:
		switch {
		case id.Leaves():
			if !id.Bit("persistent_bit") && !id.Bit("update_bit") {
				w.change(p, id.WithBit("update_bit", true))
			}
		case id.Coral() && !strings.HasPrefix(n, "dead_"):
			w.Schedule(p, 40+rand.Int64N(161))
		default:
			if to, ok := powder(id); ok {
				if q, ok := w.waterBeside(p); ok {
					return w.form(p, to, q)
				}
			}
		}
	}
	return false
}

// waterBeside finds water above or beside a block.
func (w *World) waterBeside(p world.BlockPos) (world.BlockPos, bool) {
	for f := block.Up; f <= block.East; f++ {
		if o := w.loaded(side(p, f)); o != block.Missing && o.Water() {
			return side(p, f), true
		}
	}
	return p, false
}

// powder returns the concrete that a powder becomes in water.
func powder(id block.ID) (block.ID, bool) {
	n, ok := strings.CutSuffix(id.Name(), "_concrete_powder")
	if !ok {
		return id, false
	}
	return block.Of(n + "_concrete"), true
}
