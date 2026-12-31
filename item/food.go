package item

import (
	"math/rand/v2"

	"corelight/effect"
)

// Food is something to eat or drink.
type Food struct {
	Hunger     int     // two are one drumstick
	Saturation float64 // how long it takes until one gets hungry again
	Always     bool    // it can be eaten without being hungry
	Drink      bool
	Ticks      int    // how long it takes
	Leaves     string // what remains in the hand, such as a bowl
	Milk       bool   // it ends all effects
	Teleports  bool   // chorus fruit
	Gives      []effect.Effect
	effects    func() []effect.Effect // for food where it's a matter of luck
}

// Effects are what the food does. With some food it's a matter of luck.
func (f Food) Effects() []effect.Effect {
	if f.effects == nil {
		return f.Gives
	}
	return f.effects()
}

func gives(e ...effect.Effect) func() []effect.Effect {
	return func() []effect.Effect { return e }
}

const bowl, bottle = "bowl", "glass_bottle"

var foods = map[string]Food{
	"apple": {Hunger: 4, Saturation: 2.4}, "baked_potato": {Hunger: 5, Saturation: 7.2}, "beetroot": {Hunger: 1, Saturation: 1.2},
	"beetroot_soup": {Hunger: 6, Saturation: 7.2, Leaves: bowl}, "bread": {Hunger: 5, Saturation: 6}, "carrot": {Hunger: 3, Saturation: 4.8},
	"chorus_fruit": {Hunger: 4, Saturation: 2.4, Always: true, Teleports: true}, "tropical_fish": {Hunger: 1, Saturation: 0.2},
	"cooked_chicken": {Hunger: 6, Saturation: 7.2}, "cooked_cod": {Hunger: 5, Saturation: 6}, "cooked_mutton": {Hunger: 6, Saturation: 9.6},
	"cooked_porkchop": {Hunger: 8, Saturation: 12.8}, "cooked_rabbit": {Hunger: 5, Saturation: 6}, "cooked_salmon": {Hunger: 6, Saturation: 9.6},
	"cookie": {Hunger: 2, Saturation: 0.4}, "dried_kelp": {Hunger: 1, Saturation: 0.6, Ticks: 16}, "glow_berries": {Hunger: 2, Saturation: 0.4},
	"golden_carrot": {Hunger: 6, Saturation: 14.4}, "honey_bottle": {Hunger: 6, Saturation: 1.2, Always: true, Drink: true, Ticks: 40, Leaves: bottle},
	"melon_slice": {Hunger: 2, Saturation: 1.2}, "mushroom_stew": {Hunger: 6, Saturation: 7.2, Leaves: bowl}, "potato": {Hunger: 1, Saturation: 0.6},
	"pumpkin_pie": {Hunger: 8, Saturation: 4.8}, "rabbit_stew": {Hunger: 10, Saturation: 12, Leaves: bowl}, "beef": {Hunger: 3, Saturation: 1.8},
	"cod": {Hunger: 2, Saturation: 0.4}, "mutton": {Hunger: 2, Saturation: 1.2}, "porkchop": {Hunger: 3, Saturation: 0.6}, "rabbit": {Hunger: 3, Saturation: 1.8},
	"salmon": {Hunger: 2, Saturation: 0.2}, "cooked_beef": {Hunger: 8, Saturation: 12.8}, "sweet_berries": {Hunger: 2, Saturation: 1.2},
	"golden_apple": {Hunger: 4, Saturation: 9.6, Always: true, effects: gives(effect.Effect{Type: effect.Regeneration, Duration: 100, Amplifier: 1},
		effect.Effect{Type: effect.Absorption, Duration: 2400})},
	"enchanted_golden_apple": {Hunger: 4, Saturation: 9.6, Always: true, effects: gives(effect.Effect{Type: effect.Regeneration, Duration: 600, Amplifier: 1},
		effect.Effect{Type: effect.Absorption, Duration: 2400, Amplifier: 3}, effect.Effect{Type: effect.Resistance, Duration: 6000},
		effect.Effect{Type: effect.FireResistance, Duration: 6000})},
	"poisonous_potato": {Hunger: 2, Saturation: 1.2, effects: perhaps(60, effect.Effect{Type: effect.Poison, Duration: 100})},
	"chicken":          {Hunger: 2, Saturation: 1.2, effects: perhaps(30, effect.Effect{Type: effect.Hunger, Duration: 600})},
	"rotten_flesh":     {Hunger: 4, Saturation: 0.8, effects: perhaps(80, effect.Effect{Type: effect.Hunger, Duration: 600})},
	"spider_eye":       {Hunger: 2, Saturation: 3.2, effects: gives(effect.Effect{Type: effect.Poison, Duration: 80})},
	"pufferfish": {Hunger: 1, Saturation: 0.2, effects: gives(effect.Effect{Type: effect.Hunger, Duration: 300, Amplifier: 2},
		effect.Effect{Type: effect.Poison, Duration: 1200, Amplifier: 3}, effect.Effect{Type: effect.Nausea, Duration: 300, Amplifier: 1})},
	"milk_bucket": {Always: true, Drink: true, Milk: true, Leaves: "bucket"},
}

