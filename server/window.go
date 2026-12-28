package server

import (
	"slices"

	"corelight/item"
	"corelight/protocol"
	"corelight/world"
)

// inventoryView keeps the inventories on the player's screen equal to those of the server.
//
// The client moves items at once and tells the server what it did. Every stack has a number, which both sides must
// agree on; a stack that a request of the client made is known by the (negative) number of that request until then.
// What the client foresaw correctly isn't sent again, everything else is.
type inventoryView struct {
	p       *Player
	tracked []*trackedInventory
	ready   bool // the client has the contents

	nextID   int64
	request  int64 // the client's request that is being carried out, or 0
	mining   int64 // the request that came with breaking a block, or 0
	sendAll  bool
	selected int // the hotbar slot the client has selected

	window     int64 // the last number given to a window
	windowOpen bool
	windowType int64
	closing    bool   // the server closed the window and the client hasn't confirmed it yet
	openLater  func() // the next window, which waits for that
	box        *openBox
	table      *openTable
	menu       *openMenu  // a chest menu, maybe before its window is open
	waiting    *ChestMenu // the one in openLater
	forms      []Form     // that wait for the window to close
	nextOffer  int64      // the last number given to an offer of an enchanting table
}

// openBox is a chest or the like that the player looks into.
type openBox struct {
	parts []*blockInventory
	views []*trackedInventory
}

type trackedInventory struct {
	*Inventory
	window    int64
	first     int64 // the number of its first slot, for the second half of a big chest
	stop      func()
	uiSlots   []int64 // the numbers of the slots, for those in the "UI" window
	info      []slotInfo
	predicted map[int]*protocol.ItemStack // what the client thinks to have
	pending   map[int]struct{}            // slots to send
}

type slotInfo struct{ id, request int64 }

func newInventoryView(p *Player) *inventoryView {
	v := &inventoryView{p: p, nextID: 1}
	v.track(p.inv, protocol.ContainerIds_INVENTORY)
	v.track(p.offHand, protocol.ContainerIds_OFFHAND)
	v.track(p.armor, protocol.ContainerIds_ARMOR)
	v.track(p.cursor, protocol.ContainerIds_UI, protocol.UIInventorySlotOffset_CURSOR)
	v.track(p.grid, protocol.ContainerIds_UI, 28, 29, 30, 31)
	return v
}

func (v *inventoryView) track(inv *Inventory, window int64, uiSlots ...int64) *trackedInventory {
	t := &trackedInventory{Inventory: inv, window: window, uiSlots: uiSlots, info: make([]slotInfo, inv.Size()),
		predicted: map[int]*protocol.ItemStack{}, pending: map[int]struct{}{}}
	v.tracked = append(v.tracked, t)
	t.stop = inv.OnChange(func(slot int, _ item.Stack) { v.changed(t, slot) })
	return t
}

func (v *inventoryView) untrack(t *trackedInventory) {
	t.stop()
	v.tracked = slices.DeleteFunc(slices.Clone(v.tracked), func(o *trackedInventory) bool { return o == t })
}

func (v *inventoryView) of(inv *Inventory) *trackedInventory {
	for _, t := range v.tracked {
		if t.Inventory == inv {
			return t
		}
	}
	return nil
}

// locate finds the slot with a number in one of the client's windows.
func (v *inventoryView) locate(window, slot int64) (*trackedInventory, int, bool) {
	for _, t := range v.tracked {
		if t.window != window {
			continue
		}
		if t.uiSlots == nil {
			if slot >= t.first && slot < t.first+int64(t.Size()) {
				return t, int(slot - t.first), true
			}
			continue
		}
		for i, n := range t.uiSlots {
			if n == slot {
				return t, i, true
			}
		}
	}
	return nil, 0, false
}

