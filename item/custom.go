package item

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"corelight/block"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// Custom describes an item that the game doesn't have itself. Only Name and Texture are needed.
type Custom struct {
	// Name is the item's name with a prefix of your own, such as "myserver:ruby". Never change it later: worlds and
	// players' files know the item by it.
	Name string
	// Title is what players read.
	Title string
	// Texture is the picture of the item.
	Texture block.Texture

	Max       int    // how many fit in one slot; 0 stands for 64, or 1 for tools and armour
	Category  string // where it is in the creative menu: "items" (used if empty), "equipment", "construction" or "nature"
	Group     string // a group there to put it in, such as "itemGroup.name.sword"
	NotInMenu bool
	Glint     bool // it shines like an enchanted item
	Held      bool // it's held like a tool; tools always are
	OffHand   bool // it can be put in the other hand

	// Tool makes it a tool. Level is what it's made of: block.WoodLevel to block.NetheriteLevel. Speed is how fast it
	// breaks blocks; 0 stands for the usual speed of the level.
	Tool  block.Tool
	Level int
	Speed float64
	// Damage is how much a hit hurts; two are one heart. A diamond sword has 8.
	Damage float64
	// Durability is how often a tool or armour can be used. With 0 it never breaks.
	Durability int
	// Enchantability is how good the enchantments from the table are: 10 for diamond, 22 for gold.
	Enchantability int

	Armor *Armor // to wear it
	Food  *Food  // to eat or drink it

	// Repair is the item that repairs it in an anvil. Two of the same can always be put together.
	Repair string

	Cooldown int64 // ticks to wait after using it
	Fuel     int   // ticks that it burns in a furnace

	// Components are more of the game's own item components, for what isn't possible here. They replace those with the
	// same name; "item_properties" is one of them.
	Components *nbt.Compound
}

// Armor makes a custom item something to wear.
type Armor struct {
	Slot   int // 0 head, 1 chest, 2 legs, 3 feet
	Points int // how much it protects: a diamond chestplate has 8
	// Worn is how it looks on the body: a PNG file like the game's textures/models/armor/diamond_1.png. Without it
	// nothing is seen on the player, unless a resource pack has an attachable for the item.
	Worn []byte
}

var customs struct {
	sync.Mutex
	list   map[string]*Custom
	errs   []error
	closed bool
}

// Register adds an item to the game and returns one of it. Do it in a variable of the plugin's package or in its init
// function: once the server has started it's too late. What is wrong with it is reported when the server starts.
func Register(c Custom) Stack {
	if err := Add(c); errors.Is(err, ErrClosed) {
		panic(fmt.Sprintf("item %s: %v, in a variable of the package or in func init", c.Name, err))
	} else if err != nil {
		customs.Lock()
		defer customs.Unlock()
		customs.errs = append(customs.errs, err)
	}
	return Stack{Name: c.Name, Count: 1}
}

// ErrClosed is returned if it's too late to add something.
var ErrClosed = errors.New("items must be registered before the server starts")

// Add is Register for those who want to deal with mistakes themselves. After an error the item doesn't exist.
func Add(c Custom) error {
	customs.Lock()
	defer customs.Unlock()
	if customs.closed {
		return ErrClosed
	}
	if err := check(&c); err != nil {
		return fmt.Errorf("item %s: %w", c.Name, err)
	}
	if customs.list == nil {
		customs.list = map[string]*Custom{}
	}
	customs.list[c.Name] = &c
	forget()
	return nil
}

var speeds = [...]float64{block.WoodLevel: 2, block.GoldLevel: 12, block.StoneLevel: 4, block.IronLevel: 6, block.DiamondLevel: 8, block.NetheriteLevel: 9}

func check(c *Custom) error {
	if err := block.CheckName(c.Name); err != nil {
		return err
	}
	_, isBlock := block.Lookup(c.Name)
	switch {
	case customs.list[c.Name] != nil || isBlock:
		return errors.New("there is an item with this name already")
	case c.Texture.Name == "" && len(c.Texture.Image) == 0:
		return errors.New("it has no texture")
	case !slices.Contains([]string{"", "construction", "nature", "equipment", "items"}, c.Category):
		return fmt.Errorf("there is no category %q", c.Category)
	case c.Max < 0 || c.Max > 64:
		return errors.New("not more than 64 fit in a slot")
	case c.Tool&(c.Tool-1) != 0:
		return errors.New("it can be only one kind of tool")
	case c.Level < 0 || c.Level >= len(speeds):
		return errors.New("there is no such level")
	case c.Durability < 0 || c.Durability > 32767:
		return errors.New("the durability must be from 0 to 32767")
	case c.Armor != nil && (c.Armor.Slot < 0 || c.Armor.Slot > 3):
		return errors.New("the slot of the armour must be from 0 (head) to 3 (feet)")
	}
	if c.Title == "" {
		c.Title = block.TitleOf(c.Name)
	}
	single := c.Tool != block.Hand || c.Armor != nil || c.Durability > 0
	if single && c.Max > 1 {
		return errors.New("tools, armour and other things that wear out don't stack")
	}
	if c.Max == 0 {
		c.Max = 64
		if single {
			c.Max = 1
		}
	}
	if c.Category == "" {
		c.Category = "items"
		if c.Tool != block.Hand || c.Armor != nil {
			c.Category = "equipment"
		}
	}
	if c.Tool != block.Hand {
		c.Held = true
		if c.Level == block.AnyLevel {
			c.Level = block.WoodLevel
		}
		if c.Speed <= 0 {
			c.Speed = speeds[c.Level]
		}
	}
	if c.Enchantability <= 0 {
		c.Enchantability = 10
	}
	if c.Food != nil {
		f := *c.Food
		if f.Ticks <= 0 {
			f.Ticks = 32
		}
		c.Food = &f
	}
	return nil
}

