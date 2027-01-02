package server

import (
	"errors"
	"fmt"
	"slices"

	"corelight/item"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// SlotChange is one slot that is about to change.
type SlotChange struct {
	Inventory     *Inventory
	Slot          int
	Before, After item.Stack
}

// transaction collects what a player wants to do with their items. Nothing happens until all of it is found to be fine.
type transaction struct {
	p         *Player
	changes   []SlotChange
	dropped   []item.Stack
	destroyed []item.Stack
	creative  bool // it makes or destroys items

	created *item.Stack // just made or taken from the creative menu, waiting for its slot
	left    int         // how many of it there are; -1 for any number
	making  *making
	extra   []item.Stack // things that were made along with others
	touched []touchedSlot
	paying  bool     // for the effects of a beacon
	paid    []func() // done at the end
	names   []string // that the player wrote
	request *types.ItemStackRequest
}

type touchedSlot struct{ container, slot int64 }

func (t *transaction) change(inv *Inventory, slot int) *SlotChange {
	for i := range t.changes {
		if c := &t.changes[i]; c.Inventory == inv && c.Slot == slot {
			return c
		}
	}
	s := inv.Item(slot)
	t.changes = append(t.changes, SlotChange{inv, slot, s, s})
	return &t.changes[len(t.changes)-1]
}

var errCancelled = errors.New("a plugin prevented it")

func (t *transaction) check() error {
	if t.p.mode == Spectator {
		return errors.New("spectators can't move items")
	}
	if t.creative && t.p.mode != Creative {
		return errors.New("only for the creative mode")
	}
	for _, c := range t.changes {
		if t.p.view.of(c.Inventory) == nil {
			return errors.New("the window is closed")
		}
		if !c.Inventory.Item(c.Slot).Equal(c.Before) {
			return errors.New("the slot has changed")
		}
		if c.After.Empty() || c.After.SameType(c.Before) && c.After.Count <= c.Before.Count {
			continue // taking something away is always fine
		}
		if c.After.Count > c.After.MaxCount() && c.After.Count > c.Before.Count {
			return fmt.Errorf("%d are too many for a slot", c.After.Count)
		}
		if c.Inventory.accepts != nil && !c.Inventory.accepts(c.Slot, c.After) {
			return fmt.Errorf("%s can't be put there", c.After.Name)
		}
	}
	for _, s := range t.dropped {
		if s.Count > s.MaxCount() {
			return errors.New("too many dropped")
		}
	}
	return nil
}

// run does all of it, or nothing.
func (t *transaction) run(request int64) error {
	t.changes = slices.DeleteFunc(t.changes, func(c SlotChange) bool { return c.After.Equal(c.Before) })
	if len(t.changes)+len(t.dropped)+len(t.destroyed) == 0 {
		return nil
	}
	err := t.check()
	if err != nil {
		return err
	}
	p := t.p
	if !p.view.clicks(t.changes) {
		return errCancelled
	}
	if emit(p, &InventoryTransactionEvent{Player: p, Changes: t.changes, Dropped: t.dropped, Destroyed: t.destroyed}).Cancelled() {
		return errCancelled
	}
	for _, s := range t.dropped {
		if emit(p, &PlayerDropItemEvent{Player: p, Item: s}).Cancelled() {
			return errCancelled
		}
	}
	m := t.making
	if m != nil {
		if emit(p, &CraftItemEvent{Player: p, Station: m.station, Recipe: m.recipe, Times: m.times, Input: m.used, Output: m.output}).Cancelled() {
			return errCancelled
		}
	}
	if err := t.check(); err != nil { // plugins may have changed things
		return err
	}
	v := p.view
	v.request = request
	defer func() { v.request = 0 }()
	for _, c := range t.changes {
		if m != nil && (m.recipe == nil || len(m.recipe.Output) == 0 || m.station == item.SmithingTable) && slices.ContainsFunc(m.output, c.After.SameType) {
			continue // the client can only guess what comes out, so it's told
		}
		v.of(c.Inventory).predicted[c.Slot] = v.network(c.After)
	}
	for _, c := range t.changes {
		c.Inventory.SetItem(c.Slot, c.After)
	}
	v.exchangeBox(t.changes)
	p.smelted(t.changes)
	for _, s := range t.dropped {
		p.throw(s)
	}
	if m != nil && m.paid != nil {
		m.paid()
	}
	for _, f := range t.paid {
		f()
	}
	p.Give(t.extra...)
	v.settle()
	return nil
}

// ---- requests: what the player does in the inventory screen

const (
	maxRequests = 80
	maxActions  = 60
)

func (p *Player) stackRequests(list []*types.ItemStackRequest) {
	if len(list) > maxRequests {
		p.Disconnect("Too many item requests")
		return
	}
	var out []*types.ItemStackResponse
	for _, r := range list {
		if r != nil {
			out = append(out, p.stackRequest(r)())
		}
	}
	p.Send(packet.ItemStackResponsePacket_Create(out))
}

// stackRequest carries out a request. The answer is made by the returned function, as more may happen before it's sent.
func (p *Player) stackRequest(r *types.ItemStackRequest) func() *types.ItemStackResponse {
	t := &transaction{p: p, names: r.FilterStrings, request: r}
	err := errors.New("too many actions")
	if len(r.Actions) <= maxActions {
		for _, a := range r.Actions {
			if err = t.add(r.RequestId, a); err != nil {
				break
			}
		}
		if err == nil {
			err = t.finish()
		}
		if err == nil {
			err = t.run(r.RequestId)
		}
		if len(r.Actions) == 0 {
			err = nil
		}
	}
	if err != nil {
		log := p.s.Log.Debug
		if t.making != nil && !errors.Is(err, errCancelled) {
			log = p.s.Log.Warn // the client thought it could make something
		}
		log("item request refused", "player", p.Name(), "request", r.RequestId, "reason", err)
		p.view.sendAll = true
		return func() *types.ItemStackResponse {
			return types.NewItemStackResponse(types.ItemStackResponse_RESULT_ERROR, r.RequestId, nil)
		}
	}
	return func() *types.ItemStackResponse { return t.response(r.RequestId) }
}

func (t *transaction) response(request int64) *types.ItemStackResponse {
	infos := []*types.ItemStackResponseContainerInfo{}
	byContainer := map[int64]*types.ItemStackResponseContainerInfo{}
	done := map[touchedSlot]bool{}
	for _, at := range t.touched {
		tr, slot, ok := t.p.view.locateUI(at.container, at.slot)
		if !ok || done[at] {
			continue
		}
		done[at] = true
		s, id := tr.Item(slot), tr.info[slot].id
		name := s.CustomName()
		c := byContainer[at.container]
		if c == nil {
			c = types.NewItemStackResponseContainerInfo(types.NewFullContainerName(at.container, nil), nil)
			byContainer[at.container] = c
			infos = append(infos, c)
		}
		c.Slots = append(c.Slots, types.NewItemStackResponseSlotInfo(at.slot, at.slot, int64(s.Count), &id, name, &name, int64(s.Damage())))
	}
	return types.NewItemStackResponse(types.ItemStackResponse_RESULT_OK, request, &infos)
}

// slot finds the slot an action is about, and checks that the client knows what is in it.
func (t *transaction) slot(request int64, i *types.ItemStackRequestSlotInfo) (*SlotChange, error) {
	if i == nil || i.ContainerName == nil {
		return nil, errors.New("no slot")
	}
	container := i.ContainerName.ContainerId
	tr, slot, ok := t.p.view.locateUI(container, i.SlotId)
	if !ok {
		return nil, fmt.Errorf("container %d has no slot %d", container, i.SlotId)
	}
	t.touched = append(t.touched, touchedSlot{container, i.SlotId})
	c := t.change(tr.Inventory, slot)
	if i.StackId != request && (i.StackId != 0 || !c.After.Empty()) { // or else this request has just made the stack itself, or used it up
		info := tr.info[slot]
		if i.StackId < 0 && info.request != i.StackId || i.StackId >= 0 && info.id != i.StackId {
			return nil, fmt.Errorf("slot %d of container %d has stack %d of request %d, not %d", i.SlotId, container, info.id, info.request, i.StackId)
		}
	}
	return c, nil
}

// take removes items from a slot, or from the hand of the creative menu.
func (t *transaction) take(request int64, from *types.ItemStackRequestSlotInfo, count int64) (item.Stack, error) {
	if count < 1 || count > 255 {
		return item.Stack{}, fmt.Errorf("bad count %d", count)
	}
	if from != nil && from.ContainerName != nil && from.ContainerName.ContainerId == types.ContainerUIIds_CREATED_OUTPUT {
		if t.created == nil || from.SlotId != types.UIInventorySlotOffset_CREATED_ITEM_OUTPUT {
			return item.Stack{}, errors.New("no item was made")
		}
		if t.left >= 0 {
			if count > int64(t.left) {
				return item.Stack{}, fmt.Errorf("%d of %d items that were made", count, t.left)
			}
			t.left -= int(count)
		}
		return t.created.WithCount(int(count)), nil
	}
	c, err := t.slot(request, from)
	if err != nil {
		return item.Stack{}, err
	}
	if int64(c.After.Count) < count {
		return item.Stack{}, fmt.Errorf("%d of %d items", count, c.After.Count)
	}
	s := c.After.WithCount(int(count))
	c.After.Count -= int(count)
	if c.After.Empty() {
		c.After = item.Stack{}
	}
	return s, nil
}

func (t *transaction) transfer(request int64, from, to *types.ItemStackRequestSlotInfo, count int64) error {
	s, err := t.take(request, from, count)
	if err != nil {
		return err
	}
	c, err := t.slot(request, to)
	if err != nil {
		return err
	}
	if !c.After.Empty() && !c.After.SameType(s) {
		return errors.New("there is another item in the slot")
	}
	c.After = s.WithCount(c.After.Count + s.Count)
	return nil
}

func (t *transaction) add(request int64, a types.ItemStackRequestAction) error {
	switch a := a.(type) {
	case *types.TakeStackRequestAction:
		return t.transfer(request, a.Source, a.Destination, a.Count)
	case *types.PlaceStackRequestAction:
		return t.transfer(request, a.Source, a.Destination, a.Count)
	case *types.SwapStackRequestAction:
		x, err := t.slot(request, a.Slot1)
		if err != nil {
			return err
		}
		inv, slot := x.Inventory, x.Slot
		y, err := t.slot(request, a.Slot2)
		if err != nil {
			return err
		}
		x = t.change(inv, slot) // the list may have moved
		x.After, y.After = y.After, x.After
	case *types.DropStackRequestAction:
		s, err := t.take(request, a.Source, a.Count)
		if err != nil {
			return err
		}
		t.dropped = append(t.dropped, s)
	case *types.DestroyStackRequestAction:
		if t.paying {
			return nil // the ingot is taken already
		}
		s, err := t.take(request, a.Source, a.Count)
		if err != nil {
			return err
		}
		t.destroyed, t.creative = append(t.destroyed, s), true
	case *types.CreativeCreateStackRequestAction:
		menu := item.Creative()
		if a.CreativeItemId < 1 || a.CreativeItemId > int64(len(menu)) {
			return fmt.Errorf("the creative menu has no item %d", a.CreativeItemId)
		}
		if t.making != nil {
			return errors.New("two things at once")
		}
		t.created, t.left, t.creative = &menu[a.CreativeItemId-1].Item, -1, true
	case *types.MineBlockStackRequestAction:
		t.touched = append(t.touched, touchedSlot{types.ContainerUIIds_HOTBAR, a.HotbarSlot})
	case *types.DeprecatedCraftingResultsStackRequestAction:
		// says nothing new
	case *types.CraftRecipeStackRequestAction:
		times := int64(1)
		if t.p.Protocol() >= protocol.PROTOCOL_1_21_20 {
			times = a.Repetitions
		}
		return t.craft(a.RecipeId, times)
	case *types.CraftRecipeAutoStackRequestAction:
		return t.craft(a.RecipeId, a.Repetitions)
	case *types.CraftRecipeOptionalStackRequestAction:
		if t.p.station() == item.Cartography {
			return t.chart()
		}
		if i := a.FilterStringIndex; i >= 0 && i < int64(len(t.names)) {
			return t.anvil(&t.names[i])
		}
		return t.anvil(nil)
	case *types.BeaconPaymentStackRequestAction:
		return t.payBeacon(a.PrimaryEffectId, a.SecondaryEffectId)
	case *types.GrindstoneStackRequestAction:
		return t.grind()
	case *types.LoomStackRequestAction:
		return t.weave(a.PatternId, a.Repetitions)
	case *types.CraftingConsumeInputStackRequestAction:
		if t.making == nil {
			return errors.New("nothing is being made")
		}
		if a.Source != nil && a.Source.ContainerName != nil && a.Source.ContainerName.ContainerId == types.ContainerUIIds_CREATED_OUTPUT {
			return errors.New("it can't be made of itself")
		}
		s, err := t.take(request, a.Source, a.Count)
		if err != nil {
			return err
		}
		t.making.used = append(t.making.used, s)
	case *types.CraftingCreateSpecificResultStackRequestAction:
		return t.pick(a.ResultIndex)
	default:
		return fmt.Errorf("%T isn't supported yet", a)
	}
	return nil
}

// ---- the older transactions: using items, and dropping them with a key

func (p *Player) inventoryTransaction(pk *packet.InventoryTransactionPacket) {
	if pk.TrData == nil || len(pk.TrData.GetActions()) > 50 || pk.RequestChangedSlots != nil && len(*pk.RequestChangedSlots) > 10 {
		p.Disconnect("Too many item changes")
		return
	}
	v := p.view
	p.predict(pk.TrData.GetActions())
	v.request = pk.RequestId
	switch d := pk.TrData.(type) {
	case *types.NormalTransactionData:
		if err := p.dropByKey(d.Actions, pk.RequestId); err != nil {
			p.s.Log.Debug("item transaction refused", "player", p.Name(), "reason", err)
		}
	case *types.MismatchTransactionData:
		v.sendAll = true
	case *types.UseItemTransactionData:
		p.useItem(d)
	case *types.UseItemOnEntityTransactionData:
		p.clientSelects(d.HotbarSlot)
		at := p.loc.Pos
		if e := p.loc.World.entities[d.ActorRuntimeId]; e != nil {
			at = e.get().pos
		}
		done := p.trades(blockAt(at).Chunk())
		p.clickEntity(d)
		done()
	case *types.ReleaseItemTransactionData:
		p.clientSelects(d.HotbarSlot)
		p.release()
	}
	v.settle()
	if pk.RequestChangedSlots != nil {
		// Slots that the client wants to have in any case.
		for _, c := range *pk.RequestChangedSlots {
			if c == nil || len(c.ChangedSlotIndexes) > 100 {
				continue
			}
			for _, n := range c.ChangedSlotIndexes {
				if t, slot, ok := v.locateUI(c.ContainerId, n); ok {
					v.correct(t.Inventory, slot)
				}
			}
		}
	}
	v.request = 0
}

// predict notes how the client's inventory looks after what it did.
func (p *Player) predict(actions []*types.NetworkInventoryAction) {
	for _, a := range actions {
		if a == nil || a.SourceType != types.NetworkInventoryAction_SOURCE_CONTAINER || a.WindowId == nil || a.NewItem == nil || a.NewItem.ItemStack == nil {
			continue
		}
		switch *a.WindowId {
		case types.ContainerIds_INVENTORY, types.ContainerIds_OFFHAND, types.ContainerIds_ARMOR:
			if t, slot, ok := p.view.locate(*a.WindowId, a.InventorySlot); ok {
				t.predicted[slot] = a.NewItem.ItemStack
			}
		}
	}
}

func (p *Player) dropByKey(actions []*types.NetworkInventoryAction, request int64) error {
	if len(actions) != 2 { // the client also sends one like this for books, which has no use
		return nil
	}
	count, slot := 0, -1
	var thinks *types.ItemStack
	for _, a := range actions {
		switch {
		case a == nil || a.NewItem == nil || a.OldItem == nil:
			return errors.New("incomplete")
		case a.SourceType == types.NetworkInventoryAction_SOURCE_WORLD && a.InventorySlot == types.NetworkInventoryAction_ACTION_MAGIC_SLOT_DROP_ITEM:
			count = int(a.NewItem.ItemStack.Count)
		case a.SourceType == types.NetworkInventoryAction_SOURCE_CONTAINER && a.WindowId != nil && *a.WindowId == types.ContainerIds_INVENTORY &&
			a.InventorySlot >= 0 && a.InventorySlot < int64(p.inv.Size()):
			slot, thinks = int(a.InventorySlot), a.OldItem.ItemStack
		default:
			return errors.New("not a drop")
		}
	}
	s := p.inv.Item(max(slot, 0))
	if slot < 0 || count < 1 || count > s.Count {
		return fmt.Errorf("%d of %d items", count, s.Count)
	}
	if n := p.view.network(s); n.Id != thinks.Id || n.Meta != thinks.Meta || n.Count != thinks.Count || n.BlockRuntimeId != thinks.BlockRuntimeId {
		return errors.New("the client has another item there")
	}
	t := &transaction{p: p, dropped: []item.Stack{s.WithCount(count)}}
	c := t.change(p.inv, slot)
	if c.After = s.WithCount(s.Count - count); c.After.Empty() {
		c.After = item.Stack{}
	}
	return t.run(request)
}

// clientSelects is a hotbar slot that the client says it has selected.
func (p *Player) clientSelects(slot int64) {
	if slot < 0 || slot >= 9 {
		return
	}
	p.view.selected = int(slot)
	if !p.selectSlot(int(slot)) {
		p.view.sendHeld()
	}
}