// locateUI is locate for the names of containers that requests use.
func (v *inventoryView) locateUI(container, slot int64) (*trackedInventory, int, bool) {
	switch container {
	case protocol.ContainerUIIds_ARMOR:
		return v.locate(protocol.ContainerIds_ARMOR, slot)
	case protocol.ContainerUIIds_HOTBAR, protocol.ContainerUIIds_INVENTORY, protocol.ContainerUIIds_COMBINED_HOTBAR_AND_INVENTORY:
		return v.locate(protocol.ContainerIds_INVENTORY, slot)
	case protocol.ContainerUIIds_OFFHAND:
		return v.locate(protocol.ContainerIds_OFFHAND, 0) // the client sends a wrong slot
	case protocol.ContainerUIIds_CURSOR, protocol.ContainerUIIds_CRAFTING_INPUT, protocol.ContainerUIIds_ANVIL_INPUT, protocol.ContainerUIIds_ANVIL_MATERIAL,
		protocol.ContainerUIIds_CARTOGRAPHY_INPUT, protocol.ContainerUIIds_CARTOGRAPHY_ADDITIONAL, protocol.ContainerUIIds_ENCHANTING_INPUT,
		protocol.ContainerUIIds_ENCHANTING_MATERIAL, protocol.ContainerUIIds_GRINDSTONE_INPUT, protocol.ContainerUIIds_GRINDSTONE_ADDITIONAL,
		protocol.ContainerUIIds_LOOM_INPUT, protocol.ContainerUIIds_LOOM_DYE, protocol.ContainerUIIds_LOOM_MATERIAL, protocol.ContainerUIIds_SMITHING_TABLE_INPUT,
		protocol.ContainerUIIds_SMITHING_TABLE_MATERIAL, protocol.ContainerUIIds_SMITHING_TABLE_TEMPLATE, protocol.ContainerUIIds_STONECUTTER_INPUT,
		protocol.ContainerUIIds_BEACON_PAYMENT:
		return v.locate(protocol.ContainerIds_UI, slot)
	case protocol.ContainerUIIds_LEVEL_ENTITY, protocol.ContainerUIIds_BARREL, protocol.ContainerUIIds_SHULKER_BOX, protocol.ContainerUIIds_FURNACE_INGREDIENT,
		protocol.ContainerUIIds_FURNACE_FUEL, protocol.ContainerUIIds_FURNACE_RESULT, protocol.ContainerUIIds_BLAST_FURNACE_INGREDIENT,
		protocol.ContainerUIIds_SMOKER_INGREDIENT, protocol.ContainerUIIds_BREWING_STAND_INPUT, protocol.ContainerUIIds_BREWING_STAND_RESULT,
		protocol.ContainerUIIds_BREWING_STAND_FUEL:
		if (v.box != nil || v.menu != nil) && v.windowOpen {
			return v.locate(v.window, slot)
		}
	}
	return nil, 0, false
}

func (v *inventoryView) network(s item.Stack) *protocol.ItemStack {
	return networkItem(v.p.Protocol(), s)
}

// renew gives the stack in a slot a new number.
func (v *inventoryView) renew(t *trackedInventory, slot int, request int64) {
	t.info[slot] = slotInfo{request: request}
	if !t.Item(slot).Empty() {
		t.info[slot].id = v.nextID
		v.nextID++
	}
}

func (v *inventoryView) changed(t *trackedInventory, slot int) {
	if !v.ready {
		return // everything is sent when the client is ready for it
	}
	if want, ok := t.predicted[slot]; ok && sameNetworkItem(v.p.Protocol(), v.network(t.Item(slot)), want) {
		v.renew(t, slot, v.request)
	} else {
		v.renew(t, slot, 0)
		t.pending[slot] = struct{}{}
	}
	delete(t.predicted, slot)
}

// settle marks what the client thinks has changed but hasn't.
func (v *inventoryView) settle() {
	for _, t := range v.tracked {
		for slot := range t.predicted {
			t.pending[slot] = struct{}{}
		}
		clear(t.predicted)
	}
}

