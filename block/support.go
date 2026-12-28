package block

import (
	"strings"
	"sync"
)

// kind groups blocks that behave alike.
type kind uint8

const (
	plain kind = iota
	stairs
	slab
	doubleSlab
	fence
	pane
	wall
	gate
	door
	trapdoor
	torch
	floorSign
	wallSign
	hangingSign
	button
	plate
	chest
	leaves
	head
	rail
	bed
	candle
	candleCake
	carpet
	coralFan
	coralWallFan
	coral
	crop
	doublePlant
	flower // needs earth below
	sapling
	lantern
	campfire
	shulker
	fire
	bud
	pillar
	anvil
)

type traits struct {
	kind        kind
	replaceable bool
	flowable    bool // small things that water washes away
	transparent bool
	hollow      bool // doesn't hold anything on its sides
}

var allTraits = sync.OnceValue(func() map[*Type]traits {
	out := map[*Type]traits{}
	for _, t := range blocks().types {
		if t.custom == nil {
			out[t] = findTraits(t)
		}
	}
	return out
})

func (id ID) traits() traits {
	t := id.Type()
	if t.custom != nil {
		return t.traits
	}
	return allTraits()[t]
}

var (
	crops      = words("wheat beetroot carrots potatoes torchflower_crop pitcher_crop melon_stem pumpkin_stem")
	tallPlants = words("tall_grass large_fern lilac peony rose_bush sunflower pitcher_plant")
	flowers    = words(`dandelion golden_dandelion poppy blue_orchid allium azure_bluet red_tulip orange_tulip white_tulip pink_tulip oxeye_daisy cornflower
		lily_of_the_valley wither_rose torchflower open_eyeblossom closed_eyeblossom short_grass fern bush firefly_bush pink_petals wildflowers
		leaf_litter azalea flowering_azalea sweet_berry_bush crimson_fungus warped_fungus crimson_roots warped_roots nether_sprouts`)
	replaceables = words(`air water flowing_water lava flowing_lava fire soul_fire tall_grass large_fern short_grass fern vine glow_lichen resin_clump
		light_block bubble_column structure_void nether_sprouts crimson_roots warped_roots seagrass deadbush bush short_dry_grass tall_dry_grass
		leaf_litter`)
	flowables = words(`web lever flower_pot redstone_wire trip_wire tripwire_hook powered_repeater unpowered_repeater powered_comparator
		unpowered_comparator cactus_flower deadbush short_dry_grass tall_dry_grass brown_mushroom red_mushroom nether_wart cocoa vine cave_vines
		cave_vines_body_with_berries cave_vines_head_with_berries twisting_vines weeping_vines reeds bamboo_sapling hanging_roots spore_blossom
		snow_layer waterlily small_dripleaf_block pale_hanging_moss frame glow_frame sculk_vein glow_lichen resin_clump mangrove_propagule`)
	hollows = words(`amethyst_cluster small_amethyst_bud medium_amethyst_bud large_amethyst_bud bamboo big_dripleaf cake bell brewing_stand cactus
		daylight_detector daylight_detector_inverted dragon_egg enchanting_table ladder lectern mob_spawner portal end_portal end_gateway
		stonecutter_block stonecutter grindstone conduit decorated_pot heavy_core lightning_rod chorus_plant chorus_flower turtle_egg sniffer_egg
		pointed_dripstone sulfur_spike icicle scaffolding dried_ghast vault kelp seagrass sea_pickle chalkboard copper_golem_statue`)
	seeThrough = words(`beacon mob_spawner tinted_glass slime honey_block hopper cauldron farmland grass_path end_rod end_portal_frame piston
		sticky_piston ice frosted_ice mangrove_roots glowstone sea_lantern snow_layer composter enchanting_table`)
)

