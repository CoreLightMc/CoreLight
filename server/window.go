package server

import (
	"slices"

	"corelight/item"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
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
	predicted map[int]*types.ItemStack // what the client thinks to have
	pending   map[int]struct{}         // slots to send
	placing   bool                     // the next change consumes one placed block
}

type slotInfo struct {
	id, request int64
	sent        bool // the client already has this ID
}

func newInventoryView(p *Player) *inventoryView {
	v := &inventoryView{p: p, nextID: 1}
	v.track(p.inv, types.ContainerIds_INVENTORY)
	v.track(p.offHand, types.ContainerIds_OFFHAND)
	v.track(p.armor, types.ContainerIds_ARMOR)
	v.track(p.cursor, types.ContainerIds_UI, types.UIInventorySlotOffset_CURSOR)
	v.track(p.grid, types.ContainerIds_UI, 28, 29, 30, 31)
	return v
}

func (v *inventoryView) track(inv *Inventory, window int64, uiSlots ...int64) *trackedInventory {
	t := &trackedInventory{Inventory: inv, window: window, uiSlots: uiSlots, info: make([]slotInfo, inv.Size()),
		predicted: map[int]*types.ItemStack{}, pending: map[int]struct{}{}}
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
	case types.ContainerUIIds_ARMOR:
		return v.locate(types.ContainerIds_ARMOR, slot)
	case types.ContainerUIIds_HOTBAR, types.ContainerUIIds_INVENTORY, types.ContainerUIIds_COMBINED_HOTBAR_AND_INVENTORY:
		return v.locate(types.ContainerIds_INVENTORY, slot)
	case types.ContainerUIIds_OFFHAND:
		return v.locate(types.ContainerIds_OFFHAND, 0) // the client sends a wrong slot
	case types.ContainerUIIds_CURSOR, types.ContainerUIIds_CRAFTING_INPUT, types.ContainerUIIds_ANVIL_INPUT, types.ContainerUIIds_ANVIL_MATERIAL,
		types.ContainerUIIds_CARTOGRAPHY_INPUT, types.ContainerUIIds_CARTOGRAPHY_ADDITIONAL, types.ContainerUIIds_ENCHANTING_INPUT,
		types.ContainerUIIds_ENCHANTING_MATERIAL, types.ContainerUIIds_GRINDSTONE_INPUT, types.ContainerUIIds_GRINDSTONE_ADDITIONAL,
		types.ContainerUIIds_LOOM_INPUT, types.ContainerUIIds_LOOM_DYE, types.ContainerUIIds_LOOM_MATERIAL, types.ContainerUIIds_SMITHING_TABLE_INPUT,
		types.ContainerUIIds_SMITHING_TABLE_MATERIAL, types.ContainerUIIds_SMITHING_TABLE_TEMPLATE, types.ContainerUIIds_STONECUTTER_INPUT,
		types.ContainerUIIds_BEACON_PAYMENT:
		return v.locate(types.ContainerIds_UI, slot)
	case types.ContainerUIIds_LEVEL_ENTITY, types.ContainerUIIds_BARREL, types.ContainerUIIds_SHULKER_BOX, types.ContainerUIIds_FURNACE_INGREDIENT,
		types.ContainerUIIds_FURNACE_FUEL, types.ContainerUIIds_FURNACE_RESULT, types.ContainerUIIds_BLAST_FURNACE_INGREDIENT,
		types.ContainerUIIds_SMOKER_INGREDIENT, types.ContainerUIIds_BREWING_STAND_INPUT, types.ContainerUIIds_BREWING_STAND_RESULT,
		types.ContainerUIIds_BREWING_STAND_FUEL:
		if (v.box != nil || v.menu != nil) && v.windowOpen {
			return v.locate(v.window, slot)
		}
	}
	return nil, 0, false
}