// flush sends what the client doesn't know yet. It's called every tick.
func (v *inventoryView) flush() {
	if !v.ready {
		return
	}
	if v.sendAll {
		v.sync()
		return
	}
	for _, t := range v.tracked {
		for slot := range t.pending {
			w := protocol.NewItemStackWrapper(t.info[slot].id, v.network(t.Item(slot)), 0)
			if t.window == protocol.ContainerIds_OFFHAND { // the client sometimes ignores single slots there
				v.sendContents(t.window, []*protocol.ItemStackWrapper{w})
			} else {
				v.sendSlot(t, slot, w)
			}
		}
		clear(t.pending)
	}
}

// sync sends all inventories.
func (v *inventoryView) sync() {
	v.ready, v.sendAll = true, false
	v.syncThese(v.tracked)
}

func (v *inventoryView) syncThese(list []*trackedInventory) {
	var parts []*protocol.ItemStackWrapper
	for i, t := range list {
		clear(t.predicted)
		clear(t.pending)
		var all []*protocol.ItemStackWrapper
		for slot, s := range t.Items() {
			v.renew(t, slot, 0)
			w := protocol.NewItemStackWrapper(t.info[slot].id, v.network(s), 0)
			if t.uiSlots != nil {
				v.sendSlot(t, slot, w)
			}
			all = append(all, w)
		}
		if t.uiSlots != nil {
			continue
		}
		parts = append(parts, all...)
		if i+1 < len(list) && list[i+1].window == t.window { // the other half of a big chest
			continue
		}
		v.sendContents(t.window, parts)
		parts = nil
	}
}

func emptyWrapper() *protocol.ItemStackWrapper {
	return protocol.NewItemStackWrapper(0, protocol.ItemStack_Null(), 0)
}

func (v *inventoryView) sendSlot(t *trackedInventory, slot int, w *protocol.ItemStackWrapper) {
	n := t.first + int64(slot)
	if t.uiSlots != nil {
		n = t.uiSlots[slot]
	}
	var name *protocol.FullContainerName
	if v.p.Protocol() < protocol.PROTOCOL_1_26_20 {
		name = protocol.NewFullContainerName(v.window, nil)
	}
	if w.StackId != 0 {
		// The client may ignore a new number for an equal item, so the slot is emptied first.
		v.p.Send(protocol.InventorySlotPacket_Create(t.window, n, name, 0, nil, emptyWrapper()))
	}
	v.p.Send(protocol.InventorySlotPacket_Create(t.window, n, name, 0, nil, w))
}

func (v *inventoryView) sendContents(window int64, items []*protocol.ItemStackWrapper) {
	name := protocol.NewFullContainerName(0, nil)
	if v.p.Protocol() < protocol.PROTOCOL_1_26_20 {
		name = protocol.NewFullContainerName(v.window, nil)
	}
	empty := make([]*protocol.ItemStackWrapper, len(items))
	for i := range empty {
		empty[i] = emptyWrapper()
	}
	v.p.Send(protocol.InventoryContentPacket_Create(window, empty, name, 0, emptyWrapper()))
	v.p.Send(protocol.InventoryContentPacket_Create(window, items, name, 0, emptyWrapper()))
}

// sendHeld selects the right slot of the hotbar on the client.
func (v *inventoryView) sendHeld() {
	held := v.p.held
	if !v.ready || held == v.selected {
		return
	}
	v.selected = held
	w := protocol.NewItemStackWrapper(v.of(v.p.inv).info[held].id, v.network(v.p.HeldItem()), 0)
	v.p.Send(protocol.MobEquipmentPacket_Create(v.p.id, w, int64(held), int64(held), protocol.ContainerIds_INVENTORY))
}

// ---- windows

// open shows a window as soon as the client is done with the last one. show sends it.
func (v *inventoryView) open(show func()) {
	v.close()
	v.dropMenu()   // a plugin may have opened one when the last was closed; what is wanted now comes first
	if v.closing { // the client gets confused if the next window comes before it has confirmed this
		v.openLater = show
		return
	}
	show()
}

func (v *inventoryView) nextWindow(kind int64) {
	v.window = max(protocol.ContainerIds_FIRST, (v.window+1)%protocol.ContainerIds_LAST)
	v.windowOpen, v.windowType = true, kind
}

