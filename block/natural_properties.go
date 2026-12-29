package block

import (
	"strings"
	"sync"
)

// nature is what a state does by itself in a world.
type nature struct {
	light, filter uint8
	flags         uint8
}

const (
	isWater uint8 = 1 << iota
	isLava
	washes      // liquids flow into it
	ticks       // something may happen to it at random moments
	shades      // stops sunlight without making it dark, as leaves do
	burnsOn     // fire on it doesn't go out
	surfaceFire // fire
)

var ticking = words(`grass_block mycelium crimson_nylium warped_nylium farmland reeds cactus bamboo bamboo_sapling nether_wart sweet_berry_bush cocoa
	cave_vines cave_vines_body_with_berries cave_vines_head_with_berries twisting_vines weeping_vines ice frosted_ice snow_layer budding_amethyst fire
	lit_redstone_ore lit_deepslate_redstone_ore chorus_flower`)

var natures = sync.OnceValue(func() []nature {
	out := make([]nature, blocks().own)
	for _, t := range blocks().types {
		if t.custom != nil {
			continue
		}
		for _, id := range t.States {
			out[id] = findNature(id)
		}
	}
	return out
})

func findNature(id ID) (v nature) {
	n, t := id.short(), id.traits()
	v.light = uint8(max(0, min(15, id.Type().Brightness)))
	switch {
	case t.kind == campfire && id.Bit("extinguished"), (t.kind == candle || t.kind == candleCake) && !id.Bit("lit"):
		v.light = 0
	case t.kind == candle:
		v.light = uint8(3 * (id.Int("candles") + 1))
	case t.kind == candleCake:
		v.light = 3
	case n == "sea_pickle" && id.Bit("dead_bit"):
		v.light = 0
	case n == "sea_pickle":
		v.light = uint8(3 * (id.Int("cluster_count") + 2))
	case n == "respawn_anchor":
		v.light = uint8(max(0, id.Int("respawn_anchor_charge")*4-1))
	case n == "cauldron" && id.Int("fill_level") > 0 && id.Text("cauldron_liquid") == "lava":
		v.light = 15
	}
	switch {
	case n == "water", n == "flowing_water":
		v.flags |= isWater
		v.filter = 2
	case n == "ice", n == "frosted_ice":
		v.filter = 2
	case n == "tinted_glass", !t.transparent && !t.replaceable:
		v.filter = 15
	}
	set := func(flag uint8, on bool) {
		if on {
			v.flags |= flag
		}
	}
	set(isLava, n == "lava" || n == "flowing_lava")
	set(washes, id == Air() || t.flowable || v.flags&(isWater|isLava) != 0)
	set(shades, t.kind == leaves || n == "web")
	set(burnsOn, n == "netherrack" || n == "magma" || n == "soul_sand" || n == "soul_soil")
	set(surfaceFire, t.kind == fire)
	set(ticks, ticking[n] || t.kind == sapling || t.kind == crop || t.kind == leaves && id.Bit("update_bit") && !id.Bit("persistent_bit"))
	if n == "snow_layer" && t.replaceable { // so that the table stays the only place that knows it
		set(washes, true)
	}
	return v
}

func (id ID) nature() nature {
	if t := natures(); int(id) < len(t) {
		return t[id]
	}
	if id == Missing {
		return nature{}
	}
	return id.customNature()
}

// Light is the light that the block gives, from 0 to 15.
func (id ID) Light() int { return int(id.nature().light) }

// LightFilter is how much light gets lost in the block: 0 for air and glass, 15 for stone.
func (id ID) LightFilter() int { return int(id.nature().filter) }

// Shades tells whether the sun doesn't shine straight through the block.
func (id ID) Shades() bool { v := id.nature(); return v.filter > 0 || v.flags&shades != 0 }

// Water tells whether it's water.
func (id ID) Water() bool { return id.nature().flags&isWater != 0 }

// Lava tells whether it's lava.
func (id ID) Lava() bool { return id.nature().flags&isLava != 0 }

// Liquid tells whether it's water or lava.
func (id ID) Liquid() bool { return id.nature().flags&(isWater|isLava) != 0 }

// Washes tells whether water and lava flow into the block: air, small plants, torches and the like.
func (id ID) Washes() bool { return id.nature().flags&washes != 0 }

// Fire tells whether it's fire.
func (id ID) Fire() bool { return id.nature().flags&surfaceFire != 0 }

// BurnsOn tells whether fire on the block never goes out, as on netherrack.
func (id ID) BurnsOn() bool { return id.nature().flags&burnsOn != 0 }

// Burns tells whether fire can destroy the block.
func (id ID) Burns() bool { return id.Type().Flammability > 0 }

// Ticks tells whether something may happen to the block by itself: it grows, melts, spreads or decays.
func (id ID) Ticks() bool { return id.nature().flags&ticks != 0 }

// Falls tells whether the block falls when nothing is below it.
func (id ID) Falls() bool {
	n := id.short()
	return n == "sand" || n == "red_sand" || n == "gravel" || n == "suspicious_sand" || n == "suspicious_gravel" || n == "dragon_egg" ||
		strings.HasSuffix(n, "anvil") || strings.HasSuffix(n, "concrete_powder")
}

// ---- liquids

// Depth is how far the liquid is from its source, from 0 to 7. Falling is a liquid that comes from above.
func (id ID) Depth() (depth int, falling bool) {
	d := id.Int("liquid_depth")
	return d & 7, d&8 != 0
}

// Source tells whether the liquid is a source, which can be taken with a bucket and doesn't dry up.
func (id ID) Source() bool { return id.Liquid() && id.Int("liquid_depth") == 0 }

// Flowing returns the liquid with another depth.
func (id ID) Flowing(depth int, falling bool) ID {
	if falling {
		depth |= 8
	}
	return id.WithInt("liquid_depth", depth)
}

// SameLiquid tells whether both are water or both are lava.
func (id ID) SameLiquid(o ID) bool { return id.nature().flags&o.nature().flags&(isWater|isLava) != 0 }

// Grown is a plant with another age.
func (id ID) Grown(age int) ID { return id.WithInt(id.ageName(), age) }

// Age is how far a plant has grown.
func (id ID) Age() int { return id.Int(id.ageName()) }

func (id ID) ageName() string {
	for _, p := range [...]string{"growth", "age", "growing_plant_age", "twisting_vines_age", "weeping_vines_age"} {
		if id.Property(p) != nil {
			return p
		}
	}
	return "age"
}

// Leaves tells whether it's leaves.
func (id ID) Leaves() bool { return id.traits().kind == leaves }

// Log tells whether it's the wood of a tree, with or without bark, that keeps leaves alive.
func (id ID) Log() bool {
	n := id.short()
	return id.traits().kind == pillar && (strings.HasSuffix(n, "_log") || strings.HasSuffix(n, "_wood") || strings.HasSuffix(n, "_hyphae") || strings.HasSuffix(n, "_stem"))
}

// Sapling tells whether a tree grows out of it.
func (id ID) Sapling() bool { return id.traits().kind == sapling }

// Plate tells whether it's a pressure plate.
func (id ID) Plate() bool { return id.traits().kind == plate }

// Coral tells whether it's a coral, a fan of coral or a block of it.
func (id ID) Coral() bool {
	k := id.traits().kind
	return k == coral || k == coralFan || k == coralWallFan || strings.HasSuffix(id.short(), "_coral_block")
}

// Earth tells whether plants grow on the block: dirt, grass and the like, and mud.
func (id ID) Earth() bool { return growsPlants(id) }
