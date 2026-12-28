package main

import (
	"errors"
	"fmt"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The item test: a bot takes a stack from the creative menu, wears a helmet, drops things in both ways, tries to cheat
// and leaves with a named slot full, which must be there when it comes back.

const (
	boxHotbar  = 28
	boxCursor  = 59
	boxCreated = 60
	boxArmour  = 6
)

type items struct {
	names    map[int32]string
	slots    [36]protocol.ItemInstance
	armour   [4]protocol.ItemInstance
	got      bool // the inventory has come
	menu     map[string]protocol.CreativeItem
	menuSize int
	requests map[int32]bool // what the answer to each request must be
	answers  int
	next     int32
	orbs     []uint64
	dropped  map[uint64]protocol.ItemStack
	where    map[uint64]mgl32.Vec3
	taken    int
	others   map[string]int // what others were seen with
	problem  error
}

func (b *bot) fail(format string, a ...any) {
	if b.items.problem == nil {
		b.items.problem = fmt.Errorf(format, a...)
	}
}

func (b *bot) itemOf(s protocol.ItemStack) string {
	if s.NetworkID == 0 {
		return "air"
	}
	if n, ok := b.itemName(s.NetworkID); ok {
		return n
	}
	b.fail("unknown item number %d", s.NetworkID)
	return "?"
}

func (b *bot) handleItems(pk packet.Packet) {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := &b.items
	set := func(slot int, i protocol.ItemInstance) {
		if slot < len(it.slots) {
			it.slots[slot] = i
			b.report("slot %d: %d x %s, number %d", slot, i.Stack.Count, b.itemOf(i.Stack), i.StackNetworkID)
		}
	}
	switch pk := pk.(type) {
	case *packet.InventoryContent:
		switch pk.WindowID {
		case protocol.WindowIDInventory:
			if len(pk.Content) != 36 {
				b.fail("%d slots", len(pk.Content))
			}
			it.got = true
			for i, c := range pk.Content {
				if i < 36 {
					it.slots[i] = c
				}
				if c.Stack.Count > 0 {
					b.itemOf(c.Stack)
				}
			}
		case protocol.WindowIDArmour:
			copy(it.armour[:], pk.Content)
		}
	case *packet.InventorySlot:
		switch pk.WindowID {
		case protocol.WindowIDInventory:
			set(int(pk.Slot), pk.NewItem)
		case protocol.WindowIDArmour:
			it.armour[pk.Slot] = pk.NewItem
		}
	case *packet.CreativeContent:
		it.menu, it.menuSize = map[string]protocol.CreativeItem{}, len(pk.Items)
		for _, i := range pk.Items {
			if n := b.itemOf(i.Item); it.menu[n].CreativeItemNetworkID == 0 {
				it.menu[n] = i
			}
			if int(i.GroupIndex) >= len(pk.Groups) && b.proto.ID() >= 776 {
				b.fail("creative item in group %d of %d", i.GroupIndex, len(pk.Groups))
			}
		}
	case *packet.ItemStackResponse:
		for _, r := range pk.Responses {
			want, ok := it.requests[r.RequestID]
			if !ok || want != (r.Status == 0) {
				b.fail("request %d was answered with %d", r.RequestID, r.Status)
			}
			it.answers++
			for _, c := range r.ContainerInfo {
				for _, s := range c.SlotInfo {
					b.report("request %d: container %d slot %d has %d, number %d", r.RequestID, c.Container.ContainerID, s.Slot, s.Count, s.StackNetworkID)
					if c.Container.ContainerID == boxHotbar {
						it.slots[s.Slot].StackNetworkID, it.slots[s.Slot].Stack.Count = s.StackNetworkID, uint16(s.Count)
					}
				}
			}
		}
	case *packet.AddItemActor:
		it.dropped[pk.EntityRuntimeID], it.where[pk.EntityRuntimeID] = pk.Item.Stack, pk.Position
		b.report("%d x %s on the ground at %v", pk.Item.Stack.Count, b.itemOf(pk.Item.Stack), pk.Position)
	case *packet.AddActor:
		if pk.EntityType == "minecraft:xp_orb" {
			it.orbs = append(it.orbs, pk.EntityRuntimeID)
		}
	case *packet.TakeItemActor:
		if slices.Contains(it.orbs, pk.ItemEntityRuntimeID) {
			return
		}
		if _, ok := it.dropped[pk.ItemEntityRuntimeID]; !ok {
			b.fail("an unseen item was taken")
		}
		it.taken++
	case *packet.AddPlayer:
		it.others["add "+b.itemOf(pk.HeldItem.Stack)]++
	case *packet.MobEquipment:
		it.others["hand "+b.itemOf(pk.NewItem.Stack)]++
	case *packet.MobArmourEquipment:
		it.others["head "+b.itemOf(pk.Helmet.Stack)]++
	}
}

func box(container, slot byte, stack int32) protocol.StackRequestSlotInfo {
	return protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: container}, Slot: slot, StackNetworkID: stack}
}

func move(n byte, from, to protocol.StackRequestSlotInfo) protocol.StackRequestAction {
	a := &protocol.TakeStackRequestAction{}
	a.Count, a.Source, a.Destination = n, from, to
	return a
}