func (v *inventoryView) network(s item.Stack) *types.ItemStack {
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

// consumeBlock confirms a count change in the existing stack. Newer clients
// may predict placement without listing an inventory action.
func (v *inventoryView) consumeBlock(held item.Stack, d *types.UseItemTransactionData) {
	p, next := v.p, held.WithCount(held.Count-1)
	t, slot := v.of(p.inv), p.held
	want, explicit := t.predicted[slot]
	predicted := false
	if explicit {
		predicted = want != nil && sameNetworkItem(p.Protocol(), v.network(next), want)
	} else if h := d.ItemInHand; d.ClientInteractPrediction == types.PredictedResult_SUCCESS && h != nil && h.ItemStack != nil {
		predicted = sameNetworkItem(p.Protocol(), v.network(held), h.ItemStack)
	}
	if !predicted {
		v.correctHand()
	}
	t.placing = true
	p.SetHeldItem(next)
}

func (v *inventoryView) changed(t *trackedInventory, slot int) {
	if t.placing {
		t.placing = false
		delete(t.predicted, slot)
		if t.Item(slot).Empty() {
			t.info[slot] = slotInfo{}
		} else {
			t.info[slot].request = v.request
		}
		return
	}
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

// correct queues the final contents without changing an unchanged stack's ID.
// An item use may be predicted even when the client lists no inventory actions.
func (v *inventoryView) correct(inv *Inventory, slot int) {
	v.of(inv).pending[slot] = struct{}{}
}

func (v *inventoryView) correctHand() {
	v.correct(v.p.inv, v.p.held)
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
			w := types.NewItemStackWrapper(t.info[slot].id, v.network(t.Item(slot)), 0)
			if t.window == types.ContainerIds_OFFHAND { // the client sometimes ignores single slots there
				v.sendContents(t.window, []*types.ItemStackWrapper{w})
			} else {
				v.sendSlot(t, slot, w)
			}
			t.info[slot].sent = true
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
	var parts []*types.ItemStackWrapper
	for i, t := range list {
		clear(t.predicted)
		clear(t.pending)
		var all []*types.ItemStackWrapper
		for slot, s := range t.Items() {
			v.renew(t, slot, 0)
			w := types.NewItemStackWrapper(t.info[slot].id, v.network(s), 0)
			if t.uiSlots != nil {
				v.sendSlot(t, slot, w)
			}
			t.info[slot].sent = true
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

func emptyWrapper() *types.ItemStackWrapper {
	return types.NewItemStackWrapper(0, types.ItemStack_Null(), 0)
}

func (v *inventoryView) sendSlot(t *trackedInventory, slot int, w *types.ItemStackWrapper) {
	n := t.first + int64(slot)
	if t.uiSlots != nil {
		n = t.uiSlots[slot]
	}
	var name *types.FullContainerName
	if v.p.Protocol() < protocol.PROTOCOL_1_26_20 {
		name = types.NewFullContainerName(v.window, nil)
	}
	if w.StackId != 0 && !t.info[slot].sent {
		// The client may ignore a new number for an equal item, so the slot is emptied first.
		v.p.Send(packet.InventorySlotPacket_Create(t.window, n, name, 0, nil, emptyWrapper()))
	}
	v.p.Send(packet.InventorySlotPacket_Create(t.window, n, name, 0, nil, w))
}

func (v *inventoryView) sendContents(window int64, items []*types.ItemStackWrapper) {
	name := types.NewFullContainerName(0, nil)
	if v.p.Protocol() < protocol.PROTOCOL_1_26_20 {
		name = types.NewFullContainerName(v.window, nil)
	}
	empty := make([]*types.ItemStackWrapper, len(items))
	for i := range empty {
		empty[i] = emptyWrapper()
	}
	v.p.Send(packet.InventoryContentPacket_Create(window, empty, name, 0, emptyWrapper()))
	v.p.Send(packet.InventoryContentPacket_Create(window, items, name, 0, emptyWrapper()))
}

// sendHeld selects the right slot of the hotbar on the client.
func (v *inventoryView) sendHeld() {
	held := v.p.held
	if !v.ready || held == v.selected {
		return
	}
	v.selected = held
	w := types.NewItemStackWrapper(v.of(v.p.inv).info[held].id, v.network(v.p.HeldItem()), 0)
	v.p.Send(packet.MobEquipmentPacket_Create(v.p.id, w, int64(held), int64(held), types.ContainerIds_INVENTORY))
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
	v.window = max(types.ContainerIds_FIRST, (v.window+1)%types.ContainerIds_LAST)
	v.windowOpen, v.windowType = true, kind
}

// openMain answers the inventory key.
func (v *inventoryView) openMain() {
	v.open(func() {
		v.nextWindow(types.WindowTypes_INVENTORY)
		v.p.Send(packet.ContainerOpenPacket_EntityInv(v.window, types.WindowTypes_INVENTORY, v.p.id))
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
		v.p.Send(packet.ContainerOpenPacket_BlockInv(v.window, kind, netPos(at)))
		v.syncThese(v.box.views)
		for _, b := range parts {
			b.look(v.p, true)
			if b.machine != nil {
				b.show(v.p, [3]int64{-1, -1, -1})
			}
		}
	})
}

// exchangeBox notes that the player has put something into the open chest or taken something out.
func (v *inventoryView) exchangeBox(changes []SlotChange) {
	if v.box == nil {
		return
	}
	for _, c := range changes {
		for _, b := range v.box.parts {
			if c.Inventory == b.Inventory {
				v.p.exchange(b.col)
			}
		}
	}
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
	emit(v.p, &InventoryCloseEvent{Player: v.p, World: b.parts[0].w, Pos: b.parts[0].pos, Inventory: b.parts[0].Inventory})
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
	v.p.Send(packet.ContainerClosePacket_Create(v.window, v.windowType, true))
	v.forgetBox()
	v.p.emptyHands()
}

func (v *inventoryView) clientClosed(id int64) {
	refused := id == types.ContainerIds_NONE || id == 0xff // it couldn't show the window
	if refused {
		id = v.window
	}
	kind := types.WindowTypes_INVENTORY
	if id == v.window {
		kind = v.windowType
	}
	if id == v.window && v.windowOpen {
		v.windowOpen = false
		if refused && v.retryMenu() {
			v.p.Send(packet.ContainerClosePacket_Create(id&0xff, kind, false))
			return
		}
		v.forgetBox()
		v.p.emptyHands()
	}
	v.p.Send(packet.ContainerClosePacket_Create(id&0xff, kind, false)) // it always waits for this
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
