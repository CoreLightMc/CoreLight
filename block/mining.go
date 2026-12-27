package block

import (
	"slices"
	"strings"
	"sync"
)

// Tool is a set of kinds of tools.
type Tool uint8

const (
	Sword Tool = 1 << iota
	Shovel
	Pickaxe
	Axe
	Shears
	Hoe

	Hand Tool = 0
)

// The levels of tools, and of the blocks that need them.
const (
	AnyLevel = iota
	WoodLevel
	GoldLevel
	StoneLevel
	IronLevel
	DiamondLevel
	NetheriteLevel
)

type mining struct {
	tool  Tool
	level uint8
}

var minings = sync.OnceValue(func() map[*Type]mining {
	out := map[*Type]mining{}
	for _, t := range blocks().types {
		out[t] = findMining(strings.TrimPrefix(t.Name, "minecraft:"), t.Hardness)
	}
	return out
})

// Mining tells which tools are made for the block, and the level they need for it to drop something.
// With AnyLevel it drops whatever is used.
func (id ID) Mining() (tool Tool, level int) {
	m := minings()[id.Type()]
	return m.tool, int(m.level)
}

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

var woods = []string{"oak_", "spruce_", "birch_", "jungle_", "acacia_", "dark_oak_", "darkoak_", "mangrove_", "cherry_", "pale_oak_", "poplar_",
	"crimson_", "warped_", "bamboo_", "stripped_"}

var woodenParts = []string{"_log", "_wood", "_stem", "_hyphae", "_planks", "_stairs", "_slab", "_fence", "_fence_gate", "_door", "_trapdoor", "_button",
	"_pressure_plate", "_sign", "_shelf", "bamboo_block", "bamboo_mosaic"}

func ends(n string, with ...string) bool {
	return slices.ContainsFunc(with, func(s string) bool { return strings.HasSuffix(n, s) })
}

func wooden(n string) bool {
	return slices.ContainsFunc(woods, func(w string) bool { return strings.HasPrefix(n, w) }) && ends(n, woodenParts...)
}

var (
	byAxe = words(`fence_gate trapdoor wooden_door wooden_button wooden_pressure_plate standing_sign wall_sign standing_banner wall_banner chest trapped_chest
		barrel crafting_table cartography_table fletching_table smithing_table loom lectern bookshelf chiseled_bookshelf campfire soul_campfire jukebox
		noteblock ladder cocoa daylight_detector daylight_detector_inverted glow_lichen vine sculk_vein melon_block pumpkin carved_pumpkin lit_pumpkin
		brown_mushroom_block red_mushroom_block mushroom_stem chorus_plant chorus_flower mangrove_roots bamboo composter beehive bee_nest creaking_heart
		petrified_oak_slab petrified_oak_double_slab`)
	byShovel = words(`dirt coarse_dirt dirt_with_roots grass_block farmland grass_path podzol mycelium gravel sand red_sand clay soul_sand soul_soil mud
		muddy_mangrove_roots suspicious_sand suspicious_gravel`)
	byHoe = words(`nether_wart_block warped_wart_block shroomlight sponge wet_sponge sculk sculk_catalyst sculk_sensor calibrated_sculk_sensor
		sculk_shrieker moss_block pale_moss_block target`)
	byHand = words(`rail golden_rail detector_rail activator_rail bamboo_sapling beacon bed straw_bed cactus cake dried_kelp_block hay_block info_update
		info_update2 frame glow_frame lever redstone_lamp lit_redstone_lamp sea_lantern ochre_froglight verdant_froglight pearlescent_froglight
		reinforced_deepslate honeycomb_block tinted_glass big_dripleaf powder_snow sniffer_egg turtle_egg conduit allow deny border_block chalkboard
		moss_carpet pale_moss_carpet scaffolding`)
	// The pickaxe is only faster for these: they drop with any tool.
	pickaxeOnlyHelps = words(`bell blue_ice brewing_stand ender_chest frosted_ice brittle_ice ice packed_ice glowstone heavy_core iron_door
		infested_stone infested_cobblestone infested_stone_bricks infested_mossy_stone_bricks infested_cracked_stone_bricks infested_chiseled_stone_bricks
		infested_deepslate packed_mud piston sticky_piston stonecutter_block stone_button polished_blackstone_button stone_pressure_plate polished_blackstone_pressure_plate
		light_weighted_pressure_plate heavy_weighted_pressure_plate`)
	byIron = words(`diamond_block emerald_block gold_block raw_gold_block diamond_ore deepslate_diamond_ore emerald_ore deepslate_emerald_ore gold_ore
		deepslate_gold_ore redstone_ore lit_redstone_ore deepslate_redstone_ore lit_deepslate_redstone_ore`)
	byStone = words(`iron_block lapis_block raw_copper_block raw_iron_block copper_ore deepslate_copper_ore iron_ore deepslate_iron_ore lapis_ore
		deepslate_lapis_ore`)
	byDiamond  = words("obsidian crying_obsidian glowingobsidian ancient_debris netherite_block respawn_anchor")
	withShears = words(`deadbush tall_grass short_grass fern large_fern nether_sprouts hanging_roots small_dripleaf_block bush short_dry_grass tall_dry_grass
		seagrass pale_hanging_moss leaf_litter`)
)

func findMining(n string, hardness float64) mining {
	switch {
	case hardness < 0, n == "water", n == "flowing_water", n == "lava", n == "flowing_lava":
		return mining{}
	case n == "web":
		return mining{Sword | Shears, WoodLevel}
	case withShears[n]:
		return mining{Shears, WoodLevel}
	case hardness == 0:
		return mining{}
	case byHand[n], ends(n, "glass", "glass_pane", "_carpet", "candle", "candle_cake", "_head", "_skull"):
		return mining{}
	case byAxe[n], wooden(n):
		return mining{Axe, AnyLevel}
	case byShovel[n], ends(n, "concrete_powder"):
		return mining{Shovel, AnyLevel}
	case n == "snow", n == "snow_layer":
		return mining{Shovel, WoodLevel}
	case byHoe[n], ends(n, "leaves", "leaves_flowered"):
		return mining{Hoe, AnyLevel}
	case ends(n, "_wool", "_wool_slab", "_wool_double_slab", "_wool_stairs"):
		return mining{Shears, AnyLevel}
	case pickaxeOnlyHelps[n], ends(n, "lantern", "shulker_box", "copper_door"):
		return mining{Pickaxe, AnyLevel}
	case byDiamond[n]:
		return mining{Pickaxe, DiamondLevel}
	case byIron[n]:
		return mining{Pickaxe, IronLevel}
	case byStone[n], strings.Contains(n, "copper") && !ends(n, "_bars", "_chain", "_chest"), ends(n, "lightning_rod"):
		return mining{Pickaxe, StoneLevel}
	}
	return mining{Pickaxe, WoodLevel} // nearly all others are some kind of stone or metal
}

// Breakable tells whether players can break the block in survival.
func (id ID) Breakable() bool { return id.Type().Hardness >= 0 && !id.Liquid() && id != Air() }

// Liquid tells whether it's water or lava.
func (id ID) Liquid() bool { return id.Water() || id.Lava() }

// Water tells whether it's water.
func (id ID) Water() bool { n := id.short(); return n == "water" || n == "flowing_water" }

// Lava tells whether it's lava.
func (id ID) Lava() bool { n := id.short(); return n == "lava" || n == "flowing_lava" }
