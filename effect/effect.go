// Package effect knows the effects that players can have, such as speed and poison.
package effect

import (
	"strconv"
	"strings"
)

// Type is a kind of effect. The numbers are the game's.
type Type int

const (
	Speed Type = iota + 1
	Slowness
	Haste
	MiningFatigue
	Strength
	InstantHealth
	InstantDamage
	JumpBoost
	Nausea
	Regeneration
	Resistance
	FireResistance
	WaterBreathing
	Invisibility
	Blindness
	NightVision
	Hunger
	Weakness
	Poison
	Wither
	HealthBoost
	Absorption
	Saturation
	Levitation
	FatalPoison
	ConduitPower
	SlowFalling
	BadOmen
	VillageHero
	Darkness
	WindCharged Type = 32
	Weaving     Type = 33
	Oozing      Type = 34
	Infested    Type = 35
	Freezing    Type = 38
)

// Forever is the duration of an effect that doesn't end by itself.
const Forever = -1

// Effect is an effect on someone.
type Effect struct {
	Type      Type
	Duration  int // in ticks, or Forever
	Amplifier int // one less than the level that the game shows
	Hidden    bool
	Ambient   bool // from a beacon: hardly visible
}

// Level is the level that the game shows, from 1.
func (e Effect) Level() int { return e.Amplifier + 1 }

type info struct {
	name  string
	color uint32
}

var infos = map[Type]info{
	Speed: {"speed", 0x7cafc6}, Slowness: {"slowness", 0x5a6c81}, Haste: {"haste", 0xd9c043}, MiningFatigue: {"mining_fatigue", 0x4a4217},
	Strength: {"strength", 0x932423}, InstantHealth: {"instant_health", 0xf82423}, InstantDamage: {"instant_damage", 0x430a09},
	JumpBoost: {"jump_boost", 0x22ff4c}, Nausea: {"nausea", 0x551d4a}, Regeneration: {"regeneration", 0xcd5cab}, Resistance: {"resistance", 0x99453a},
	FireResistance: {"fire_resistance", 0xe49a3a}, WaterBreathing: {"water_breathing", 0x2e5299}, Invisibility: {"invisibility", 0x7f8392},
	Blindness: {"blindness", 0x1f1f23}, NightVision: {"night_vision", 0x1f1fa1}, Hunger: {"hunger", 0x587653}, Weakness: {"weakness", 0x484d48},
	Poison: {"poison", 0x4e9331}, Wither: {"wither", 0x352a27}, HealthBoost: {"health_boost", 0xf87d23}, Absorption: {"absorption", 0x2552a5},
	Saturation: {"saturation", 0xf82423}, Levitation: {"levitation", 0xceffff}, FatalPoison: {"fatal_poison", 0x4e9331},
	ConduitPower: {"conduit_power", 0x1dc2d1}, SlowFalling: {"slow_falling", 0xf7f8e0}, BadOmen: {"bad_omen", 0x0b6138},
	VillageHero: {"village_hero", 0x44ff44}, Darkness: {"darkness", 0x292721},
	WindCharged: {"wind_charged", 0xb8d2e3}, Weaving: {"weaving", 0x78695a}, Oozing: {"oozing", 0x99ffa3},
	Infested: {"infested", 0x8c9b8c}, Freezing: {"freezing", 0x83c9f4},
}

// Known tells whether the effect exists.
func (t Type) Known() bool { return infos[t].name != "" }

func (t Type) String() string { return infos[t].name }

// Color is the colour of its bubbles, as 0xRRGGBB.
func (t Type) Color() uint32 { return infos[t].color }

// Instant tells whether it works at once and is over then.
func (t Type) Instant() bool { return t == InstantHealth || t == InstantDamage || t == Saturation }

// Names lists all effects in the order of their numbers.
func Names() (out []string) {
	for t := Speed; t <= Freezing; t++ {
		if !t.Known() {
			continue
		}
		out = append(out, t.String())
	}
	return out
}

// Parse finds an effect by its name or number.
func Parse(s string) (Type, bool) {
	s = strings.TrimPrefix(strings.ToLower(s), "minecraft:")
	if n, err := strconv.Atoi(s); err == nil {
		return Type(n), Type(n).Known()
	}
	for t, i := range infos {
		if i.name == s {
			return t, true
		}
	}
	return 0, false
}
