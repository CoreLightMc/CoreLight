package item

import (
	"testing"

	"corelight/effect"
)

func TestFood(t *testing.T) {
	for n, f := range foods {
		if s, ok := New(n, 1); !ok {
			t.Errorf("there is no item %s", n)
		} else if g, ok := s.Food(); !ok || g.Hunger != f.Hunger || g.Ticks == 0 {
			t.Errorf("%s: %+v", n, g)
		}
		if f.Leaves != "" {
			Must(f.Leaves, 1)
		}
	}
	if _, ok := Must("stone", 1).Food(); ok {
		t.Error("stone can be eaten")
	}
	if len(potionEffects) != potions[len(potions)-1].last+1 {
		t.Errorf("%d potionEffects", len(potionEffects))
	}
	for _, e := range []struct {
		meta int
		want effect.Effect
	}{{16, effect.Effect{Type: effect.Speed, Duration: 1800, Amplifier: 1}}, {22, effect.Effect{Type: effect.InstantHealth, Duration: 1, Amplifier: 1}},
		{36, effect.Effect{Type: effect.Wither, Duration: 800, Amplifier: 1}}, {42, effect.Effect{Type: effect.Slowness, Duration: 400, Amplifier: 3}},
		{43, effect.Effect{Type: effect.WindCharged, Duration: 3600}}, {44, effect.Effect{Type: effect.Weaving, Duration: 3600}},
		{45, effect.Effect{Type: effect.Oozing, Duration: 3600}}, {46, effect.Effect{Type: effect.Infested, Duration: 3600}},
		{47, effect.Effect{Type: effect.Freezing, Duration: 900}}, {48, effect.Effect{Type: effect.Freezing, Duration: 1800}}} {
		s := Must("potion", 1)
		s.Meta = e.meta
		if f, ok := s.Food(); !ok || len(f.Effects()) != 1 || f.Effects()[0] != e.want {
			t.Errorf("potion %d: %v", e.meta, f.Effects())
		}
	}
}

func TestCombatValues(t *testing.T) {
	for n, want := range map[string]float64{"diamond_sword": 8, "netherite_axe": 8, "iron_pickaxe": 5, "wooden_shovel": 2, "stone_hoe": 1, "stick": 1, "trident": 9} {
		if got := Must(n, 1).AttackDamage(); got != want {
			t.Errorf("%s hits with %v", n, got)
		}
	}
	for n, want := range map[string]int{"diamond_chestplate": 8, "iron_boots": 2, "turtle_helmet": 2, "elytra": 0, "leather_leggings": 2, "stone": 0} {
		if got := Must(n, 1).ArmorPoints(); got != want {
			t.Errorf("%s protects with %d", n, got)
		}
	}
	if s := Must("iron_axe", 1).WearByAttack(); s.Damage() != 2 {
		t.Errorf("worn by %d", s.Damage())
	}
}
