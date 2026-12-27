package item

import "testing"

func TestCreative(t *testing.T) {
	list := Creative()
	if len(list) < 1500 {
		t.Fatalf("only %d items", len(list))
	}
	missing := map[int32]int{}
	for _, e := range list {
		s, _ := New(e.Item.Name, 1)
		if s.Block != e.Item.Block || s.IsBlock != e.Item.IsBlock {
			t.Errorf("%s has two kinds: %v and %v", s.Name, s.Block, e.Item.Block)
		}
		if s.IsBlock {
			if d := OfBlock(s.Block, 1); !d.SameType(s) {
				t.Errorf("%v becomes %v", s, d)
			}
		}
		if l, _, err := Load(e.Item.Save(3)); err != nil || !l.Equal(e.Item) {
			t.Errorf("%v (%v) was loaded as %v (%v): %v", e.Item, e.Item.Block, l, l.Block, err)
		}
		for _, p := range []int32{589, 766, 1001, 2225, 2259} {
			v := ForProtocol(p)
			n, ok := v.ToNetwork(e.Item)
			if !ok {
				missing[p]++
				continue
			}
			if b, err := v.FromNetwork(n); err != nil || b.Name != s.Name || b.Block != s.Block || b.Meta != e.Item.Meta {
				t.Errorf("protocol %d: %v came back as %v: %v", p, e.Item, b, err)
			}
		}
	}
	t.Log("items:", len(list), "missing by protocol:", missing)
	if missing[2259] > 0 {
		t.Error("the newest version lacks items")
	}
}

func TestKinds(t *testing.T) {
	for name, want := range map[string]int{"stone": 64, "diamond_sword": 1, "iron_boots": 1, "ender_pearl": 16, "oak_sign": 16, "water_bucket": 1, "bucket": 16,
		"white_shulker_box": 1, "diamond": 64, "oak_boat": 1, "potion": 1, "bed": 1, "snowball": 16, "oak_hanging_sign": 16, "music_disc_cat": 1, "axolotl_bucket": 1} {
		if s := Must(name, 1); s.MaxCount() != want {
			t.Errorf("%s: %d in a slot, not %d", name, s.MaxCount(), want)
		}
	}
	for name, want := range map[string]int{"stone": -1, "iron_helmet": 0, "elytra": 1, "golden_leggings": 2, "leather_boots": 3, "carved_pumpkin": 0, "creeper_head": 0, "diamond_horse_armor": -1} {
		slot, ok := Must(name, 1).ArmorSlot()
		if !ok {
			slot = -1
		}
		if slot != want {
			t.Errorf("%s is worn at %d, not %d", name, slot, want)
		}
	}
	for text, want := range map[string]string{"diamond": "minecraft:diamond", "MINECRAFT:Stone": "minecraft:stone", "wool:14": "minecraft:red_wool", "35:14": "minecraft:red_wool",
		"276": "minecraft:diamond_sword", "nothing": "", "stone:x": "", "": "", "99999": "", "stone:-1": ""} {
		s, err := Parse(text, 1)
		if s.Name != want || (err == nil) != (want != "") {
			t.Errorf("%q is %v (%v), not %s", text, s, err, want)
		}
	}
}
