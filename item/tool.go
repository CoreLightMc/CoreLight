package item

import (
	"math/rand/v2"
	"strings"

	"corelight/block"
)

// Numbers of the enchantments that matter to blocks.
const (
	AquaAffinity = 8
	Efficiency   = 15
	SilkTouch    = 16
	Unbreaking   = 17
	Fortune      = 18
)

type tier struct {
	level, durability int
	speed             float64
}

var tiers = map[string]tier{
	"wooden":    {block.WoodLevel, 60, 2},
	"golden":    {block.GoldLevel, 33, 12},
	"stone":     {block.StoneLevel, 132, 4},
	"copper":    {block.StoneLevel, 191, 5},
	"iron":      {block.IronLevel, 251, 6},
	"diamond":   {block.DiamondLevel, 1562, 8},
	"netherite": {block.NetheriteLevel, 2032, 9},
}

var toolKinds = map[string]block.Tool{"sword": block.Sword, "shovel": block.Shovel, "pickaxe": block.Pickaxe, "axe": block.Axe, "hoe": block.Hoe}

// tool tells what kind of tool the item is, and what it's made of.
func (s Stack) tool() (block.Tool, tier) {
	if c := s.Custom(); c != nil {
		if c.Tool == block.Hand {
			return block.Hand, tier{}
		}
		return c.Tool, tier{c.Level, c.Durability, c.Speed}
	}
	n := s.Vanilla()
	if n == "shears" {
		return block.Shears, tier{block.WoodLevel, 239, 15}
	}
	if m, k, ok := strings.Cut(n, "_"); ok {
		if t, ok := tiers[m]; ok && toolKinds[k] != 0 {
			return toolKinds[k], t
		}
	}
	return block.Hand, tier{}
}

// Tool is the kind of tool the item is, and its level. It's block.Hand for everything that isn't a tool.
func (s Stack) Tool() (kind block.Tool, level int) {
	k, t := s.tool()
	return k, t.level
}

// CanHarvest tells whether the block drops something when it's broken with the item.
func (s Stack) CanHarvest(b block.ID) bool {
	need, level := b.Mining()
	kind, t := s.tool()
	return need == block.Hand || level == block.AnyLevel || need&kind != 0 && t.level >= level
}

// BreakTime is how many seconds it takes to break the block with the item, on the ground and without any effects.
// It's 0 for blocks that break at once. Look at Breakable first.
func (s Stack) BreakTime(b block.ID) float64 {
	need, _ := b.Mining()
	kind, t := s.tool()
	hardness := b.Type().Hardness
	if hardness <= 0 {
		return 0
	}
	name := b.Vanilla()
	leaves := strings.HasSuffix(name, "leaves") || strings.HasSuffix(name, "leaves_flowered")
	if leaves && kind == block.Shears || name == "bamboo" && kind == block.Sword {
		return 0
	}
	time := hardness * 5
	if s.CanHarvest(b) {
		time = hardness * 1.5
	}
	speed := 1.0
	switch {
	case need&kind != 0 && kind == block.Sword:
		speed = 10
	case need&kind != 0 && kind == block.Shears && strings.Contains(name, "wool"):
		speed = 5
	case need&kind != 0:
		speed = t.speed
	}
	if need&kind != 0 {
		if e := s.Enchantment(Efficiency); e > 0 {
			speed += float64(e*e + 1)
		}
	}
	if kind == block.Sword {
		speed *= 1.5
	}
	return time / speed
}

// Durability is how much damage the item takes before it breaks, or 0 for items that don't wear out.
func (s Stack) Durability() int {
	if _, t := s.tool(); t.durability > 0 {
		return t.durability
	}
	if c := s.Custom(); c != nil {
		return c.Durability
	}
	return durability[s.Vanilla()]
}

var durability = map[string]int{
	"leather_helmet": 56, "leather_chestplate": 81, "leather_leggings": 76, "leather_boots": 66,
	"copper_helmet": 122, "copper_chestplate": 177, "copper_leggings": 166, "copper_boots": 144,
	"chainmail_helmet": 166, "chainmail_chestplate": 241, "chainmail_leggings": 226, "chainmail_boots": 196,
	"iron_helmet": 166, "iron_chestplate": 241, "iron_leggings": 226, "iron_boots": 196,
	"golden_helmet": 78, "golden_chestplate": 113, "golden_leggings": 106, "golden_boots": 92,
	"diamond_helmet": 364, "diamond_chestplate": 529, "diamond_leggings": 496, "diamond_boots": 430,
	"netherite_helmet": 408, "netherite_chestplate": 593, "netherite_leggings": 556, "netherite_boots": 482,
	"turtle_helmet": 276, "flint_and_steel": 65, "bow": 385, "crossbow": 464, "trident": 251, "fishing_rod": 384,
	"shield": 337, "elytra": 433, "brush": 65, "mace": 501,
}

// Unbreakable tells whether the item never wears out.
func (s Stack) Unbreakable() bool { return s.NBT.GetByte("Unbreakable") != 0 }

// Wear damages the item, and leaves nothing of it when it breaks.
func (s Stack) Wear(amount int) Stack {
	most := s.Durability()
	if most == 0 || amount <= 0 || s.Unbreakable() {
		return s
	}
	if e := s.Enchantment(Unbreaking); e > 0 {
		kept := 0
		for range amount {
			if rand.Float64() > 1/float64(e+1) {
				kept++
			}
		}
		amount -= kept
	}
	if d := s.Damage() + amount; d < most {
		return s.WithDamage(d)
	}
	return Stack{}
}

// WearByBreaking damages the item as breaking a block does.
func (s Stack) WearByBreaking(b block.ID) Stack {
	kind, _ := s.tool()
	switch {
	case kind == block.Shears:
		return s.Wear(1)
	case kind == block.Hand || b.Type().Hardness <= 0:
		return s
	case kind == block.Sword:
		return s.Wear(2)
	}
	return s.Wear(1)
}