// openMain answers the inventory key.
func (v *inventoryView) openMain() {
	v.open(func() {
		v.nextWindow(protocol.WindowTypes_INVENTORY)
		v.p.Send(protocol.ContainerOpenPacket_EntityInv(v.window, protocol.WindowTypes_INVENTORY, v.p.id))
	})
}

// openBlock shows what is in a block, or in the two halves of a big chest.
func (v *inventoryView) openBlock(kind int64, at world.BlockPos, parts []*blockInventory) {
	v.open(func() {
		for _, b := range parts {
			if b.closed {
				return
			}
		}
		v.nextWindow(kind)
		v.box = &openBox{parts: parts}
		first := int64(0)
		for _, b := range parts {
			t := v.track(b.Inventory, v.window)
			t.first = first
			first += int64(b.Size())
			v.box.views = append(v.box.views, t)
		}
		v.p.Send(protocol.ContainerOpenPacket_BlockInv(v.window, kind, netPos(at)))
		v.syncThese(v.box.views)
		for _, b := range parts {
			b.look(v.p, true)
			if b.machine != nil {
				b.show(v.p, [3]int64{-1, -1, -1})
			}
		}
	})
}

// forgetBox ends looking into a chest or a menu, or working at a table.
func (v *inventoryView) forgetBox() {
	v.forgetMenu()
	v.forgetTable()
	b := v.box
	if b == nil {
		return
	}
	v.box = nil
	for _, t := range b.views {
		v.untrack(t)
	}
	for _, part := range b.parts {
		part.look(v.p, false)
	}
	Call(v.p.s, &InventoryCloseEvent{Player: v.p, World: b.parts[0].w, Pos: b.parts[0].pos, Inventory: b.parts[0].Inventory})
}

func (v *inventoryView) setClosing(on bool) {
	v.closing = on
	v.p.closing.Store(on)
}

// close closes the open window, if there is one.
func (v *inventoryView) close() {
	v.openLater = nil
	if !v.windowOpen {
		v.forgetMenu() // its window may still have to open
		return
	}
	v.windowOpen = false
	v.setClosing(true)
	v.p.Send(protocol.ContainerClosePacket_Create(v.window, v.windowType, true))
	v.forgetBox()
	v.p.emptyHands()
}

func (v *inventoryView) clientClosed(id int64) {
	refused := id == protocol.ContainerIds_NONE || id == 0xff // it couldn't show the window
	if refused {
		id = v.window
	}
	kind := protocol.WindowTypes_INVENTORY
	if id == v.window {
		kind = v.windowType
	}
	if id == v.window && v.windowOpen {
		v.windowOpen = false
		if refused && v.retryMenu() {
			v.p.Send(protocol.ContainerClosePacket_Create(id&0xff, kind, false))
			return
		}
		v.forgetBox()
		v.p.emptyHands()
	}
	v.p.Send(protocol.ContainerClosePacket_Create(id&0xff, kind, false)) // it always waits for this
	if v.closing && id == v.window {
		v.setClosing(false)
		if show := v.openLater; show != nil {
			v.openLater, v.waiting = nil, nil
			show()
		}
		forms := v.forms
		v.forms = nil
		for _, f := range forms {
			v.p.SendForm(f)
		}
	}
}

// watchBox closes a chest or a table that the player has gone away from. Tables are also closed when they're gone.
func (v *inventoryView) watchBox() {
	if t := v.table; t != nil {
		if v.p.loc.World != t.w || Distance(v.p.loc.Pos, middle(t.pos)) > 16 {
			v.close()
		} else if k, _ := tableOf(t.w.Block(t.pos)); k.station != t.station {
			v.close()
		}
	}
	if v.box == nil {
		return
	}
	b := v.box.parts[0]
	if v.p.loc.World != b.w || Distance(v.p.loc.Pos, middle(b.pos)) > 16 {
		v.close()
	}
}
