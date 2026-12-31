package server

import (
	"slices"

	"corelight/item"
)

// Inventory is a row of slots with items: a player's pockets, their armour, a chest, ...
type Inventory struct {
	slots    []item.Stack
	accepts  func(slot int, s item.Stack) bool // what players may put in; nil for anything
	onChange []*func(slot int, before item.Stack)
}

// NewInventory makes an empty inventory.
func NewInventory(size int) *Inventory { return &Inventory{slots: make([]item.Stack, size)} }

func newArmor() *Inventory {
	inv := NewInventory(4)
	inv.accepts = func(slot int, s item.Stack) bool { at, ok := s.ArmorSlot(); return ok && at == slot }
	return inv
}

// OnChange calls f after every change of a slot, with what was in it before, until stop is called.
func (inv *Inventory) OnChange(f func(slot int, before item.Stack)) (stop func()) {
	inv.onChange = append(slices.Clip(inv.onChange), &f)
	return func() {
		inv.onChange = slices.DeleteFunc(slices.Clone(inv.onChange), func(o *func(int, item.Stack)) bool { return o == &f })
	}
}

// Size is the number of slots.
func (inv *Inventory) Size() int { return len(inv.slots) }

// Item returns what is in a slot. Slots that don't exist are empty.
func (inv *Inventory) Item(slot int) item.Stack {
	if slot < 0 || slot >= len(inv.slots) {
		return item.Stack{}
	}
	return inv.slots[slot]
}

// SetItem puts an item in a slot, in place of what was there.
func (inv *Inventory) SetItem(slot int, s item.Stack) {
	if slot < 0 || slot >= len(inv.slots) {
		return
	}
	if s.Empty() {
		s = item.Stack{}
	}
	before := inv.slots[slot]
	inv.slots[slot] = s
	for _, f := range inv.onChange {
		(*f)(slot, before)
	}
}

// Items returns a copy of all slots.
func (inv *Inventory) Items() []item.Stack { return slices.Clone(inv.slots) }

// Clear empties the inventory.
func (inv *Inventory) Clear() {
	for i, s := range inv.slots {
		if !s.Empty() {
			inv.SetItem(i, item.Stack{})
		}
	}
}

// FirstEmpty returns the first empty slot, or -1.
func (inv *Inventory) FirstEmpty() int { return slices.IndexFunc(inv.slots, item.Stack.Empty) }

// matches tells whether a slot has the wanted item. NBT only counts if the wanted item has some.
func matches(in, want item.Stack) bool {
	if in.Empty() || want.Name == "" {
		return false
	}
	if want.NBT.Len() == 0 {
		in.NBT = nil
	}
	return in.SameType(want.WithCount(1))
}

// First returns the first slot with the item, whatever the count, or -1.
func (inv *Inventory) First(want item.Stack) int {
	return slices.IndexFunc(inv.slots, func(s item.Stack) bool { return matches(s, want) })
}

// Count returns how many of the item there are in all slots together.
func (inv *Inventory) Count(want item.Stack) (n int) {
	for _, s := range inv.slots {
		if matches(s, want) {
			n += s.Count
		}
	}
	return n
}

// Contains tells whether there are at least as many of the item as in the stack.
func (inv *Inventory) Contains(s item.Stack) bool { return inv.Count(s) >= max(1, s.Count) }

// Room returns how many of the stack fit in.
func (inv *Inventory) Room(s item.Stack) int {
	room := 0
	for _, in := range inv.slots {
		if in.Empty() {
			room += s.MaxCount()
		} else if in.SameType(s) {
			room += max(0, s.MaxCount()-in.Count)
		}
	}
	return min(room, s.Count)
}

// Add puts items where they fit, first onto stacks of the same item. It returns what didn't fit.
func (inv *Inventory) Add(items ...item.Stack) (left []item.Stack) {
	for _, s := range items {
		for _, onto := range []bool{true, false} {
			for i, in := range inv.slots {
				if s.Empty() {
					break
				}
				if in.Empty() == onto || onto && !in.SameType(s) {
					continue
				}
				if n := min(s.Count, s.MaxCount()-in.Count); n > 0 {
					inv.SetItem(i, s.WithCount(in.Count+n))
					s.Count -= n
				}
			}
		}
		if !s.Empty() {
			left = append(left, s)
		}
	}
	return left
}

// Remove takes items out. It returns what wasn't there.
func (inv *Inventory) Remove(items ...item.Stack) (missing []item.Stack) {
	for _, want := range items {
		for i, in := range inv.slots {
			if want.Empty() {
				break
			}
			if matches(in, want) {
				n := min(in.Count, want.Count)
				inv.SetItem(i, in.WithCount(in.Count-n))
				want.Count -= n
			}
		}
		if !want.Empty() {
			missing = append(missing, want)
		}
	}
	return missing
}

// Swap exchanges two slots.
func (inv *Inventory) Swap(a, b int) {
	x, y := inv.Item(a), inv.Item(b)
	inv.SetItem(a, y)
	inv.SetItem(b, x)
}

// ---- the player's inventories

// Inventory is what the player carries. The first 9 of the 36 slots are the hotbar.
func (p *Player) Inventory() *Inventory { return p.inv }

// Armor is what the player wears: head, chest, legs, feet.
func (p *Player) Armor() *Inventory { return p.armor }

// OffHand has one slot, for the left hand.
func (p *Player) OffHand() *Inventory { return p.offHand }