func findTraits(t *Type) traits {
	n := strings.TrimPrefix(t.Name, "minecraft:")
	v := traits{replaceable: replaceables[n], flowable: flowables[n], hollow: hollows[n]}
	st := t.States[0].info().data.States
	has := func(p string) bool { _, ok := st[p]; return ok }
	switch {
	case ends(n, "_stairs"):
		v.kind = stairs
	case ends(n, "_double_slab"), ends(n, "_slab") && strings.Contains(n, "double_"):
		v.kind = doubleSlab
	case ends(n, "_slab"):
		v.kind = slab
	case ends(n, "_fence"):
		v.kind = fence
	case ends(n, "glass_pane", "_bars"):
		v.kind = pane
	case ends(n, "_wall"):
		v.kind = wall
	case ends(n, "fence_gate"):
		v.kind = gate
	case ends(n, "trapdoor"):
		v.kind = trapdoor
	case ends(n, "_door"):
		v.kind = door
	case has("torch_facing_direction"):
		v.kind = torch
	case ends(n, "standing_sign", "standing_banner"):
		v.kind = floorSign
	case ends(n, "wall_sign", "wall_banner"):
		v.kind = wallSign
	case ends(n, "hanging_sign"):
		v.kind = hangingSign
	case ends(n, "_button"):
		v.kind = button
	case ends(n, "pressure_plate"):
		v.kind = plate
	case ends(n, "chest"):
		v.kind = chest
	case ends(n, "leaves", "leaves_flowered"):
		v.kind = leaves
	case ends(n, "_head", "_skull"):
		v.kind = head
	case has("rail_direction"):
		v.kind = rail
	case n == "bed" || n == "straw_bed":
		v.kind = bed
	case ends(n, "candle_cake"):
		v.kind = candleCake
	case ends(n, "candle"):
		v.kind = candle
	case ends(n, "_carpet"):
		v.kind = carpet
	case ends(n, "_coral_wall_fan"):
		v.kind = coralWallFan
	case ends(n, "_coral_fan"):
		v.kind = coralFan
	case ends(n, "_coral"):
		v.kind = coral
	case crops[n]:
		v.kind = crop
	case tallPlants[n]:
		v.kind = doublePlant
	case ends(n, "_sapling") && n != "bamboo_sapling":
		v.kind = sapling
	case flowers[n]:
		v.kind = flower
	case ends(n, "lantern") && has("hanging"):
		v.kind = lantern
	case ends(n, "campfire"):
		v.kind = campfire
	case ends(n, "shulker_box"):
		v.kind = shulker
	case n == "fire", n == "soul_fire":
		v.kind = fire
	case has("minecraft:block_face"):
		v.kind = bud
	case has("pillar_axis"):
		v.kind = pillar
	case ends(n, "anvil"):
		v.kind = anvil
	}
	switch v.kind {
	case torch, button, head, rail, candle, carpet, crop, doublePlant, sapling, flower, fire:
		v.flowable = true
	case door, gate, trapdoor, floorSign, wallSign, hangingSign, chest, lantern, campfire, shulker, bud, coral, coralFan, coralWallFan,
		plate, bed, candleCake, leaves, pane, anvil:
		v.hollow = true
	}
	if n == "azalea" || n == "flowering_azalea" {
		v.flowable = false
	}
	v.hollow = v.hollow || v.flowable || v.replaceable
	v.transparent = v.hollow || v.kind != plain && v.kind != pillar && v.kind != doubleSlab || seeThrough[n] || ends(n, "glass")
	return v
}

// Replaceable tells whether another block can be placed right into this one, as into air, water and tall grass.
func (id ID) Replaceable() bool {
	if id.traits().replaceable {
		return true
	}
	return id.short() == "snow_layer" && id.Int("height") < 7
}

// Transparent tells whether one can see past the block, as with glass, stairs and torches.
func (id ID) Transparent() bool { return id.traits().transparent }

// Solid tells whether players bump into the block.
func (id ID) Solid() bool {
	if c := id.Type().custom; c != nil {
		return !c.WalkThrough
	}
	t := id.traits()
	return !t.flowable && !t.replaceable && t.kind != floorSign && t.kind != wallSign && t.kind != hangingSign && t.kind != coral && t.kind != coralFan && t.kind != coralWallFan
}

func (id ID) isDoor() bool { return id.traits().kind == door }

// Hold is how well one side of a block holds things, such as torches and rails.
type Hold uint8

