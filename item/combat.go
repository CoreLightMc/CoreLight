package item

import (
	"strings"

	"corelight/block"
)

// Numbers of the enchantments that matter in a fight.
const (
	Protection           = 0
	FireProtection       = 1
	FeatherFalling       = 2
	BlastProtection      = 3
	ProjectileProtection = 4
	Thorns               = 5
	Respiration          = 6
	Sharpness            = 9
	Knockback            = 12
	FireAspect           = 13
	Power                = 19
	Punch                = 20
	Flame                = 21
	Infinity             = 22
	Mending              = 26
	Vanishing            = 28
	Multishot            = 33
	Piercing             = 34
	QuickCharge          = 35
	WindBurst            = 38
	Density              = 39
	Breach               = 40
)

type enchantment struct{ id, max int }

var enchantmentNames = map[string]enchantment{
	"protection": {0, 4}, "fire_protection": {1, 4}, "feather_falling": {2, 4}, "blast_protection": {3, 4}, "projectile_protection": {4, 4}, "thorns": {5, 3},
	"respiration": {6, 3}, "depth_strider": {7, 3}, "aqua_affinity": {8, 1}, "sharpness": {9, 5}, "smite": {10, 5}, "bane_of_arthropods": {11, 5},
	"knockback": {12, 2}, "fire_aspect": {13, 2}, "looting": {14, 3}, "efficiency": {15, 5}, "silk_touch": {16, 1}, "unbreaking": {17, 3}, "fortune": {18, 3},
	"power": {19, 5}, "punch": {20, 2}, "flame": {21, 1}, "infinity": {22, 1}, "luck_of_the_sea": {23, 3}, "lure": {24, 3}, "frost_walker": {25, 2},
	"mending": {26, 1}, "binding": {27, 1}, "vanishing": {28, 1}, "impaling": {29, 5}, "riptide": {30, 3}, "loyalty": {31, 3}, "channeling": {32, 1},
	"multishot": {33, 1}, "piercing": {34, 4}, "quick_charge": {35, 3}, "soul_speed": {36, 3}, "swift_sneak": {37, 3},
	"wind_burst": {WindBurst, 3}, "density": {Density, 5}, "breach": {Breach, 4},
}

// ParseEnchantment finds an enchantment by its name, and the highest level it has in the game.
func ParseEnchantment(name string) (id, most int, ok bool) {
	e, ok := enchantmentNames[strings.TrimPrefix(strings.ToLower(name), "minecraft:")]
	return e.id, e.max, ok
}

// EnchantmentNames lists the enchantments.
func EnchantmentNames() (out []string) {
	for n := range enchantmentNames {
		out = append(out, n)
	}
	return out
}

var tierDamage = map[string]float64{"wooden": 5, "golden": 5, "stone": 6, "copper": 6, "iron": 7, "diamond": 8, "netherite": 9}

// AttackDamage is how much a hit with the item hurts, without enchantments. Two are one heart.
func (s Stack) AttackDamage() float64 {
	if c := s.Custom(); c != nil {
		return max(1, c.Damage)
	}
	n := s.Vanilla()
	switch n {
	case "trident":
		return 9
	case "mace":
		return 6
	}
	kind, _ := s.tool()
	m, _, _ := strings.Cut(n, "_")
	switch kind {
	case block.Sword:
		return tierDamage[m]
	case block.Axe:
		return tierDamage[m] - 1
	case block.Pickaxe:
		return tierDamage[m] - 2
	case block.Shovel:
		return tierDamage[m] - 3
	}
	return 1
}

// WearByAttack damages the item as hitting someone does.
func (s Stack) WearByAttack() Stack {
	kind, _ := s.tool()
	switch {
	case kind == block.Axe, kind == block.Pickaxe, kind == block.Shovel:
		return s.Wear(2)
	case kind == block.Sword, kind == block.Hoe, s.Name == "minecraft:trident", s.Name == "minecraft:mace":
		return s.Wear(1)
	}
	return s
}

var armor = map[string][4]int{ // helmet, chestplate, leggings, boots
	"leather": {1, 3, 2, 1}, "golden": {2, 5, 3, 1}, "chainmail": {2, 5, 4, 1}, "copper": {2, 4, 3, 1}, "iron": {2, 6, 5, 2},
	"diamond": {3, 8, 6, 3}, "netherite": {3, 8, 6, 3}, "turtle": {2},
}

// ArmorPoints is how much the item protects when it's worn. Each point takes away 4% of the damage.
func (s Stack) ArmorPoints() int {
	if c := s.Custom(); c != nil {
		if c.Armor == nil {
			return 0
		}
		return c.Armor.Points
	}
	m, part, _ := strings.Cut(s.Vanilla(), "_")
	for i, p := range [4]string{"helmet", "chestplate", "leggings", "boots"} {
		if p == part {
			return armor[m][i]
		}
	}
	return 0
}

// KeptOnDeath tells whether a dead player keeps the item.
func (s Stack) KeptOnDeath() bool { return s.NBT.GetByte("minecraft:keep_on_death") != 0 }
