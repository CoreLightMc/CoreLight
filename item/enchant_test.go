package item

import "testing"

func TestEnchanting(t *testing.T) {
	sword, book := Must("diamond_sword", 1), Must("book", 1)
	most := 0
	for seed := range int32(500) {
		for _, s := range []Stack{sword, book, Must("bow", 1), Must("iron_helmet", 1), Must("golden_pickaxe", 1)} {
			list := EnchantOptions(s, seed, 15)
			if len(list) != 3 {
				t.Fatalf("%d offers for %v", len(list), s)
			}
			for i, o := range list {
				again := EnchantOptions(s, seed, 15)[i]
				if again.Name != o.Name || again.Level != o.Level || len(again.Enchantments) != len(o.Enchantments) {
					t.Fatal("the offers changed")
				}
				most = max(most, o.Level)
				made := s.Enchant(o.Enchantments...)
				if len(made.Enchantments()) != len(o.Enchantments) || s.Name == book.Name && made.Name != "minecraft:enchanted_book" {
					t.Fatalf("%v from %v", made, o)
				}
				for _, a := range o.Enchantments {
					if a.Level > maxLevels[a.ID] || !made.CanHave(a.ID) {
						t.Fatalf("%v on %v", a, s)
					}
					for _, b := range o.Enchantments {
						if !EnchantmentsGoTogether(a.ID, b.ID) {
							t.Fatalf("%v and %v together", a, b)
						}
					}
				}
			}
		}
	}
	if most != 30 {
		t.Errorf("the best offer needs level %d", most)
	}
	if EnchantOptions(Must("stone", 1), 1, 15) != nil || EnchantOptions(sword.WithEnchantment(Sharpness, 1), 1, 15) != nil {
		t.Error("offers for something that can't have any")
	}
}

func TestAnvil(t *testing.T) {
	sword := Must("diamond_sword", 1)
	worn := sword.WithDamage(1000)
	check := func(what string, a, b Stack, name string, cost, used int, f func(Stack) bool) Stack {
		t.Helper()
		c, ok := a.Combine(b, name)
		if !ok || c.Cost != cost || c.Used != used || !f(c.Item) {
			t.Errorf("%s: %+v %v", what, c, ok)
		}
		return c.Item
	}
	check("name", sword, Stack{}, "§6Blade", 1, 0, func(s Stack) bool { return s.CustomName() == "§6Blade" && !s.NBT.Has("RepairCost") })
	once := check("two diamonds", worn, Must("diamond", 2), "", 2, 2, func(s Stack) bool { return s.Damage() == 1000-780 && s.NBT.GetInt("RepairCost") == 1 })
	check("only as many as needed", once, Must("diamond", 64), "", 2, 1, func(s Stack) bool { return s.Damage() == 0 && s.NBT.GetInt("RepairCost") == 3 })
	check("two swords", worn, worn, "", 2, 1, func(s Stack) bool { return s.Damage() == 1000-562-187+1 })
	book := func(e, l int) Stack { return Must("enchanted_book", 1).WithEnchantment(e, l) }
	sharp := check("book", sword, book(Sharpness, 4), "", 4, 1, func(s Stack) bool { return s.Enchantment(Sharpness) == 4 })
	check("4 and 4 are 5", sharp, book(Sharpness, 4), "", 2, 1, func(s Stack) bool { return s.Enchantment(Sharpness) == 5 && s.NBT.GetInt("RepairCost") == 3 })
	check("sword onto sword", sword, sword.WithEnchantment(FireAspect, 2), "", 8, 1, func(s Stack) bool { return s.Enchantment(FireAspect) == 2 })
	for _, no := range [][2]Stack{{sharp, book(10, 5)}, {sword, book(Protection, 1)}, {sword, Stack{}}, {sword, Must("diamond", 1)}, {sharp, book(Sharpness, 3)}, {Must("stone", 1), Must("stone", 1)}, {sword.WithEnchantment(Sharpness, 10), book(Sharpness, 5)}, {sword, sword}} {
		if c, ok := no[0].Combine(no[1], no[0].CustomName()); ok {
			t.Errorf("%v with %v made %+v", no[0], no[1], c)
		}
	}
	s, worth := sharp.WithEnchantment(Vanishing, 1).Disenchant()
	if len(s.Enchantments()) != 1 || worth != 34 || s.NBT.Has("RepairCost") {
		t.Errorf("ground: %v, worth %d", s, worth)
	}
}