const (
	HoldsNothing Hold = iota
	HoldsCenter       // only in the middle, such as the top of a fence
	HoldsEdge         // only around, such as the top of a cauldron
	HoldsAll
)

func (h Hold) center() bool { return h == HoldsCenter || h == HoldsAll }
func (h Hold) edge() bool   { return h == HoldsEdge || h == HoldsAll }

// Holds tells how well the side f of the block holds things.
func (id ID) Holds(f Face) Hold {
	t := id.traits()
	n := id.short()
	yes := func(b bool) Hold {
		if b {
			return HoldsAll
		}
		return HoldsNothing
	}
	switch {
	case n == "snow_layer":
		return yes(id.Int("height") >= 7)
	case strings.HasSuffix(n, "_chain"):
		if f.Vertical() && id.Text("pillar_axis") == "y" {
			return HoldsCenter
		}
		return HoldsNothing
	case t.hollow:
		return HoldsNothing
	case t.kind == slab:
		if id.Text("minecraft:vertical_half") == "top" {
			return yes(f == Up)
		}
		return yes(f == Down)
	case t.kind == stairs:
		facing, _ := id.Facing()
		switch corner := id.Text("minecraft:corner"); {
		case f == Up, f == Down:
			return yes((f == Up) == id.Bit("upside_down_bit"))
		case strings.HasPrefix(corner, "outer"):
			return HoldsNothing
		case f == facing:
			return HoldsAll
		case corner == "inner_left":
			return yes(f == facing.Left())
		case corner == "inner_right":
			return yes(f == facing.Right())
		}
		return HoldsNothing
	case t.kind == fence, t.kind == wall:
		if f.Vertical() {
			return HoldsCenter
		}
		return HoldsNothing
	case n == "cauldron", n == "composter":
		if f == Up {
			return HoldsEdge
		}
		return yes(n == "composter")
	case n == "farmland":
		return yes(f == Down)
	case n == "grass_path":
		if f == Up {
			return HoldsEdge
		}
		return yes(f == Down)
	case n == "hopper":
		if f == Up {
			return HoldsAll
		}
		if f == Down && id.Int("facing_direction") == 0 {
			return HoldsCenter
		}
		return HoldsNothing
	}
	return HoldsAll
}

// Missing stands for a block of a chunk that isn't loaded.
const Missing ID = 1<<32 - 1

// Near finds the block at an offset from another one. It gives Missing for blocks that aren't loaded.
type Near func(x, y, z int32) ID

// To is the block on one side.
func (n Near) To(f Face) ID { return n(f.Offset()) }

// From looks from the block on that side.
func (n Near) From(f Face) Near {
	dx, dy, dz := f.Offset()
	return func(x, y, z int32) ID { return n(x+dx, y+dy, z+dz) }
}

func (n Near) holds(f Face) Hold { return n.To(f).Holds(f.Opposite()) }

var (
	earth = words("dirt coarse_dirt grass_block podzol mycelium farmland dirt_with_roots moss_block pale_moss_block")
	muds  = words("mud muddy_mangrove_roots")
	sands = words("sand red_sand suspicious_sand")
)

func growsPlants(id ID) bool { n := id.short(); return earth[n] || muds[n] }

func isAny(id ID, names ...string) bool {
	n := id.short()
	for _, w := range names {
		if n == w {
			return true
		}
	}
	return false
}

// hangsOn is the side a block is fixed to, for blocks on walls, floors and ceilings.
func (id ID) hangsOn() Face {
	switch id.traits().kind {
	case torch, button, wallSign, coralWallFan, bud, head:
		if f, ok := id.Facing(); ok {
			return f.Opposite()
		}
	}
	switch id.short() {
	case "ladder", "frame", "glow_frame", "tripwire_hook":
		if f, ok := id.Facing(); ok {
			return f.Opposite()
		}
	case "cocoa":
		if f, ok := id.Facing(); ok {
			return f.Opposite()
		}
	case "lever":
		switch d := id.Text("lever_direction"); {
		case strings.HasPrefix(d, "up_"):
			return Down
		case strings.HasPrefix(d, "down_"):
			return Up
		default:
			for _, f := range Horizontal {
				if f.String() == d {
					return f.Opposite()
				}
			}
		}
	}
	return Down
}

