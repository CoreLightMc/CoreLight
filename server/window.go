package server

import (
	"apex/item"
	"apex/protocol"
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
	sendAll  bool
	selected int // the hotbar slot the client has selected

	window     int64 // the last number given to a window
	windowOpen bool
	closing    bool // the server closed the window and the client hasn't confirmed it yet
	openLater  bool
}

type trackedInventory struct {
	*Inventory
	window    int64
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

func (v *inventoryView) track(inv *Inventory, window int64, uiSlots ...int64) {
	t := &trackedInventory{Inventory: inv, window: window, uiSlots: uiSlots, info: make([]slotInfo, inv.Size()),
		predicted: map[int]*protocol.ItemStack{}, pending: map[int]struct{}{}}
	v.tracked = append(v.tracked, t)
	inv.OnChange(func(slot int, _ item.Stack) { v.changed(t, slot) })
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
			return t, int(slot), slot >= 0 && slot < int64(t.Size())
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
	case protocol.ContainerUIIds_CURSOR, protocol.ContainerUIIds_CRAFTING_INPUT:
		return v.locate(protocol.ContainerIds_UI, slot)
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
	for _, t := range v.tracked {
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
		if t.uiSlots == nil {
			v.sendContents(t.window, all)
		}
	}
}

func emptyWrapper() *protocol.ItemStackWrapper {
	return protocol.NewItemStackWrapper(0, protocol.ItemStack_Null(), 0)
}

func (v *inventoryView) sendSlot(t *trackedInventory, slot int, w *protocol.ItemStackWrapper) {
	n := int64(slot)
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

// openMain answers the inventory key.
func (v *inventoryView) openMain() {
	if v.windowOpen {
		v.windowOpen, v.closing = false, true
		v.p.Send(protocol.ContainerClosePacket_Create(v.window, protocol.WindowTypes_INVENTORY, true))
	}
	if v.closing { // the client gets confused if the next window comes before it has confirmed this
		v.openLater = true
		return
	}
	v.window = max(protocol.ContainerIds_FIRST, (v.window+1)%protocol.ContainerIds_LAST)
	v.windowOpen = true
	v.p.Send(protocol.ContainerOpenPacket_EntityInv(v.window, protocol.WindowTypes_INVENTORY, v.p.id))
}

func (v *inventoryView) clientClosed(id int64) {
	if id == protocol.ContainerIds_NONE || id == 0xff { // it couldn't show the window
		id = v.window
	}
	if id == v.window && v.windowOpen {
		v.windowOpen = false
		v.p.emptyHands()
	}
	v.p.Send(protocol.ContainerClosePacket_Create(id&0xff, protocol.WindowTypes_INVENTORY, false)) // it always waits for this
	if v.closing && id == v.window {
		v.closing = false
		if v.openLater {
			v.openLater = false
			v.openMain()
		}
	}
}
