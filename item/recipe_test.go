package item

import (
	"testing"
)

func TestRecipes(t *testing.T) {
	list := Recipes()
	n := map[string]int{}
	for _, r := range list {
		n[r.Station]++
	}
	t.Log(len(list), n, len(BrewingRecipes()))
	for _, s := range []string{CraftingTable, Stonecutter, Cartography, SmithingTable, Furnace, BlastFurnace, Smoker, Campfire} {
		if n[s] == 0 {
			t.Errorf("no recipes for %s", s)
		}
	}
	find := func(station, name string) (out []*Recipe) {
		for _, r := range list {
			if r.Station == station && len(r.Output) > 0 && r.Output[0].Name == "minecraft:"+name {
				out = append(out, r)
			}
		}
		return out
	}
	var chest *Recipe
	for _, r := range find(CraftingTable, "chest") {
		if r.Input[0].Tag != "" {
			chest = r
		}
	}
	if chest.FitsInHand() || !find(CraftingTable, "oak_planks")[0].FitsInHand() || !find(CraftingTable, "stick")[0].FitsInHand() {
		t.Error("wrong grid")
	}
	oak, birch, stone := Must("oak_planks", 5), Must("birch_planks", 3), Must("stone", 3)
	if !chest.Uses([]Stack{oak, birch}, 1) || chest.Uses([]Stack{oak, stone}, 1) || chest.Uses([]Stack{oak, birch}, 2) || chest.Uses([]Stack{oak}, 1) ||
		chest.Uses([]Stack{oak, birch, stone}, 1) || !chest.Uses([]Stack{oak.WithCount(16)}, 2) {
		t.Error("the chest takes the wrong things")
	}
	// the picky ingredient must not go short
	r := &Recipe{Input: []Ingredient{Tagged("planks"), Any("oak_planks")}}
	if !r.Uses([]Stack{oak.WithCount(1), birch.WithCount(1)}, 1) || !r.Uses([]Stack{birch.WithCount(3), oak.WithCount(4), birch.WithCount(1)}, 4) || r.Uses([]Stack{birch.WithCount(2)}, 1) {
		t.Error("planks are shared out wrongly")
	}
	for name, want := range map[string]int{"coal": 1600, "oak_planks": 300, "crimson_planks": 0, "lava_bucket": 20000, "stick": 100, "stripped_oak_log": 300, "wooden_door": 200, "warped_stairs": 0, "oak_boat": 1200} {
		if got := Must(name, 1).FuelTime(); got != want {
			t.Errorf("%s burns %d, not %d", name, got, want)
		}
	}
	water := Must("potion", 1)
	made := map[string]bool{}
	for _, b := range BrewingRecipes() {
		if s := b.Brew(water, Must("nether_wart", 1)); !s.Empty() {
			made[s.String()] = true
		}
		if s := b.Brew(water, Must("gunpowder", 1)); !s.Empty() {
			made[s.String()] = true
		}
	}
	if !made["1 x minecraft:potion:4"] || !made["1 x minecraft:splash_potion:0"] || len(made) != 2 {
		t.Errorf("brewed %v", made)
	}
}

func TestRecipesOfVersions(t *testing.T) {
	for _, proto := range []int32{589, 594, 618, 630, 649, 662, 671, 685, 712, 729, 748, 766, 776, 786, 800, 818, 859, 924, 975, 1001, 2259} {
		v := ForProtocol(proto)
		sent, more, none := 0, 0, map[string]bool{}
		for _, r := range Recipes() {
			ok := true
			for _, o := range r.Output {
				ok = ok && v.InMenu(o)
			}
			n := 1
			seen := map[Ingredient]bool{}
			for _, i := range r.Needs() {
				if !seen[i] {
					seen[i] = true
					n *= len(v.Choices(i))
				}
			}
			switch {
			case !ok:
			case n == 0:
				if len(r.Output) > 0 {
					none[r.Output[0].Name] = true
				}
			default:
				sent++
				more += n - 1
			}
		}
		t.Logf("%d: %d recipes, %d more for tags; ingredients missing: %d %v", proto, sent, more, len(none), func() (l []string) {
			for n := range none {
				if len(l) < 12 {
					l = append(l, n)
				}
			}
			return
		}())
		if sent < 1500 {
			t.Error("too few")
		}
	}
	old, _ := ForProtocol(589).Ingredient(Any("birch_planks"))
	if old.Name != "minecraft:planks" || old.Meta != 2 {
		t.Errorf("birch planks in 1.20.0: %+v", old)
	}
	for proto, want := range map[int32]int{594: 2, 766: 2, 2259: 1} {
		if c := ForProtocol(proto).Choices(Tagged("mushrooms_for_stew")); len(c) != want {
			t.Errorf("mushrooms in %d: %+v", proto, c)
		}
	}
	now, _ := ForProtocol(766).Ingredient(Any("birch_planks"))
	if now.Name != "minecraft:birch_planks" || now.Meta != AnyMeta {
		t.Errorf("birch planks in 1.21.50: %+v", now)
	}
}