// actItems does one step of the test.
func (b *bot) actItems(step int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := &b.items
	ask := func(want bool, make func(id int32) []protocol.StackRequestAction) {
		it.next -= 2
		it.requests[it.next] = want
		_ = b.conn.WritePacket(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: it.next, Actions: make(it.next)}}})
	}
	create := func(name string, n, slot byte) {
		e, ok := it.menu[name]
		if !ok {
			b.fail("no %s in the creative menu", name)
		}
		ask(true, func(id int32) []protocol.StackRequestAction {
			return []protocol.StackRequestAction{&protocol.CraftCreativeStackRequestAction{CreativeItemNetworkID: e.CreativeItemNetworkID, NumberOfCrafts: 1},
				move(n, box(boxCreated, 50, id), box(boxHotbar, slot, it.slots[slot].StackNetworkID))}
		})
		it.slots[slot].Stack = e.Item
	}
	switch step {
	case 0:
		if *saved && b.wool() != 100 {
			b.fail("%d wool from the last time", b.wool())
		}
		_ = b.conn.WritePacket(&packet.CommandRequest{CommandLine: "/clear", CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}})
	case 1:
		create("minecraft:diamond_block", 64, 0)
	case 2:
		create("minecraft:iron_helmet", 1, 1)
	case 3: // onto the cursor and into the armour slot, both before an answer can be here
		ask(true, func(int32) []protocol.StackRequestAction {
			return []protocol.StackRequestAction{move(1, box(boxHotbar, 1, it.slots[1].StackNetworkID), box(boxCursor, 0, 0))}
		})
		last := it.next
		ask(true, func(int32) []protocol.StackRequestAction {
			return []protocol.StackRequestAction{move(1, box(boxCursor, 0, last), box(boxArmour, 0, it.armour[0].StackNetworkID))}
		})
	case 4: // cheats
		ask(false, func(int32) []protocol.StackRequestAction {
			return []protocol.StackRequestAction{move(64, box(boxHotbar, 0, it.slots[0].StackNetworkID+500), box(boxHotbar, 4, 0))}
		})
		ask(false, func(id int32) []protocol.StackRequestAction {
			return []protocol.StackRequestAction{move(64, box(boxCreated, 50, id), box(boxHotbar, 4, 0))}
		})
	case 5: // the refused requests have renewed all numbers
		ask(true, func(int32) []protocol.StackRequestAction {
			return []protocol.StackRequestAction{&protocol.DropStackRequestAction{Count: 10, Source: box(boxHotbar, 0, it.slots[0].StackNetworkID)}}
		})
	case 6:
		create("minecraft:gold_ingot", 5, 2)
		_ = b.conn.WritePacket(&packet.MobEquipment{EntityRuntimeID: b.conn.GameData().EntityRuntimeID, NewItem: it.slots[2], InventorySlot: 2, HotBarSlot: 2})
	case 7: // the drop key
		s := it.slots[0]
		if s.Stack.Count != 54 && it.taken == 0 { // or else blocks of another bot may have come
			b.fail("%d instead of 54 blocks in slot 0", s.Stack.Count)
		}
		one, rest := s, s
		one.Stack.Count, rest.Stack.Count = 1, s.Stack.Count-1
		_ = b.conn.WritePacket(&packet.InventoryTransaction{TransactionData: &protocol.NormalTransactionData{}, Actions: []protocol.InventoryAction{
			sourceAction(protocol.InventoryActionSourceWorld, nil, 0, protocol.ItemInstance{}, one),
			sourceAction(protocol.InventoryActionSourceContainer, new(int8), 0, s, rest)}})
	case 8:
		_ = b.conn.WritePacket(&packet.Interact{ActionType: packet.InteractActionOpenInventory, TargetEntityRuntimeID: b.conn.GameData().EntityRuntimeID, Position: protocol.Option(mgl32.Vec3{})})
		_ = b.conn.WritePacket(&packet.CommandRequest{CommandLine: "/give " + b.name + " minecraft:red_wool 100", CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}})
	}
}

func (b *bot) wool() (n int) {
	for _, s := range b.items.slots {
		if s.Stack.Count > 0 && b.itemOf(s.Stack) == "minecraft:red_wool" {
			n += int(s.Stack.Count)
		}
	}
	return n
}

func (b *bot) checkItems(others int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	it := &b.items
	wool := b.wool()
	switch {
	case it.problem != nil:
		return it.problem
	case !it.got || it.menuSize < 1000:
		return errors.New("no inventory or creative menu")
	case it.answers != len(it.requests):
		return fmt.Errorf("%d answers to %d requests", it.answers, len(it.requests))
	case len(it.dropped) < 2:
		return fmt.Errorf("%d dropped items", len(it.dropped))
	case wool != 100:
		return fmt.Errorf("%d wool", wool)
	case others > 1 && (it.others["hand minecraft:gold_ingot"] == 0 || it.others["head minecraft:iron_helmet"] == 0 || !*saved && it.others["hand minecraft:diamond_block"] == 0):
		return fmt.Errorf("others were only seen with %v", it.others)
	}
	return nil
}
