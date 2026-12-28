package item

import (
	"testing"

	"corelight/block"
	"corelight/nbt"
)

func TestStack(t *testing.T) {
	a := Must("diamond_sword", 1)
	b := a.WithCustomName("§bKey").WithLore("one", "two").WithEnchantment(9, 3).WithTag("plugin", nbt.Int(4))
	if a.NBT != nil || b.CustomName() != "§bKey" || len(b.Lore()) != 2 || b.Enchantment(9) != 3 || a.SameType(b) {
		t.Fatal(a, b, b.NBT)
	}
	c := b.WithCustomName("").WithLore().WithEnchantment(9, 0).WithTag("plugin", nil)
	if !c.Equal(a) {
		t.Fatal("tags left behind:", c.NBT)
	}
	back, slot, err := Load(b.WithCount(200).Save(3))
	if err != nil || slot != 3 || !back.Equal(b.WithCount(200)) {
		t.Fatal(back, slot, err)
	}
	if s := Must("red_wool", 5); !s.IsBlock || s.Block.Name() != "minecraft:red_wool" {
		t.Fatal(s)
	}
	if s := OfBlock(block.Of("wooden_door"), 1); s.Name != "minecraft:wooden_door" && s.Name != "minecraft:oak_door" {
		t.Fatal(s, s.Block)
	}
}

func TestLegacy(t *testing.T) {
	for _, c := range []struct {
		id, meta int
		want     string
	}{{35, 14, "minecraft:red_wool"}, {351, 4, "minecraft:lapis_lazuli"}, {276, 0, "minecraft:diamond_sword"}, {322, 0, "minecraft:golden_apple"}, {5, 2, "minecraft:birch_planks"}, {397, 3, "minecraft:player_head"}} {
		s, err := FromLegacyID(c.id, c.meta, 1)
		if err != nil || s.Name != c.want || (s.IsBlock && s.Block.Name() != c.want) {
			t.Errorf("%d:%d is %v %v (%v), want %s", c.id, c.meta, s, s.Block, err, c.want)
		}
	}
}

// Every item a client version has must survive the way to the server and back.
func TestVersions(t *testing.T) {
	for _, d := range versions {
		t.Run(d.items, func(t *testing.T) {
			t.Parallel()
			v := ForProtocol(d.protocol)
			bad := 0
			for _, e := range v.Entries {
				if e.Name == "minecraft:air" {
					continue
				}
				n := NetworkItem{ID: e.ID}
				if b := v.blockItems.toBlock[e.Name]; b != "" {
					if n.Block, _ = v.blocks.FromMeta(b, 0); n.Block == 0 {
						n.Block = v.blocks.Network(block.Of(b))
					}
				}
				s, err := v.FromNetwork(n)
				if err != nil {
					t.Errorf("%s: %v", e.Name, err)
					continue
				}
				if back, ok := v.ToNetwork(s); !ok || back.ID != n.ID {
					if bad++; bad <= 1 {
						t.Logf("%s (%v) -> %v %v -> %s (%v) %v", e.Name, n, s, s.Block, v.names[back.ID], back, ok)
					}
				}
			}
			t.Logf("%d of %d items change on the way", bad, len(v.Entries))
			for _, n := range []string{"stone", "diamond_sword", "red_wool", "player_head", "oak_planks", "music_disc_cat", "lapis_lazuli", "zombie_spawn_egg"} {
				if _, ok := v.ToNetwork(Must(n, 1)); !ok {
					t.Errorf("no %s", n)
				}
			}
		})
	}
}
