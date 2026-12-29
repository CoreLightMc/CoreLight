package block

import (
	"strings"
	"sync"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// How high things lie on each block. It's rough: what is missing at the sides (stairs, fences, ...) isn't known.
var heights = sync.OnceValue(func() []float32 {
	r := blocks()
	out := make([]float32, r.own)
	for i := range out {
		out[i] = float32(height(ID(i)))
	}
	return out
})

// Height is how much of the block things can lie on, from its bottom: 1 for a full block, 0.5 for a lower slab, 0 for
// blocks that one falls or walks through.
func (id ID) Height() float64 {
	h := heights()
	if int(id) >= len(h) {
		if _, high, ok := id.customBox(); ok {
			return high[1]
		}
		return 0
	}
	return float64(h[id])
}

var fixedHeights = map[string]float64{
	"slime": 1, "honey_block": 0.9375, "azalea": 1, "flowering_azalea": 1, "tnt": 1, "underwater_tnt": 1, "decorated_pot": 1, "dried_ghast": 0.625,
	"reserved6": 1, "resin_block": 1, "unknown": 1, "camera": 1, "scaffolding": 1, "flower_pot": 0.375, "powered_repeater": 0.125,
	"unpowered_repeater": 0.125, "powered_comparator": 0.125, "unpowered_comparator": 0.125, "waterlily": 0.0938, "sea_pickle": 0.375,

	"air": 0, "water": 0, "flowing_water": 0, "lava": 0, "flowing_lava": 0, "vine": 0, "glow_lichen": 0, "sculk_vein": 0, "lever": 0, "portal": 0,
	"end_portal": 0, "end_gateway": 0, "web": 0, "bamboo_sapling": 0, "frame": 0, "glow_frame": 0, "ladder": 0, "cocoa": 0, "powder_snow": 0, "rail": 0,

	"farmland": 0.9375, "grass_path": 0.9375, "soul_sand": 0.875, "bed": 0.5625, "cake": 0.5, "enchanting_table": 0.75, "end_portal_frame": 0.8125,
	"daylight_detector": 0.375, "daylight_detector_inverted": 0.375, "stonecutter_block": 0.5625, "brewing_stand": 0.125, "campfire": 0.4375,
	"soul_campfire": 0.4375, "sculk_sensor": 0.5, "calibrated_sculk_sensor": 0.5, "sculk_shrieker": 0.5, "big_dripleaf": 0.9375, "conduit": 0.6875,
	"candle": 0.375, "ender_chest": 0.875, "chest": 0.875, "trapped_chest": 0.875,
}

func height(id ID) float64 {
	t := id.Type()
	n := strings.TrimPrefix(t.Name, "minecraft:")
	if h, ok := fixedHeights[n]; ok {
		return h
	}
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(n, p) {
				return true
			}
		}
		return false
	}
	number := func(name string) int64 { v, _ := nbt.Number(id.Property(name)); return v }
	switch {
	case has("element_"):
		return 1
	case t.Hardness == 0, has("_sign", "_banner", "pressure_plate", "_button", "_rail", "light_block"):
		return 0
	case has("trapdoor"):
		if number("open_bit") != 0 {
			return 0
		} else if number("upside_down_bit") != 0 {
			return 1
		}
		return 0.1875
	case has("fence_gate"):
		return float64(1 - number("open_bit"))
	case has("_door"):
		return 0
	case has("_slab"):
		if half, ok := id.Property("minecraft:vertical_half").(nbt.String); ok && half == "bottom" && !has("double") {
			return 0.5
		}
	case has("carpet"):
		return 0.0625
	case n == "snow_layer":
		return float64(number("height")+1) / 8
	case has("_candle_cake"):
		return 0.5
	case has("_candle"):
		return 0.375
	case has("_head", "_skull"):
		return 0.5
	case has("copper_chest"):
		return 0.875
	}
	return 1
}