// Close ends the time in which items can be registered, and returns what was wrong with them.
func Close() error {
	customs.Lock()
	first := !customs.closed
	customs.closed = true
	customs.Unlock()
	if first { // now that all are known, look for names that don't exist
		need := func(owner, what, name string) {
			if _, ok := New(name, 1); !ok && name != "" {
				customs.errs = append(customs.errs, fmt.Errorf("%s: there is no item %q for its %s", owner, name, what))
			}
		}
		for _, t := range block.Customs() {
			for _, d := range t.Custom().Drops {
				need("block "+t.Name, "drops", d.Item)
			}
		}
		for _, c := range Customs() {
			need("item "+c.Name, "repair", c.Repair)
			if c.Food != nil {
				need("item "+c.Name, "food", c.Food.Leaves)
			}
		}
	}
	return errors.Join(customs.errs...)
}

// Customs lists the custom items by name. They must not be changed.
func Customs() (out []*Custom) {
	customs.Lock()
	defer customs.Unlock()
	for _, c := range customs.list {
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b *Custom) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Custom is what a custom item was registered with, or nil for others. It must not be changed.
func (s Stack) Custom() *Custom {
	if strings.HasPrefix(s.Name, "minecraft:") {
		return nil
	}
	return customs.list[s.Name] // it doesn't change any more once the server runs
}

// Vanilla is the item's name without "minecraft:", or nothing for custom items.
func (s Stack) Vanilla() string {
	n, ok := strings.CutPrefix(s.Name, "minecraft:")
	if !ok {
		return ""
	}
	return n
}

// ---- what is worked out from the lists of items

var (
	resets []func()
	_      = func() int { block.OnRegister(forget); return 0 }()
)

func forget() {
	loaded.Clear()
	for _, f := range resets {
		f()
	}
}

// again is like sync.OnceValue, but f is called once more if a custom block or item was registered since.
func again[T any](f func() T) func() T {
	once := sync.OnceValue(f)
	resets = append(resets, func() { once = sync.OnceValue(f) })
	return func() T { return once() }
}

// ---- what the client is told

// firstNumber is the number of the first custom item in the client. Those of the custom blocks come before.
const firstNumber = 20000

func (v *Version) addCustoms() {
	add := func(e Entry) {
		v.Entries = append(v.Entries, e)
		v.ids[e.Name], v.names[e.ID] = e.ID, e.Name
	}
	for i, d := range block.Describe(v.protocol) {
		add(Entry{Name: d.Name, ID: block.FirstNumber + i, Version: 2, Components: nbt.NewCompound()})
	}
	for i, c := range Customs() {
		id := firstNumber + i
		add(Entry{Name: c.Name, ID: id, ComponentBased: true, Version: 1, Components: c.components(v.protocol).SetInt("id", int64(id)).SetString("name", c.Name)})
	}
}

var categories = map[string]int64{"construction": 1, "nature": 2, "equipment": 3, "items": 4}

var enchantSlots = map[block.Tool]string{block.Sword: "sword", block.Shovel: "shovel", block.Pickaxe: "pickaxe", block.Axe: "axe", block.Hoe: "hoe", block.Shears: "shears"}

// diggable says what a kind of tool is good for, in the client's words.
var diggable = map[block.Tool]string{
	block.Pickaxe: "'minecraft:is_pickaxe_item_destructible', 'stone', 'metal', 'rail', 'mob_spawner', 'wood_pick_diggable', 'stone_pick_diggable', 'iron_pick_diggable', 'gold_pick_diggable', 'diamond_pick_diggable'",
	block.Axe:     "'minecraft:is_axe_item_destructible', 'wood', 'log', 'pumpkin'",
	block.Shovel:  "'minecraft:is_shovel_item_destructible', 'dirt', 'sand', 'gravel', 'snow', 'grass'",
	block.Hoe:     "'minecraft:is_hoe_item_destructible'",
}

func bit(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (c *Custom) components(protocol int32) *nbt.Compound {
	texture := c.Texture.Key(c.Name, "")
	props := nbt.NewCompound().
		SetTag("minecraft:icon", nbt.NewCompound().SetString("texture", texture).SetTag("textures", nbt.NewCompound().SetString("default", texture))).
		SetInt("max_stack_size", int64(c.Max)).SetByte("can_destroy_in_creative", bit(c.Tool != block.Sword)).
		SetByte("hand_equipped", bit(c.Held)).SetByte("allow_off_hand", bit(c.OffHand)).SetByte("foil", bit(c.Glint))
	if !c.NotInMenu {
		props.SetInt("creative_category", categories[c.Category]).SetString("creative_group", c.Group)
	}
	comp := nbt.NewCompound().SetTag("minecraft:display_name", nbt.NewCompound().SetString("value", c.Title))
	if c.Damage > 1 {
		props.SetInt("damage", int64(c.Damage)-1)
	}
	if c.Durability > 0 {
		comp.SetTag("minecraft:durability", nbt.NewCompound().SetInt("max_durability", int64(c.Durability)).
			SetTag("damage_chance", nbt.NewCompound().SetInt("min", 100).SetInt("max", 100)))
	}
	if tags := diggable[c.Tool]; tags != "" {
		comp.SetTag("minecraft:digger", nbt.NewCompound().SetByte("use_efficiency", 1).SetTag("destroy_speeds", nbt.NewList(
			nbt.NewCompound().SetTag("block", nbt.NewCompound().SetString("tags", "query.any_tag("+tags+")")).SetInt("speed", int64(c.Speed)))))
	}
	if slot := enchantSlots[c.Tool]; slot != "" {
		props.SetString("enchantable_slot", slot).SetInt("enchantable_value", int64(c.Enchantability))
	}
	if a := c.Armor; a != nil {
		comp.SetTag("minecraft:wearable", nbt.NewCompound().SetString("slot", [...]string{"slot.armor.head", "slot.armor.chest", "slot.armor.legs", "slot.armor.feet"}[a.Slot]).
			SetInt("protection", int64(a.Points)).SetByte("dispensable", 1))
		props.SetString("enchantable_slot", [...]string{"armor_head", "armor_torso", "armor_legs", "armor_feet"}[a.Slot]).SetInt("enchantable_value", int64(c.Enchantability))
	}
	if f := c.Food; f != nil {
		if !f.Drink {
			comp.SetTag("minecraft:food", nbt.NewCompound().SetByte("can_always_eat", bit(f.Always)).SetInt("nutrition", int64(f.Hunger)).
				SetFloat("saturation_modifier", 0.6).SetTag("using_converts_to", nbt.NewCompound().SetString("name", "")))
		}
		animation := int64(1)
		if f.Drink {
			animation = 2
		}
		props.SetInt("use_animation", animation).SetInt("use_duration", int64(f.Ticks))
		if protocol >= 630 { // 1.20.50
			comp.SetTag("minecraft:use_modifiers", nbt.NewCompound().SetFloat("movement_modifier", 0.35).SetFloat("use_duration", float64(f.Ticks)/20))
		}
	}
	if c.Cooldown > 0 {
		comp.SetTag("minecraft:cooldown", nbt.NewCompound().SetString("category", c.Name).SetFloat("duration", float64(c.Cooldown)/20))
	}
	if c.Components != nil {
		for _, k := range c.Components.Keys() {
			more, isMap := c.Components.Get(k).(*nbt.Compound)
			if k == "item_properties" && isMap {
				for _, p := range more.Keys() {
					props.SetTag(p, more.Get(p))
				}
				continue
			}
			comp.SetTag(k, c.Components.Get(k))
		}
	}
	return nbt.NewCompound().SetTag("components", comp.SetTag("item_properties", props))
}

// withCustoms adds the custom items and blocks to the creative menu: each in its group, or at the end of its category.
func withCustoms(menu []CreativeEntry) []CreativeEntry {
	add := func(s Stack, category, group string) {
		at, found := len(menu), false
		var g *CreativeGroup
		for i, e := range menu {
			if group != "" && e.Group != nil && e.Group.Name == group {
				at, found, g, category = i+1, true, e.Group, e.Category
			} else if !found && e.Category == category {
				at = i + 1
			}
		}
		menu = slices.Insert(menu, at, CreativeEntry{s, category, g})
	}
	for _, t := range block.Customs() {
		if c := t.Custom(); !c.NotInMenu {
			add(OfBlock(t.States[0], 1), c.Category, c.Group)
		}
	}
	for _, c := range Customs() {
		if !c.NotInMenu {
			add(Stack{Name: c.Name, Count: 1}, c.Category, c.Group)
		}
	}
	return menu
}

func customDrops(b block.ID, c *block.Custom, tool Stack) (out []Stack) {
	if c.NoDrops || !tool.CanHarvest(b) {
		return nil
	}
	if len(c.Drops) == 0 || tool.Enchantment(SilkTouch) > 0 {
		return []Stack{PickBlock(b, 1)}
	}
	fortune := tool.Enchantment(Fortune)
	for _, d := range c.Drops {
		low, high := d.Min, d.Max
		if low == 0 && high == 0 {
			low, high = 1, 1
		}
		if s, ok := New(d.Item, weighted(fortune, low, max(low, high))); ok && s.Count > 0 {
			out = append(out, s)
		}
	}
	return out
}
