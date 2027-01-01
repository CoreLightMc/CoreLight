package item

import (
	"math/rand/v2"
	"strings"

	"corelight/block"
)

// pickedAs names the items of blocks that aren't called the same.
var pickedAs = map[string]string{
	"wheat": "wheat_seeds", "beetroot": "beetroot_seeds", "carrots": "carrot", "potatoes": "potato", "melon_stem": "melon_seeds",
	"pumpkin_stem": "pumpkin_seeds", "torchflower_crop": "torchflower_seeds", "pitcher_crop": "pitcher_pod", "cocoa": "cocoa_beans",
	"sweet_berry_bush": "sweet_berries", "cave_vines": "glow_berries", "cave_vines_body_with_berries": "glow_berries",
	"cave_vines_head_with_berries": "glow_berries", "reeds": "sugar_cane", "redstone_wire": "redstone", "trip_wire": "string",
	"powered_repeater": "repeater", "unpowered_repeater": "repeater", "powered_comparator": "comparator", "unpowered_comparator": "comparator",
	"standing_sign": "oak_sign", "wall_sign": "oak_sign", "darkoak_standing_sign": "dark_oak_sign", "darkoak_wall_sign": "dark_oak_sign",
	"standing_banner": "banner", "wall_banner": "banner", "unlit_redstone_torch": "redstone_torch", "lit_furnace": "furnace",
	"lit_blast_furnace": "blast_furnace", "lit_smoker": "smoker", "lit_redstone_lamp": "redstone_lamp", "lit_redstone_ore": "redstone_ore",
	"lit_deepslate_redstone_ore": "deepslate_redstone_ore", "daylight_detector_inverted": "daylight_detector", "bamboo_sapling": "bamboo",
	"flowing_water": "water_bucket", "water": "water_bucket", "flowing_lava": "lava_bucket", "lava": "lava_bucket",
	"redstone_torch": "redstone_torch", "powder_snow": "powder_snow_bucket",
}

// placedAs names the blocks that items put down, for items that aren't named after their block.
var placedAs = map[string]string{
	"wheat_seeds": "wheat", "beetroot_seeds": "beetroot", "carrot": "carrots", "potato": "potatoes", "melon_seeds": "melon_stem",
	"pumpkin_seeds": "pumpkin_stem", "torchflower_seeds": "torchflower_crop", "pitcher_pod": "pitcher_crop", "cocoa_beans": "cocoa",
	"sweet_berries": "sweet_berry_bush", "glow_berries": "cave_vines", "sugar_cane": "reeds", "redstone": "redstone_wire", "string": "trip_wire",
	"repeater": "unpowered_repeater", "comparator": "unpowered_comparator", "oak_sign": "standing_sign", "dark_oak_sign": "darkoak_standing_sign",
	"banner": "standing_banner", "kelp": "kelp", "nether_sprouts": "nether_sprouts", "nether_wart": "nether_wart", "bed": "bed", "straw_bed": "straw_bed",
	"cake": "cake", "cauldron": "cauldron", "brewing_stand": "brewing_stand", "flower_pot": "flower_pot", "frame": "frame", "glow_frame": "glow_frame",
	"hopper": "hopper", "campfire": "campfire", "soul_campfire": "soul_campfire",
}

// Places is the block that the item puts down, in its usual state. ok is false for items that aren't placed.
func (s Stack) Places() (id block.ID, ok bool) {
	if s.Empty() {
		return 0, false
	}
	n := s.Vanilla()
	if b, ok := placedAs[n]; ok {
		if t, ok := block.Lookup(b); ok {
			return t.States[0], true
		}
		return 0, false
	}
	if s.IsBlock {
		return s.Block, s.Block != block.Air() && !s.Block.Liquid()
	}
	if strings.HasSuffix(n, "_sign") && !strings.HasSuffix(n, "_hanging_sign") {
		n = strings.TrimSuffix(n, "_sign") + "_standing_sign"
	} else if !strings.HasSuffix(n, "_hanging_sign") && !strings.HasSuffix(n, "_door") {
		return 0, false
	}
	if t, ok := block.Lookup(n); ok {
		return t.States[0], true
	}
	return 0, false
}