// Stays tells whether the block can be where it is, or falls off because what held it is gone.
func (id ID) Stays(near Near) bool {
	n, t := id.short(), id.traits()
	at := func(f Face) ID { return near.To(f) }
	on := id.hangsOn()
	if at(on) == Missing || at(Down) == Missing || at(Up) == Missing {
		return true
	}
	below := at(Down)
	switch t.kind {
	case torch:
		if on == Down {
			return near.holds(on).center()
		}
		return near.holds(on) == HoldsAll
	case button, coralWallFan:
		return near.holds(on).center()
	case wallSign:
		return at(on).Solid()
	case floorSign:
		return below.Solid()
	case hangingSign:
		return id.hangingSignStays(near)
	case bud:
		return near.holds(on) == HoldsAll
	case plate:
		return near.holds(Down) != HoldsNothing
	case rail:
		return near.holds(Down).edge()
	case door:
		if id.Bit("upper_block_bit") {
			return below.Type() == id.Type() && !below.Bit("upper_block_bit")
		}
		up := at(Up)
		return near.holds(Down).edge() && up.Type() == id.Type() && up.Bit("upper_block_bit")
	case candle, coral, coralFan:
		return near.holds(Down).center()
	case candleCake, carpet:
		return below != Air()
	case crop:
		if id.Bit("upper_block_bit") {
			return below.Type() == id.Type()
		}
		return below.short() == "farmland"
	case doublePlant:
		if id.Bit("upper_block_bit") {
			return below.Type() == id.Type() && !below.Bit("upper_block_bit")
		}
		up := at(Up)
		return growsPlants(below) && up.Type() == id.Type() && up.Bit("upper_block_bit")
	case sapling:
		return growsPlants(below)
	case flower:
		switch {
		case n == "azalea", n == "flowering_azalea":
			return growsPlants(below) || isAny(below, "clay")
		case n == "leaf_litter":
			return near.holds(Down) == HoldsAll
		case n == "wither_rose":
			return growsPlants(below) || isAny(below, "netherrack", "soul_sand", "soul_soil")
		case strings.HasPrefix(n, "crimson_"), strings.HasPrefix(n, "warped_"), n == "nether_sprouts":
			return growsPlants(below) || isAny(below, "crimson_nylium", "warped_nylium", "soul_soil")
		}
		return growsPlants(below)
	case lantern:
		if id.Bit("hanging") {
			return near.holds(Up).center()
		}
		return near.holds(Down).center()
	case fire:
		if n == "soul_fire" {
			return isAny(below, "soul_sand", "soul_soil")
		}
		if near.holds(Down) == HoldsAll {
			return true
		}
		for _, f := range Horizontal {
			if near.holds(f) == HoldsAll {
				return true
			}
		}
		return near.holds(Up) == HoldsAll
	}
	switch n {
	case "ladder":
		return near.holds(on) == HoldsAll
	case "frame", "glow_frame":
		return near.holds(on) != HoldsNothing
	case "lever":
		return near.holds(on).center()
	case "tripwire_hook":
		return near.holds(on) != HoldsNothing
	case "cocoa":
		return isAny(at(on), "jungle_log", "jungle_wood", "stripped_jungle_log", "stripped_jungle_wood")
	case "cactus":
		if !isAny(below, "cactus") && !sands[below.short()] {
			return false
		}
		for _, f := range Horizontal {
			if s := at(f); s != Missing && (s.Solid() || s.Lava()) {
				return false
			}
		}
		return true
	case "cactus_flower":
		return near.holds(Down).center() || isAny(below, "cactus")
	case "reeds":
		if isAny(below, "reeds") {
			return true
		}
		if !growsPlants(below) && !sands[below.short()] {
			return false
		}
		for _, f := range Horizontal {
			if s := near.From(Down).To(f); s == Missing || s.Water() || isAny(s, "frosted_ice") {
				return true
			}
		}
		return false
	case "bamboo", "bamboo_sapling":
		return isAny(below, "bamboo", "bamboo_sapling", "gravel") || growsPlants(below) || sands[below.short()]
	case "deadbush", "short_dry_grass", "tall_dry_grass":
		return growsPlants(below) || sands[below.short()] || strings.HasSuffix(below.short(), "terracotta") || isAny(below, "hardened_clay")
	case "nether_wart":
		return isAny(below, "soul_sand")
	case "brown_mushroom", "red_mushroom":
		return near.holds(Down) == HoldsAll
	case "waterlily":
		return below.Water() || isAny(below, "ice", "frosted_ice")
	case "cake":
		return below != Air()
	case "redstone_wire":
		return near.holds(Down).edge()
	case "powered_repeater", "unpowered_repeater", "powered_comparator", "unpowered_comparator":
		return near.holds(Down) != HoldsNothing
	case "flower_pot":
		return near.holds(Down).center()
	case "snow_layer":
		return near.holds(Down) == HoldsAll
	case "hanging_roots":
		return near.holds(Up).center()
	case "spore_blossom":
		return near.holds(Up) == HoldsAll
	case "pale_hanging_moss":
		return near.holds(Up) == HoldsAll || isAny(at(Up), n) || at(Up).traits().kind == leaves
	case "cave_vines", "cave_vines_body_with_berries", "cave_vines_head_with_berries":
		return near.holds(Up) == HoldsAll || strings.HasPrefix(at(Up).short(), "cave_vines")
	case "weeping_vines":
		return near.holds(Up).center() || isAny(at(Up), n)
	case "twisting_vines":
		return near.holds(Down).center() || isAny(below, n)
	case "big_dripleaf":
		return isAny(below, "big_dripleaf", "clay") || growsPlants(below)
	case "small_dripleaf_block":
		if id.Bit("upper_block_bit") {
			return isAny(below, n)
		}
		return isAny(below, "clay") || growsPlants(below)
	case "vine":
		return id.vineStays(near)
	case "glow_lichen", "sculk_vein", "resin_clump":
		bits := id.Int("multi_face_direction_bits")
		for f, bit := range faceBits {
			if bits&bit != 0 && (at(Face(f)) == Missing || near.holds(Face(f)) == HoldsAll) {
				return true
			}
		}
		return bits == 0
	case "bell":
		switch id.Text("attachment") {
		case "standing":
			return near.holds(Down) != HoldsNothing
		case "hanging":
			return near.holds(Up) != HoldsNothing
		}
	}
	return true
}

