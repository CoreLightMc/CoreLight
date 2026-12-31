package item

import (
	"math"
	"math/bits"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// EnchantmentLevel is an enchantment on an item.
type EnchantmentLevel struct{ ID, Level int }

// Enchantments lists what is on the item.
func (s Stack) Enchantments() (out []EnchantmentLevel) {
	if l := s.NBT.GetListTag("ench"); l != nil {
		for _, v := range l.Values {
			if e, ok := v.(*nbt.Compound); ok {
				out = append(out, EnchantmentLevel{int(e.GetShort("id")), int(e.GetShort("lvl"))})
			}
		}
	}
	return out
}

// enchantRule says where an enchantment may go, and how good a table has to be for it.
type enchantRule struct {
	weight        int    // how often it comes: 10 common, 5 uncommon, 2 rare, 1 very rare
	first, second string // what the table puts it on, and what only an anvil can put it on
	low, step     int    // the power that level 1 needs, and what each further level needs more
	span          int
	table         bool
}

const (
	allArmor    = "helmet chestplate leggings boots"
	blockTools  = "axe pickaxe shovel hoe"
	allWeapons  = "sword trident bow crossbow spear mace " + blockTools
	otherThings = "shears flint_and_steel shield carrot_on_a_stick elytra brush"
)

// The first ones are those of NetherGames' table. The others only come from books.
var enchantRules = map[int]enchantRule{
	0:  {10, allArmor, "", 1, 11, 20, true},
	1:  {5, allArmor, "", 10, 8, 12, true},
	2:  {5, "boots", "", 5, 6, 10, true},
	3:  {2, allArmor, "", 5, 8, 12, true},
	4:  {5, allArmor, "", 3, 6, 15, true},
	5:  {1, "chestplate", "helmet leggings boots", 10, 20, 50, true},
	6:  {2, "helmet", "", 10, 10, 30, true},
	8:  {2, "helmet", "", 1, 0, 40, true},
	9:  {10, "sword axe spear", "", 1, 11, 20, true},
	12: {5, "sword spear", "", 5, 20, 50, true},
	13: {2, "sword spear", "mace", 10, 20, 50, true},
	15: {10, blockTools, "shears", 1, 10, 50, true},
	16: {1, blockTools, "shears", 15, 0, 50, true},
	17: {5, allArmor + " fishing_rod " + allWeapons, otherThings, 5, 8, 50, true},
	18: {2, blockTools, "", 15, 9, 50, true},
	19: {10, "bow", "", 1, 10, 15, true},
	20: {2, "bow", "", 12, 20, 25, true},
	21: {2, "bow", "", 20, 0, 30, true},
	22: {1, "bow", "", 20, 0, 30, true},

	25: {2, "", "boots", 10, 10, 15, false},
	26: {2, "", allArmor + " fishing_rod " + allWeapons + " " + otherThings, 25, 0, 50, false},
	28: {1, "", "all", 25, 0, 25, false},
	37: {1, "", "leggings", 25, 25, 50, false},

	7:         {2, "", "boots", 10, 10, 15, false},
	10:        {5, "", "sword axe spear mace", 5, 8, 20, false},
	11:        {5, "", "sword axe spear mace", 5, 8, 20, false},
	14:        {2, "", "sword spear", 15, 9, 50, false},
	23:        {2, "", "fishing_rod", 15, 9, 50, false},
	24:        {2, "", "fishing_rod", 15, 9, 50, false},
	27:        {1, "", allArmor + " elytra", 25, 0, 25, false},
	29:        {2, "", "trident", 1, 8, 20, false},
	30:        {2, "", "trident", 17, 7, 50, false},
	31:        {5, "", "trident", 12, 7, 50, false},
	32:        {1, "", "trident", 25, 0, 25, false},
	33:        {2, "", "crossbow", 20, 0, 30, false},
	34:        {10, "", "crossbow", 1, 10, 50, false},
	35:        {5, "", "crossbow", 12, 20, 50, false},
	36:        {1, "", "boots", 10, 10, 15, false},
	WindBurst: {2, "", "mace", 15, 9, 50, false},
	Density:   {5, "mace", "", 5, 8, 20, true},
	Breach:    {2, "mace", "", 15, 9, 50, true},
}

var maxLevels = func() map[int]int {
	out := map[int]int{}
	for _, e := range enchantmentNames {
		out[e.id] = e.max
	}
	return out
}()

// apart lists enchantments that can't be on the same item.
var apart = [][]int{{0, 1, 3, 4}, {7, 25}, {9, 10, 11, Density, Breach}, {14, 16}, {18, 16}, {23, 16}, {22, 26}, {31, 30}, {32, 30}, {33, 34}}

// EnchantmentsGoTogether tells whether two enchantments can be on the same item.
func EnchantmentsGoTogether(a, b int) bool {
	for _, g := range apart {
		if a != b && slices.Contains(g, a) && slices.Contains(g, b) {
			return false
		}
	}
	return true
}

// enchantKind is what the rules call the item.
func (s Stack) enchantKind() string {
	if c := s.Custom(); c != nil {
		if c.Armor != nil {
			return [...]string{"helmet", "chestplate", "leggings", "boots"}[c.Armor.Slot]
		}
		return enchantSlots[c.Tool]
	}
	n := s.Vanilla()
	for _, k := range strings.Fields(allArmor + " sword spear " + blockTools) {
		if strings.HasSuffix(n, "_"+k) {
			return k
		}
	}
	return n
}

func among(list, kind string) bool { return slices.Contains(strings.Fields(list), kind) }

// CanHave tells whether an enchantment can be put on the item with an anvil.
func (s Stack) CanHave(enchantment int) bool {
	r, ok := enchantRules[enchantment]
	if !ok || s.Empty() {
		return false
	}
	k := s.enchantKind()
	return k == "enchanted_book" || among(r.first, k) || among(r.second, k) || r.second == "all" && s.Durability() > 0
}

func (s Stack) enchantability() int {
	if c := s.Custom(); c != nil {
		return c.Enchantability
	}
	n := s.Vanilla()
	material, _, _ := strings.Cut(n, "_")
	if _, armor := s.ArmorSlot(); armor {
		if v := map[string]int{"leather": 15, "chainmail": 12, "copper": 8, "iron": 9, "turtle": 9, "golden": 25, "diamond": 10, "netherite": 15}[material]; v > 0 {
			return v
		}
		return 1
	}
	if k, _ := s.tool(); k != 0 && n != "shears" {
		return map[string]int{"wooden": 15, "golden": 22, "stone": 5, "copper": 13, "iron": 14, "diamond": 10, "netherite": 15}[material]
	}
	return 1
}

// EnchantOption is one of the three offers of an enchanting table.
type EnchantOption struct {
	Level        int // what the player must have; the cost is less
	Enchantments []EnchantmentLevel
	Name         string // the scribble
}

// EnchantOptions makes the offers for an item. The same seed gives the same offers.
func EnchantOptions(s Stack, seed int32, shelves int) []EnchantOption {
	if s.Empty() || len(s.Enchantments()) > 0 {
		return nil
	}
	r := rand.New(rand.NewPCG(uint64(uint32(seed)), 0x9e3779b97f4a7c15))
	shelves = min(max(shelves, 0), 15)
	between := func(low, high int) int { return low + r.IntN(high-low+1) }
	base := between(1, 8) + shelves/2 + between(0, shelves)
	var out []EnchantOption
	for _, level := range [3]int{max(base/3, 1), base*2/3 + 1, max(base, shelves*2)} {
		o := EnchantOption{Level: level, Enchantments: enchantFor(s, level, r)}
		if len(o.Enchantments) == 0 {
			return nil // nothing at all for this item
		}
		var name strings.Builder
		for range between(5, 15) {
			name.WriteByte(byte(between('a', 'z')))
		}
		o.Name = name.String()
		out = append(out, o)
	}
	return out
}

func enchantFor(s Stack, level int, r *rand.Rand) (out []EnchantmentLevel) {
	e := s.enchantability()
	power := level + r.IntN(e/4+1) + r.IntN(e/4+1) + 1
	power = int(math.Round(float64(power) * (1 + (r.Float64()+r.Float64()-1)*0.15)))
	kind := s.enchantKind()
	var can []EnchantmentLevel
	for id := range len(maxLevels) {
		rule, ok := enchantRules[id]
		if !ok || !rule.table || kind != "book" && !among(rule.first, kind) {
			continue
		}
		for l := maxLevels[id]; l > 0; l-- {
			if low := rule.low + rule.step*(l-1); power >= low && power <= low+rule.span {
				can = append(can, EnchantmentLevel{id, l})
				break
			}
		}
	}
	for {
		total := 0
		for _, c := range can {
			total += enchantRules[c.ID].weight
		}
		if total == 0 {
			return out
		}
		n := r.IntN(total)
		var got EnchantmentLevel
		for _, c := range can {
			if n -= enchantRules[c.ID].weight; n < 0 {
				got = c
				break
			}
		}
		out = append(out, got)
		if r.Float64() > float64(power+1)/50 {
			return out
		}
		can = slices.DeleteFunc(can, func(c EnchantmentLevel) bool { return c.ID == got.ID || !EnchantmentsGoTogether(c.ID, got.ID) })
		power /= 2
	}
}

// Enchant puts enchantments on the item. A book becomes an enchanted book.
func (s Stack) Enchant(list ...EnchantmentLevel) Stack {
	if s.Name == "minecraft:book" && len(list) > 0 {
		s.Name = "minecraft:enchanted_book"
	}
	for _, e := range list {
		s = s.WithEnchantment(e.ID, e.Level)
	}
	return s
}

// Disenchant takes off everything but curses, as a grindstone does, and tells how much experience was in it.
func (s Stack) Disenchant() (Stack, int) {
	worth := 0
	for _, e := range s.Enchantments() {
		if e.ID == 27 || e.ID == Vanishing {
			continue
		}
		worth += enchantRules[e.ID].low + enchantRules[e.ID].step*(e.Level-1)
		s = s.WithEnchantment(e.ID, 0)
	}
	if s.Name == "minecraft:enchanted_book" && len(s.Enchantments()) == 0 {
		s.Name = "minecraft:book"
	}
	return s.WithTag("RepairCost", nil), worth
}

// ---- the anvil

// repairs tells what repairs an item.
func (s Stack) repairs(with Stack) bool {
	n := s.Vanilla()
	material, _, _ := strings.Cut(n, "_")
	by := Ingredient{}
	switch {
	case s.Durability() == 0:
		return false
	case s.Custom() != nil:
		if r := s.Custom().Repair; r != "" {
			by = Any(r)
		}
	case n == "elytra":
		by = Any("phantom_membrane")
	case n == "shield":
		by = Tagged("planks")
	case n == "mace":
		by = Any("breeze_rod")
	case material == "wooden":
		by = Tagged("planks")
	case material == "stone":
		by = Tagged("stone_tool_materials")
	case material == "turtle":
		by = Any("turtle_scute")
	case material == "leather", material == "diamond":
		by = Any(material)
	case material == "chainmail":
		by = Any("iron_ingot")
	case material == "golden":
		by = Any("gold_ingot")
	case material == "iron", material == "copper", material == "netherite":
		by = Any(material + "_ingot")
	}
	return !by.Empty() && by.Matches(with)
}

// Combined is what an anvil makes.
type Combined struct {
	Item Stack
	Cost int // experience levels
	Used int // how many of the second item are used up
}

// Combine puts two items together in an anvil: it repairs the first one, or gives it the enchantments of the other.
// name is the new name, or the old one to leave it. ok is false if nothing would change.
func (s Stack) Combine(with Stack, name string) (c Combined, ok bool) {
	if s.Empty() {
		return c, false
	}
	uses := s.NBT.GetInt("RepairCost")
	if !with.Empty() {
		uses += with.NBT.GetInt("RepairCost")
	}
	uses = min(max(uses, 0), math.MaxInt32)
	r := s
	worked := false
	if name != s.CustomName() {
		r = r.WithCustomName(name)
		c.Cost++
	}
	if !with.Empty() {
		same := with.Name == s.Name && s.Durability() > 0
		if d := r.Damage(); d > 0 {
			switch {
			case r.repairs(with):
				for ; c.Used < with.Count && d > 0; c.Used++ {
					d -= r.Durability() / 4
					c.Cost++
				}
				r, worked = r.WithDamage(max(0, d)), true
			case same:
				d -= with.Durability() - with.Damage() + with.Durability()*12/100 - 1
				r, worked, c.Used = r.WithDamage(max(0, d)), true, 1
				c.Cost += 2
			}
		}
		if same || with.Name == "minecraft:enchanted_book" {
			for _, e := range with.Enchantments() {
				now := r.Enchantment(e.ID)
				if now == e.Level {
					e.Level++
				}
				e.Level = min(e.Level, max(maxLevels[e.ID], now))
				if e.Level <= now || !r.CanHave(e.ID) ||
					slices.ContainsFunc(r.Enchantments(), func(o EnchantmentLevel) bool { return !EnchantmentsGoTogether(o.ID, e.ID) }) {
					continue
				}
				each := map[int]int{10: 1, 5: 1, 2: 2, 1: 4}[enchantRules[e.ID].weight]
				if same && each*enchantRules[e.ID].weight != 10 && with.Name != "minecraft:enchanted_book" {
					each *= 2
				}
				c.Cost += each * (e.Level - now)
				r, worked, c.Used = r.WithEnchantment(e.ID, e.Level), true, max(c.Used, 1)
			}
		}
	}
	if c.Cost == 0 {
		return c, false
	}
	c.Cost += int(uses)
	if worked { // each time makes the next one dearer: 1, 3, 7, 15, ...
		uses = 1<<min(bits.Len64(uint64(uses+1)), 30) - 1
	}
	if uses > 0 {
		r = r.WithTag("RepairCost", nbt.Int(uses))
	}
	c.Item = r
	return c, true
}