// PickBlock is the item that players hold to place the block. It's empty if there is none.
func PickBlock(b block.ID, count int) Stack {
	if b.Type().Custom() != nil {
		return OfBlock(b, count)
	}
	n := b.Vanilla()
	if n == "air" {
		return Stack{}
	}
	if i, ok := pickedAs[n]; ok {
		n = i
	} else {
		n = strings.Replace(n, "double_cut_copper_slab", "cut_copper_slab", 1)
		n = strings.Replace(n, "_double_slab", "_slab", 1)
		n = strings.Replace(strings.Replace(n, "_standing_sign", "_sign", 1), "_wall_sign", "_sign", 1)
		n = strings.Replace(n, "_coral_wall_fan", "_coral_fan", 1)
		if c, ok := strings.CutSuffix(n, "candle_cake"); ok {
			n = c + "candle"
		}
	}
	s, ok := New(n, count)
	if !ok {
		return Stack{}
	}
	return s
}

func between(low, high int) int { return low + rand.IntN(high-low+1) }

func weighted(fortune, low, high int) int {
	if fortune > 0 && rand.Float64() > 2/float64(fortune+2) {
		high *= fortune + 1
	}
	return between(low, high)
}

func binomial(low, rolls int, chance float64) int {
	for range rolls {
		if rand.Float64() < chance {
			low++
		}
	}
	return low
}

func oneIn(fortune, divisor, less int) bool { return rand.IntN(max(1, divisor-fortune*less)) == 0 }

type ore struct {
	item      string
	low, high int
}

var ores = map[string]ore{
	"coal_ore": {"coal", 1, 1}, "diamond_ore": {"diamond", 1, 1}, "emerald_ore": {"emerald", 1, 1}, "iron_ore": {"raw_iron", 1, 1},
	"gold_ore": {"raw_gold", 1, 1}, "copper_ore": {"raw_copper", 2, 5}, "lapis_ore": {"lapis_lazuli", 4, 9}, "quartz_ore": {"quartz", 1, 1},
	"nether_gold_ore": {"gold_nugget", 2, 6},
}

// becomes lists blocks that drop another block unless silk touch is used, and noSilk those where it doesn't help.
var (
	becomes = map[string]string{"stone": "cobblestone", "deepslate": "cobbled_deepslate", "grass_block": "dirt", "farmland": "dirt",
		"grass_path": "dirt", "podzol": "dirt", "mycelium": "dirt", "crimson_nylium": "netherrack", "warped_nylium": "netherrack",
		"soul_campfire": "soul_soil"}
	noSilk = map[string]bool{"farmland": true}
	// nothing lists blocks that only silk touch gets. gone lists those that nobody gets.
	nothing = set(`blue_ice ice packed_ice brown_mushroom_block_stem mushroom_stem sculk sculk_vein sculk_catalyst sculk_sensor sculk_shrieker
		calibrated_sculk_sensor chiseled_bookshelf turtle_egg bee_nest`)
	gone = set(`air budding_amethyst cake frosted_ice mob_spawner trial_spawner vault fire soul_fire portal end_portal end_gateway bedrock
		piston_arm_collision sticky_piston_arm_collision moving_block invisible_bedrock reinforced_deepslate suspicious_sand suspicious_gravel
		info_update info_update2 light_block barrier command_block chain_command_block repeating_command_block structure_block structure_void jigsaw
		allow deny border_block bubble_column powder_snow`)
	saplings = map[string]string{"azalea_leaves": "azalea", "azalea_leaves_flowered": "flowering_azalea", "mangrove_leaves": ""}
)