var (
	faceBits = [6]int{Down: 1, Up: 2, South: 4, West: 8, North: 16, East: 32}
	vineBits = [6]int{South: 1, West: 2, North: 4, East: 8}
)

func (id ID) vineStays(near Near) bool {
	bits := id.Int("vine_direction_bits")
	up := near.To(Up)
	if bits == 0 {
		return near.holds(Up) == HoldsAll
	}
	for _, f := range Horizontal {
		if bits&vineBits[f] == 0 {
			continue
		}
		if s := near.To(f); s == Missing || s.Holds(f.Opposite()) == HoldsAll {
			return true
		}
		if up.short() == "vine" && up.Int("vine_direction_bits")&vineBits[f] != 0 {
			return true
		}
	}
	return false
}

func (id ID) hangingSignStays(near Near) bool {
	up := near.To(Up)
	if id.Bit("hanging") {
		if id.Bit("attached_bit") {
			return near.holds(Up).center() || up.traits().kind == hangingSign
		}
		return near.holds(Up) == HoldsAll || up.traits().kind == hangingSign
	}
	f, _ := id.Facing()
	for _, side := range [2]Face{f.Left(), f.Right()} {
		if near.To(side) == Missing || wallHolds(near, side) {
			return true
		}
	}
	return false
}

// wallHolds tells whether a sign can hang on the block on that side.
func wallHolds(near Near, side Face) bool {
	s := near.To(side)
	if s.traits().kind == hangingSign && !s.Bit("hanging") {
		f, _ := s.Facing()
		return f.Right().Axis() == side.Axis()
	}
	return s.Holds(side.Opposite()) == HoldsAll
}