// EnderChest is the player's own chest, the same in every ender chest.
func (p *Player) EnderChest() *Inventory { return p.enderChest }

// HeldSlot is the selected slot of the hotbar, 0 to 8.
func (p *Player) HeldSlot() int { return p.held }

// SetHeldSlot selects a slot of the hotbar.
func (p *Player) SetHeldSlot(slot int) {
	if slot >= 0 && slot < 9 && slot != p.held {
		p.held = slot
		p.view.sendHeld()
		p.broadcastHeld()
	}
}

// HeldItem is what the player has in the hand.
func (p *Player) HeldItem() item.Stack { return p.inv.Item(p.held) }

// SetHeldItem puts something in the player's hand.
func (p *Player) SetHeldItem(s item.Stack) { p.inv.SetItem(p.held, s) }

// Give puts items into the inventory; what doesn't fit falls to the ground.
func (p *Player) Give(items ...item.Stack) {
	for _, s := range p.inv.Add(items...) {
		p.throwAll(s)
	}
}

// throwAll drops any number of an item, in stacks of the normal size.
func (p *Player) throwAll(s item.Stack) {
	for !s.Empty() {
		n := min(s.Count, s.MaxCount())
		p.throw(s.WithCount(n))
		s.Count -= n
	}
}

func (p *Player) makeInventories() {
	p.inv, p.armor, p.offHand, p.enderChest = NewInventory(36), newArmor(), NewInventory(1), NewInventory(27)
	p.cursor, p.grid = NewInventory(1), NewInventory(4)
	p.view = newInventoryView(p)
	p.inv.OnChange(func(slot int, before item.Stack) {
		if slot == p.held && !before.Equal(p.inv.Item(slot)) {
			p.broadcastHeld()
		}
	})
	p.armor.OnChange(func(slot int, before item.Stack) {
		if !before.Equal(p.armor.Item(slot)) {
			p.broadcastArmor()
		}
	})
	p.offHand.OnChange(func(int, item.Stack) { p.broadcastOffHand() })
}

// emptyHands puts what is on the cursor, in the crafting grid and on a table back into the inventory.
func (p *Player) emptyHands() {
	own := []*Inventory{p.cursor, p.grid}
	if t := p.view.table; t != nil {
		own = append(own, t.Inventory)
	}
	for _, inv := range own {
		for i, s := range inv.Items() {
			if !s.Empty() {
				inv.SetItem(i, item.Stack{}) // first, or a crash in a plugin would double it
				p.Give(s)
			}
		}
	}
}

// selectSlot is SetHeldSlot by the player's own wish.
func (p *Player) selectSlot(slot int) bool {
	if slot < 0 || slot >= 9 {
		return false
	}
	if slot == p.held {
		return true
	}
	if emit(p, &PlayerItemHeldEvent{Player: p, Slot: slot, Item: p.inv.Item(slot)}).Cancelled() {
		return false
	}
	p.held = slot
	p.broadcastHeld()
	return true
}

// pickBlock is the middle mouse button: it takes the block that is looked at in the hand.
func (p *Player) pickBlock(s item.Stack) {
	slot := p.inv.First(s)
	if s.Empty() || slot < 0 && p.mode != Creative {
		return
	}
	if emit(p, &PlayerBlockPickEvent{Player: p, Item: s}).Cancelled() {
		return
	}
	if slot < 0 {
		if slot = p.inv.FirstEmpty(); slot < 0 {
			slot = p.held
		}
		p.inv.SetItem(slot, s)
	}
	if slot < 9 {
		p.SetHeldSlot(slot)
	} else {
		p.inv.Swap(p.held, slot)
	}
}

// useHeld is a right click into the air.
func (p *Player) useHeld() {
	if p.using && !drawn(p.usingItem) {
		p.finishUsing()
		return
	}
	if p.using && p.HeldItem().SameType(p.usingItem) {
		if p.usingItem.Name == "minecraft:crossbow" && p.now-p.usingSince >= chargeTicks(p.usingItem) {
			p.release()
		}
		return // still drawing the bow
	}
	s := p.HeldItem()
	if p.Cooldown(s.Name) > 0 {
		p.view.correctHand()
		return
	}
	if emit(p, &PlayerItemUseEvent{Player: p, Item: s}).Cancelled() {
		return
	}
	if c := s.Custom(); c != nil && c.Cooldown > 0 && c.Food == nil {
		p.SetCooldown(s.Name, c.Cooldown)
	}
	s = p.HeldItem() // a plugin may have changed it
	if p.closed.Load() || p.dead || p.mode == Spectator {
		return
	}
	if s.Name == "minecraft:wind_charge" {
		if _, ok := item.ForProtocol(int32(p.Protocol())).ToNetwork(s); !ok {
			return
		}
	}
	if s.Name == "minecraft:crossbow" && s.NBT.Has("chargedItem") {
		p.fireCrossbow(s)
		return
	}
	if s.Wearable() {
		slot, _ := s.ArmorSlot()
		old := p.armor.Item(slot)
		p.armor.SetItem(slot, s.WithCount(1))
		p.SetHeldItem(old)
		if s.Count > 1 {
			p.Give(s.WithCount(s.Count - 1))
		}
	}
	if p.useSmallItem() || p.openMap() || p.boost() || p.throwHeld() {
		return
	}
	p.startUsing()
}