func set(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

// Drops rolls what a block leaves when it's broken with a tool. What's inside of it isn't included.
func Drops(b block.ID, tool Stack) []Stack {
	n := b.Vanilla()
	if c := b.Type().Custom(); c != nil {
		return customDrops(b, c, tool)
	}
	if n == "" || gone[n] || b.Liquid() {
		return nil
	}
	fortune := tool.Enchantment(Fortune)
	silk := tool.Enchantment(SilkTouch) > 0
	kind, _ := tool.Tool()
	var out []Stack
	add := func(name string, count int) {
		if s, ok := New(name, count); ok && count > 0 {
			out = append(out, s)
		}
	}
	self := func(count int) []Stack {
		if s := PickBlock(b, count); !s.Empty() {
			out = append(out, s)
		}
		return out
	}
	age := b.Int("growth")
	name := strings.TrimPrefix(strings.TrimPrefix(n, "lit_"), "deepslate_")

	// Plants that shears cut.
	switch n {
	case "short_grass", "tall_grass", "fern", "large_fern", "bush", "short_dry_grass", "tall_dry_grass", "deadbush", "nether_sprouts",
		"hanging_roots", "small_dripleaf_block", "seagrass", "pale_hanging_moss", "vine", "glow_lichen", "leaf_litter":
		if b.Bit("upper_block_bit") {
			return nil
		}
		switch {
		case kind == block.Shears || silk && (n == "hanging_roots" || n == "deadbush"):
			count := 1
			if n == "tall_grass" || n == "large_fern" {
				count = 2
				if n == "tall_grass" {
					add("short_grass", count)
				} else {
					add("fern", count)
				}
				return out
			}
			return self(count)
		case n == "deadbush":
			add("stick", between(0, 2))
		case strings.HasSuffix(n, "grass") && n != "seagrass" && !strings.Contains(n, "dry"), strings.HasSuffix(n, "fern"):
			if oneIn(0, 8, 0) {
				add("wheat_seeds", weighted(fortune, 1, 1))
			}
		}
		return out
	}
	if strings.HasSuffix(n, "leaves") || strings.HasSuffix(n, "leaves_flowered") {
		if kind == block.Shears || silk {
			return self(1)
		}
		sapling, special := saplings[n]
		if !special {
			sapling = strings.TrimSuffix(n, "leaves") + "sapling"
		}
		divisor := 20
		if n == "jungle_leaves" {
			divisor = 40
		}
		if sapling != "" && oneIn(fortune, divisor, divisor/5) {
			add(sapling, 1)
		}
		if (n == "oak_leaves" || n == "dark_oak_leaves") && oneIn(fortune, 200, 20) {
			add("apple", 1)
		}
		if oneIn(fortune, 50, 5) {
			add("stick", between(1, 2))
		}
		return out
	}
	if n == "amethyst_cluster" {
		if p, _ := tool.Tool(); silk {
			return self(1)
		} else if p == block.Pickaxe {
			add("amethyst_shard", weighted(fortune, 4, 4))
		} else {
			add("amethyst_shard", 2)
		}
		return out
	}

	if !tool.CanHarvest(b) {
		return nil
	}
	if silk && !noSilk[n] && !strings.Contains(n, "infested_") {
		switch {
		case strings.HasSuffix(n, "_double_slab"), n == "bed", n == "straw_bed", strings.HasSuffix(n, "_door"), n == "snow_layer", strings.HasSuffix(n, "candle_cake"):
		case b.Property("growth") != nil, b.Property("age") != nil && n != "chorus_flower", b.Property("upper_block_bit") != nil:
		case strings.HasSuffix(n, "candle"), n == "sea_pickle":
		default:
			return self(1)
		}
	}
	if o, ok := ores[name]; ok {
		add(o.item, weighted(fortune, o.low, o.high))
		return out
	}
	if to, ok := becomes[n]; ok {
		add(to, 1)
		return out
	}
	switch name {
	case "redstone_ore":
		add("redstone", between(4, 5+fortune))
		return out
	case "small_amethyst_bud", "medium_amethyst_bud", "large_amethyst_bud":
		return nil
	}
	if coral := strings.HasSuffix(n, "_coral_block"); coral || strings.HasSuffix(n, "_coral") || strings.Contains(n, "_coral_fan") || strings.Contains(n, "_coral_wall_fan") {
		if coral {
			add("dead_"+strings.TrimPrefix(n, "dead_"), 1)
		}
		return out
	}
	if nothing[n] || strings.HasPrefix(n, "infested_") {
		if silk && strings.HasPrefix(n, "infested_") {
			add(strings.TrimPrefix(n, "infested_"), 1)
		}
		return out
	}
	if strings.HasSuffix(n, "glass") && n != "tinted_glass" || strings.HasSuffix(n, "glass_pane") {
		return nil
	}

	switch n {
	case "wheat":
		if age < 7 {
			return self(1)
		}
		add("wheat", 1)
		add("wheat_seeds", binomial(0, 3+fortune, 4.0/7))
	case "beetroot":
		if age < 7 {
			return self(1)
		}
		add("beetroot", 1)
		add("beetroot_seeds", binomial(0, 3+fortune, 4.0/7))
	case "carrots", "potatoes":
		if age < 7 {
			return self(1)
		}
		self(binomial(1, 3+fortune, 4.0/7))
		if n == "potatoes" && rand.IntN(50) == 0 {
			add("poisonous_potato", 1)
		}
	case "melon_stem", "pumpkin_stem":
		if c := binomial(0, 3, float64(age+1)/15); c > 0 {
			return self(c)
		}
	case "nether_wart":
		if b.Int("age") < 3 {
			return self(1)
		}
		return self(between(2, 4+fortune))
	case "cocoa":
		if b.Int("age") < 2 {
			return self(1)
		}
		return self(between(2, 3))
	case "sweet_berry_bush":
		switch {
		case age >= 3:
			return self(between(2, 3+fortune))
		case age == 2:
			return self(between(1, 2+fortune))
		}
	case "torchflower_crop":
		return self(1)
	case "cave_vines":
	case "cave_vines_body_with_berries", "cave_vines_head_with_berries":
		return self(1)
	case "twisting_vines", "weeping_vines":
		if kind == block.Shears || rand.Float64() < min(1, 1.0/3+2.0/9*float64(fortune)) {
			return self(1)
		}
	case "chorus_plant":
		add("chorus_fruit", between(0, 1))
	case "bookshelf":
		add("book", 3)
	case "brown_mushroom_block", "red_mushroom_block":
		add(strings.TrimSuffix(n, "_block"), between(0, 2))
	case "campfire":
		add("charcoal", 2)
	case "clay":
		add("clay_ball", 4)
	case "ender_chest":
		add("obsidian", 8)
	case "glowstone":
		add("glowstone_dust", min(4, between(2, 4+fortune)))
	case "sea_lantern":
		add("prismarine_crystals", min(5, between(2, 3+fortune)))
	case "melon_block":
		add("melon_slice", min(9, between(3, 7+fortune)))
	case "gilded_blackstone":
		if !oneIn(fortune, 10, 3) {
			return self(1)
		}
		add("gold_nugget", between(2, 5))
	case "gravel":
		if !oneIn(fortune, 10, 3) {
			return self(1)
		}
		add("flint", 1)
	case "netherreactor":
		add("iron_ingot", 6)
		add("diamond", 3)
	case "snow":
		add("snowball", 4)
	case "snow_layer":
		add("snowball", max(1, (b.Int("height")+1)/2))
	case "web":
		if kind == block.Shears || silk {
			return self(1)
		}
		add("string", 1)
	case "bed", "straw_bed":
		if b.Bit("head_piece_bit") {
			return self(1)
		}
	case "sea_pickle":
		return self(b.Int("cluster_count") + 1)
	case "pink_petals", "wildflowers":
		return self(min(4, age+1))
	default:
		switch {
		case b.Property("upper_block_bit") != nil && b.Bit("upper_block_bit"): // doors and tall flowers drop once
			return nil
		case strings.HasSuffix(n, "_double_slab"), strings.Contains(n, "double_cut_copper_slab"):
			return self(2)
		case strings.HasSuffix(n, "candle"):
			return self(b.Int("candles") + 1)
		}
		return self(1)
	}
	return out
}
