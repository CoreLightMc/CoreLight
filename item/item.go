// Package item holds item stacks and translates them for each version of the client.
package item

import (
	"errors"
	"fmt"
	"strings"

	"corelight/block"
	"corelight/gamedata"

	bedrockdata "github.com/CoreLightMc/BedrockData"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// Stack is a number of the same item. The zero value is an empty slot.
// Stacks are values: changing a copy doesn't change the original, and the With methods copy the NBT.
type Stack struct {
	Name  string
	Meta  int // damage of tools, colour of old items, ...
	Count int
	// Block is the state placed by a block item. It only counts if IsBlock is set.
	Block   block.ID
	IsBlock bool
	// NBT holds the item's extra data (custom name, lore, enchantments, plugin tags). Don't change it in place.
	NBT *nbt.Compound
}

var blockItems = again(func() *blockMap { return loadBlockMap(bedrockdata.Latest().BlockItems()) })

// blockMap links blocks to the items they drop as, for one version.
type blockMap struct{ toItem, toBlock map[string]string }

func loadBlockMap(file string) *blockMap {
	m := &blockMap{toBlock: map[string]string{}}
	gamedata.JSON(file, &m.toItem)
	for b, i := range m.toItem {
		// Several blocks can share an item (such as a lit and an unlit lamp): prefer the one with its name.
		if old, ok := m.toBlock[i]; !ok || b == i || (old != i && b < old) {
			m.toBlock[i] = b
		}
	}
	for _, t := range block.Customs() {
		m.toItem[t.Name], m.toBlock[t.Name] = t.Name, t.Name
	}
	return m
}

// New makes a stack of an item by name; "minecraft:" may be left out. Block items get their block.
// ok is false if the newest version has no such item.
func New(name string, count int) (s Stack, ok bool) {
	name = strings.ToLower(name)
	if !strings.Contains(name, ":") {
		name = "minecraft:" + name
	}
	s = Stack{Name: name, Count: count}
	s.addBlock()
	_, known := latest().ids[name]
	return s, known
}

// Must is New for names that are known to exist.
func Must(name string, count int) Stack {
	s, ok := New(name, count)
	if !ok {
		panic("unknown item " + name)
	}
	return s
}

// OfBlock makes a stack of a block as an item, or an empty one for blocks without an item (such as air).
func OfBlock(id block.ID, count int) Stack {
	if id == block.Air() {
		return Stack{}
	}
	name, ok := blockItems().toItem[id.Name()]
	if !ok { // doors and hanging signs: a plain item with the block's name
		s, _ := New(id.Name(), count)
		return s
	}
	s := Stack{Name: name, Count: count, Block: id, IsBlock: true}
	s.standard()
	return s
}

// standard gives a block item the usual state of its block. How a block stood (its direction, an open door, ...)
// isn't kept in the item, or else equal items wouldn't go together.
func (s *Stack) standard() {
	std := Stack{Name: s.Name}
	if std.addBlock(); std.IsBlock && s.IsBlock && std.Block.Name() == s.Block.Name() {
		s.Block = std.Block
	}
}

func (s *Stack) addBlock() {
	if b, ok := blockItems().toBlock[s.Name]; ok {
		if id, ok := itemStates()[s.Name]; ok {
			s.Block, s.IsBlock = id, true
			return
		}
		if t, ok := block.Lookup(b); ok {
			s.Block, s.IsBlock = t.States[0], true
			p := block.ForProtocol(block.LatestProtocol)
			if net, ok := p.FromMeta(b, 0); ok {
				s.Block, _ = p.Server(net)
			}
		}
	}
}

// Empty reports whether there's nothing in the stack.
func (s Stack) Empty() bool { return s.Count <= 0 || s.Name == "" || s.Name == "minecraft:air" }

// WithCount returns the stack with another count.
func (s Stack) WithCount(n int) Stack { s.Count = n; return s }

// SameType reports whether two stacks can be put together: the same item, block and NBT.
func (s Stack) SameType(o Stack) bool {
	if s.Empty() || o.Empty() {
		return s.Empty() == o.Empty()
	}
	return s.Name == o.Name && s.Meta == o.Meta && s.IsBlock == o.IsBlock && (!s.IsBlock || s.Block == o.Block) && sameNBT(s.NBT, o.NBT)
}

// Equal reports whether two stacks are the same, including the count.
func (s Stack) Equal(o Stack) bool { return s.SameType(o) && (s.Empty() || s.Count == o.Count) }

func sameNBT(a, b *nbt.Compound) bool {
	if a.Len() == 0 || b.Len() == 0 {
		return a.Len() == b.Len()
	}
	return a.Equals(b)
}

func (s Stack) String() string {
	if s.Empty() {
		return "empty"
	}
	return fmt.Sprintf("%d x %s:%d", s.Count, s.Name, s.Meta)
}

// edit returns the stack with its own copy of the NBT to change.
func (s Stack) edit(f func(tag *nbt.Compound)) Stack {
	if s.NBT == nil {
		s.NBT = nbt.NewCompound()
	} else {
		s.NBT = s.NBT.Clone()
	}
	f(s.NBT)
	if s.NBT.Len() == 0 {
		s.NBT = nil
	}
	return s
}

func (s Stack) editDisplay(f func(display *nbt.Compound)) Stack {
	return s.edit(func(t *nbt.Compound) {
		d := t.GetCompoundTag("display")
		if d == nil {
			d = nbt.NewCompound()
		}
		if f(d); d.Len() == 0 {
			t.Remove("display")
		} else {
			t.SetTag("display", d)
		}
	})
}

// CustomName is the name given to the item, or "".
func (s Stack) CustomName() string { return s.NBT.GetCompoundTag("display").GetString("Name") }

// WithCustomName names the item; "" takes the name away.
func (s Stack) WithCustomName(name string) Stack {
	return s.editDisplay(func(d *nbt.Compound) {
		if d.Remove("Name"); name != "" {
			d.SetString("Name", name)
		}
	})
}

// Lore is the text below the item's name.
func (s Stack) Lore() []string {
	l := s.NBT.GetCompoundTag("display").GetListTag("Lore")
	if l == nil {
		return nil
	}
	var out []string
	for _, v := range l.Values {
		if t, ok := v.(nbt.String); ok {
			out = append(out, string(t))
		}
	}
	return out
}

// WithLore sets the text below the item's name.
func (s Stack) WithLore(lines ...string) Stack {
	return s.editDisplay(func(d *nbt.Compound) {
		d.Remove("Lore")
		if len(lines) > 0 {
			l := nbt.NewList()
			for _, t := range lines {
				l.Append(nbt.String(t))
			}
			d.SetTag("Lore", l)
		}
	})
}

// Enchantment returns the level of an enchantment (by numeric ID), or 0.
func (s Stack) Enchantment(id int) int {
	if l := s.NBT.GetListTag("ench"); l != nil {
		for _, v := range l.Values {
			if e, ok := v.(*nbt.Compound); ok && int(e.GetShort("id")) == id {
				return int(e.GetShort("lvl"))
			}
		}
	}
	return 0
}

// WithEnchantment sets the level of an enchantment (by numeric ID); level 0 takes it away.
func (s Stack) WithEnchantment(id, level int) Stack {
	return s.edit(func(t *nbt.Compound) {
		l := nbt.NewList()
		if old := t.GetListTag("ench"); old != nil {
			for _, v := range old.Values {
				if e, ok := v.(*nbt.Compound); ok && int(e.GetShort("id")) != id {
					l.Append(e)
				}
			}
		}
		if level > 0 {
			l.Append(nbt.NewCompound().SetShort("id", int64(id)).SetShort("lvl", int64(level)))
		}
		if t.Remove("ench"); l.Len() > 0 {
			t.SetTag("ench", l)
		}
	})
}

// WithTag sets any NBT tag, for plugins to mark their items; nil takes the tag away.
func (s Stack) WithTag(name string, v nbt.Tag) Stack {
	return s.edit(func(t *nbt.Compound) {
		if v == nil {
			t.Remove(name)
		} else {
			t.SetTag(name, v)
		}
	})
}

// Save writes the stack the way Bedrock worlds and NetherGames' player data store it. slot is left out if negative.
func (s Stack) Save(slot int) *nbt.Compound {
	c := nbt.NewCompound().SetString("Name", s.Name).SetShort("Damage", int64(s.Meta)).SetByte("Count", int64(int8(s.Count)))
	if s.IsBlock {
		c.SetTag("Block", s.Block.Data().NBT())
	}
	if s.NBT.Len() > 0 {
		c.SetTag("tag", s.NBT.Clone())
	}
	if slot >= 0 {
		c.SetByte("Slot", int64(int8(slot)))
	}
	if s.Count > 255 { // only plugins make such stacks
		c.SetInt(bigCount, int64(s.Count))
	}
	return c
}

// bigCount is the size of a stack that is too big for the format of the game.
const bigCount = "CoreLightCount"

// ErrBadItem is returned for NBT that isn't an item.
var ErrBadItem = errors.New("invalid item NBT")

// Load reads a stack saved by the game or an imported world. slot is -1 if there's none.
func Load(c *nbt.Compound) (s Stack, slot int, err error) {
	slot = -1
	if v, ok := c.Get("Slot").(nbt.Byte); ok {
		slot = int(uint8(v))
	}
	name := ""
	if v, ok := c.Get("Name").(nbt.String); ok {
		name = string(v)
	} else if v, ok := c.Get("id").(nbt.Short); ok {
		if v == 0 {
			return Stack{}, slot, nil
		}
		if name, ok = legacyNames()[int(v)]; !ok {
			return Stack{}, slot, fmt.Errorf("%w: unknown item number %d", ErrBadItem, v)
		}
	} else if v, ok := c.Get("id").(nbt.String); ok {
		name = string(v)
	}
	if name == "" {
		return Stack{}, slot, ErrBadItem
	}
	s, err = fromSaved(name, int(c.GetShort("Damage")), c.GetCompoundTag("Block"))
	s.Count = int(uint8(c.GetByte("Count")))
	if n := c.GetInt(bigCount); n > 255 {
		s.Count = int(n)
	}
	if t := c.GetCompoundTag("tag"); t.Len() > 0 {
		s.NBT = t.Clone()
	}
	if s.Empty() {
		s = Stack{}
	}
	return s, slot, err
}

// FromLegacy makes an item from the name (or number, with FromLegacyID) and meta plugins used to write in configs.
func FromLegacy(name string, meta, count int) (Stack, error) {
	if !strings.Contains(name, ":") {
		name = "minecraft:" + name
	}
	s, err := fromSaved(name, meta, nil)
	s.Count = count
	return s, err
}

// FromLegacyID makes an item from an old numeric ID and meta value.
func FromLegacyID(id, meta, count int) (Stack, error) {
	name, ok := legacyNames()[id]
	if !ok {
		return Stack{}, fmt.Errorf("%w: unknown item number %d", ErrBadItem, id)
	}
	return FromLegacy(name, meta, count)
}

func fromSaved(name string, meta int, blockTag *nbt.Compound) (Stack, error) {
	var s Stack
	var err error
	if blockTag != nil {
		if s.Block, err = block.FromNBT(blockTag); err != nil {
			return Stack{}, err
		}
		s.IsBlock = true
	} else if b, ok := r12Blocks()[name]; ok { // an old block item: name and meta say which block it is
		if d, ok := block.FromLegacyName(b, meta); ok {
			s.Block, s.IsBlock = block.FromData(d)
		}
	}
	s.Name, s.Meta = Upgrade(name, meta)
	if s.IsBlock {
		s.standard()
	} else {
		s.addBlock()
	}
	return s, nil
}
