package item

import (
	"testing"

	"corelight/block"
)

func TestBreakTime(t *testing.T) {
	near := func(a, b float64) bool { return a-b < 0.001 && b-a < 0.001 }
	for _, c := range []struct {
		block, tool string
		time        float64
		drops       bool
	}{
		{"stone", "", 7.5, false}, {"stone", "wooden_pickaxe", 1.125, true}, {"stone", "diamond_pickaxe", 0.28125, true},
		{"dirt", "", 0.75, true}, {"dirt", "iron_shovel", 0.125, true}, {"obsidian", "iron_pickaxe", 175.0 / 6, false},
		{"obsidian", "diamond_pickaxe", 52.5 / 8, true}, {"oak_log", "", 3, true}, {"oak_log", "stone_axe", 0.75, true},
		{"diamond_ore", "stone_pickaxe", 3.75, false}, {"iron_ore", "stone_pickaxe", 1.125, true}, {"oak_leaves", "shears", 0, true},
		{"web", "iron_sword", 0.4, true}, {"web", "", 20, false}, {"torch", "", 0, true},
	} {
		var tool Stack
		if c.tool != "" {
			tool = Must(c.tool, 1)
		}
		b := block.Of(c.block)
		if got := tool.BreakTime(b); !near(got, c.time) {
			t.Errorf("%s with %q takes %v, not %v", c.block, c.tool, got, c.time)
		}
		if tool.CanHarvest(b) != c.drops {
			t.Errorf("%s with %q: drops should be %v", c.block, c.tool, c.drops)
		}
	}
	quick := Must("diamond_pickaxe", 1).WithEnchantment(Efficiency, 5)
	if got := quick.BreakTime(block.Of("stone")); !near(got, 2.25/34) {
		t.Error("efficiency:", got)
	}
}

func TestDrops(t *testing.T) {
	pick, silk := Must("iron_pickaxe", 1), Must("iron_pickaxe", 1).WithEnchantment(SilkTouch, 1)
	one := func(b block.ID, tool Stack) string {
		d := Drops(b, tool)
		if len(d) == 0 {
			return ""
		}
		if len(d) > 1 {
			t.Errorf("%s drops %v", b, d)
		}
		return d[0].String()
	}
	for _, c := range []struct {
		b    block.ID
		tool Stack
		want string
	}{
		{block.Of("stone"), pick, "1 x minecraft:cobblestone:0"}, {block.Of("stone"), silk, "1 x minecraft:stone:0"}, {block.Of("stone"), Stack{}, ""},
		{block.Of("iron_ore"), pick, "1 x minecraft:raw_iron:0"}, {block.Of("deepslate_iron_ore"), pick, "1 x minecraft:raw_iron:0"},
		{block.Of("iron_ore"), silk, "1 x minecraft:iron_ore:0"}, {block.Of("glass"), Stack{}, ""}, {block.Of("glass"), silk, "1 x minecraft:glass:0"},
		{block.Of("oak_double_slab"), silk, "2 x minecraft:oak_slab:0"}, {block.Of("grass_block"), Stack{}, "1 x minecraft:dirt:0"},
		{block.Of("wooden_door"), Stack{}, "1 x minecraft:wooden_door:0"}, {block.Of("wooden_door").WithBit("upper_block_bit", true), Stack{}, ""},
		{block.Of("wall_sign"), Stack{}, "1 x minecraft:oak_sign:0"}, {block.Of("wheat"), Stack{}, "1 x minecraft:wheat_seeds:0"},
		{block.Of("oak_stairs").WithFacing(block.North), Stack{}, "1 x minecraft:oak_stairs:0"}, {block.Of("bedrock"), pick, ""},
		{block.Of("mob_spawner"), silk, ""}, {block.Of("snow_layer").WithInt("height", 7), Must("iron_shovel", 1), "4 x minecraft:snowball:0"},
	} {
		if got := one(c.b, c.tool); got != c.want {
			t.Errorf("%s with %s drops %q, not %q", c.b, c.tool, got, c.want)
		}
	}
}

func TestWear(t *testing.T) {
	p := Must("wooden_pickaxe", 1)
	n := 0
	for ; !p.Empty(); n++ {
		p = p.WearByBreaking(block.Of("stone"))
	}
	if n != 60 {
		t.Errorf("a wooden pickaxe breaks %d blocks", n)
	}
	if p := Must("wooden_pickaxe", 1).WearByBreaking(block.Of("torch")); p.Damage() != 0 {
		t.Error("a torch wears out a pickaxe")
	}
}

// Whatever a block drops can be put into an inventory, and what places a block comes back from it.
func TestPlacedComesBack(t *testing.T) {
	for id := block.ID(0); int(id) < block.Count(); id++ {
		for _, s := range Drops(id, Stack{}) {
			if s.Empty() || s.Count > s.MaxCount() {
				t.Errorf("%s drops %s", id, s)
			}
		}
	}
	for _, e := range Creative() {
		s := e.Item
		if b, ok := s.Places(); ok && PickBlock(b, 1).Name != s.Name {
			t.Errorf("%s places %s, which gives %s", s.Name, b, PickBlock(b, 1).Name)
		}
	}
}