// perhaps gives an effect with a chance in percent.
func perhaps(chance int, e effect.Effect) func() []effect.Effect {
	return func() []effect.Effect {
		if rand.IntN(100) < chance {
			return []effect.Effect{e}
		}
		return nil
	}
}

var stews = []effect.Effect{{Type: effect.NightVision, Duration: 80}, {Type: effect.JumpBoost, Duration: 80}, {Type: effect.Weakness, Duration: 140},
	{Type: effect.Blindness, Duration: 120}, {Type: effect.Poison, Duration: 200}, {Type: effect.Saturation, Duration: 6}, {Type: effect.Saturation, Duration: 6},
	{Type: effect.FireResistance, Duration: 40}, {Type: effect.Regeneration, Duration: 120}, {Type: effect.Wither, Duration: 120}}

// potionEffects are the effects by the number of the potion. The first five do nothing.
var potionEffects = [][]effect.Effect{5: one(effect.NightVision, 3600, 0), one(effect.NightVision, 9600, 0), one(effect.Invisibility, 3600, 0), one(effect.Invisibility, 9600, 0),
	one(effect.JumpBoost, 3600, 0), one(effect.JumpBoost, 9600, 0), one(effect.JumpBoost, 1800, 1), one(effect.FireResistance, 3600, 0), one(effect.FireResistance, 9600, 0),
	one(effect.Speed, 3600, 0), one(effect.Speed, 9600, 0), one(effect.Speed, 1800, 1), one(effect.Slowness, 1800, 0), one(effect.Slowness, 4800, 0),
	one(effect.WaterBreathing, 3600, 0), one(effect.WaterBreathing, 9600, 0), one(effect.InstantHealth, 1, 0), one(effect.InstantHealth, 1, 1),
	one(effect.InstantDamage, 1, 0), one(effect.InstantDamage, 1, 1), one(effect.Poison, 900, 0), one(effect.Poison, 2400, 0), one(effect.Poison, 440, 1),
	one(effect.Regeneration, 900, 0), one(effect.Regeneration, 2400, 0), one(effect.Regeneration, 440, 1), one(effect.Strength, 3600, 0), one(effect.Strength, 9600, 0),
	one(effect.Strength, 1800, 1), one(effect.Weakness, 1800, 0), one(effect.Weakness, 4800, 0), one(effect.Wither, 800, 1), turtle(400, 3, 2), turtle(800, 3, 2),
	turtle(400, 5, 3), one(effect.SlowFalling, 1800, 0), one(effect.SlowFalling, 4800, 0), one(effect.Slowness, 400, 3),
	43: one(effect.WindCharged, 3600, 0), one(effect.Weaving, 3600, 0), one(effect.Oozing, 3600, 0), one(effect.Infested, 3600, 0),
	47: one(effect.Freezing, 900, 0), one(effect.Freezing, 1800, 0)}

func one(t effect.Type, duration, amplifier int) []effect.Effect {
	return []effect.Effect{{Type: t, Duration: duration, Amplifier: amplifier}}
}

func turtle(duration, slow, resist int) []effect.Effect {
	return append(one(effect.Slowness, duration, slow), one(effect.Resistance, duration, resist)...)
}

// PotionEffects are the effects of a potion, splash potion or lingering potion.
func (s Stack) PotionEffects() []effect.Effect {
	if s.Meta < 0 || s.Meta >= len(potionEffects) {
		return nil
	}
	return potionEffects[s.Meta]
}

// Food tells what eating or drinking the item does. ok is false for everything that can't be eaten.
func (s Stack) Food() (f Food, ok bool) {
	if c := s.Custom(); c != nil && c.Food != nil {
		return *c.Food, true
	}
	n := s.Vanilla()
	switch f, ok = foods[n]; n {
	case "suspicious_stew":
		f, ok = Food{Hunger: 6, Saturation: 7.2, Always: true, Leaves: bowl}, true
		if s.Meta >= 0 && s.Meta < len(stews) {
			f.effects = gives(stews[s.Meta])
		}
	case "potion":
		f, ok = Food{Always: true, Drink: true, Leaves: bottle, effects: gives(s.PotionEffects()...)}, true
	}
	if ok && f.Ticks == 0 {
		f.Ticks = 32
	}
	return f, ok
}
