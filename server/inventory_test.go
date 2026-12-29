package server

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"corelight/block"
	"corelight/item"
	"corelight/network"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// ghost is a player in the game without a connection. sent gets every packet.
func ghost(s *Server, proto int64, sent func(packet.Packet)) *Player {
	c := network.Nobody(proto)
	c.Login = &network.Login{Name: "Alex"}
	p := newPlayer(s, c)
	p.loc = s.defaultWorld.SafeSpawn()
	p.stage, p.viewDistance = stagePlaying, 4
	p.joined.Store(true)
	p.home.Store(s.defaultWorld)
	s.defaultWorld.players = append(s.defaultWorld.players, p)
	s.mu.Lock()
	s.players["alex"] = p
	s.online = append(slices.Clone(s.online), p)
	s.mu.Unlock()
	if sent != nil {
		On(&Context{Server: s}, Normal, func(e *PacketSendEvent) { sent(e.Packet) })
	}
	p.view.sync()
	return p
}

// forget takes a ghost out of the game without saving anything.
func forget(p *Player) {
	p.vanish()
	p.s.mu.Lock()
	p.s.online = nil
	delete(p.s.players, strings.ToLower(p.Name()))
	p.s.mu.Unlock()
}

func TestInventory(t *testing.T) {
	inv := NewInventory(3)
	stone, sword := item.Must("stone", 1), item.Must("diamond_sword", 1)
	if left := inv.Add(stone.WithCount(100), sword); left != nil || inv.Count(stone) != 100 || inv.Item(0).Count != 64 || inv.Item(1).Count != 36 {
		t.Fatalf("%v, left %v", inv.Items(), left)
	}
	if n := inv.Room(stone.WithCount(50)); n != 28 {
		t.Errorf("room for %d", n)
	}
	if left := inv.Add(stone.WithCount(50), sword); len(left) != 2 || left[0].Count != 22 || left[1].Count != 1 {
		t.Errorf("left %v", left)
	}
	named := stone.WithCustomName("§6Rock")
	inv.SetItem(1, named.WithCount(5))
	if inv.Count(stone) != 69 || inv.Count(named) != 5 || inv.First(named) != 1 || !inv.Contains(stone.WithCount(69)) || inv.Contains(stone.WithCount(70)) {
		t.Errorf("counts %d, %d", inv.Count(stone), inv.Count(named))
	}
	if missing := inv.Remove(stone.WithCount(66), sword.WithCount(2)); len(missing) != 1 || missing[0].Count != 1 || inv.Count(stone) != 3 {
		t.Errorf("missing %v of %v", missing, inv.Items())
	}
	inv.SetItem(-1, stone)
	inv.SetItem(3, stone)
	if inv.Clear(); inv.FirstEmpty() != 0 || inv.Count(stone) != 0 {
		t.Error("not empty")
	}
}

type client struct {
	t        *testing.T
	p        *Player
	next     int64
	response *types.ItemStackResponse
}

const (
	hotbar  = types.ContainerUIIds_HOTBAR
	pockets = types.ContainerUIIds_INVENTORY
	cursor  = types.ContainerUIIds_CURSOR
	armorUI = types.ContainerUIIds_ARMOR
	created = types.ContainerUIIds_CREATED_OUTPUT
)

func at(container, slot, stack int64) *types.ItemStackRequestSlotInfo {
	return &types.ItemStackRequestSlotInfo{ContainerName: types.NewFullContainerName(container, nil), SlotId: slot, StackId: stack}
}

// known is at with the number the server gave the stack.
func (c *client) known(container, slot int64) *types.ItemStackRequestSlotInfo {
	tr, i, ok := c.p.view.locateUI(container, slot)
	if !ok {
		return at(container, slot, 0)
	}
	return at(container, slot, tr.info[i].id)
}

func (c *client) ask(actions ...types.ItemStackRequestAction) bool {
	c.next -= 2
	c.p.handle(&packet.ItemStackRequestPacket{Requests: []*types.ItemStackRequest{{RequestId: c.next, Actions: actions}}})
	if c.response == nil || c.response.RequestId != c.next {
		c.t.Fatalf("no answer to request %d", c.next)
	}
	return c.response.Result == types.ItemStackResponse_RESULT_OK
}

func setup(t *testing.T, proto int64) (*Server, *client) {
	s := start(t, t.TempDir())
	c := &client{t: t}
	s.defaultWorld.Wait(func() {
		c.p = ghost(s, proto, func(pk packet.Packet) {
			w := protocol.NewWriter() // everything must be possible to send
			pk.EncodePayload(w, proto)
			if r, ok := pk.(*packet.ItemStackResponsePacket); ok {
				c.response = r.Responses[len(r.Responses)-1]
			}
		})
		c.p.mode = Survival
	})
	return s, c
}

func take(n int64, from, to *types.ItemStackRequestSlotInfo) types.ItemStackRequestAction {
	return &types.TakeStackRequestAction{Count: n, Source: from, Destination: to}
}

func TestRequests(t *testing.T) {
	for _, proto := range []int64{589, 766, 1001, 2259} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) { testRequests(t, proto) })
	}
}

func testRequests(t *testing.T, proto int64) {
	s, c := setup(t, proto)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		check := func(what string, ok, want bool) {
			t.Helper()
			if ok != want {
				t.Errorf("%s: %v", what, ok)
			}
		}
		stone := item.Must("stone", 64)
		p.inv.SetItem(0, stone)
		p.inv.SetItem(1, stone)
		p.inv.SetItem(9, item.Must("iron_helmet", 1).WithDamage(7).WithCustomName("Hat"))
		p.view.flush()

		// Taking half to the cursor, and putting it down before the answer has come: the stack is known by the first request.
		check("take", c.ask(take(32, c.known(hotbar, 0), c.known(cursor, 0))), true)
		first := c.next
		infos := *c.response.ContainerInfos
		if len(infos) != 2 || infos[0].Slots[0].Count != 32 || infos[1].Slots[0].Count != 32 || *infos[1].Slots[0].ItemStackId == 0 {
			t.Errorf("answer %+v", infos)
		}
		check("place", c.ask(&types.PlaceStackRequestAction{Count: 32, Source: at(cursor, 0, first), Destination: at(pockets, 20, 0)}), true)
		check("place again", c.ask(take(1, at(cursor, 0, first), at(pockets, 21, 0))), false)
		p.view.flush()
		if p.inv.Item(0).Count != 32 || p.inv.Item(20).Count != 32 || !p.cursor.Item(0).Empty() {
			t.Errorf("inventory %v", p.inv.Items())
		}

		check("helmet on the feet", c.ask(take(1, c.known(pockets, 9), at(armorUI, 3, 0))), false)
		check("stone on the head", c.ask(take(1, c.known(hotbar, 0), at(armorUI, 0, 0))), false)
		check("helmet on the head", c.ask(take(1, c.known(pockets, 9), at(armorUI, 0, 0))), true)
		if h := p.armor.Item(0); h.Name != "minecraft:iron_helmet" || (*c.response.ContainerInfos)[1].Slots[0].CustomName != "Hat" ||
			(*c.response.ContainerInfos)[1].Slots[0].DurabilityCorrection != 7 {
			t.Errorf("head: %v", h)
		}
		check("swap", c.ask(&types.SwapStackRequestAction{Slot1: c.known(hotbar, 1), Slot2: c.known(hotbar, 5)}), true)
		check("swap armour with stone", c.ask(&types.SwapStackRequestAction{Slot1: c.known(hotbar, 5), Slot2: c.known(armorUI, 0)}), false)
		check("too many in one slot", c.ask(take(1, c.known(hotbar, 0), c.known(hotbar, 5))), false)
		check("more than there is", c.ask(take(33, c.known(hotbar, 0), at(hotbar, 7, 0))), false)
		check("none", c.ask(take(0, c.known(hotbar, 0), at(hotbar, 7, 0))), false)
		check("less than none", c.ask(take(-5, c.known(hotbar, 0), at(hotbar, 7, 0))), false)
		check("wrong stack", c.ask(take(1, at(hotbar, 0, 999999), at(hotbar, 7, 0))), false)
		check("stack of an old request", c.ask(take(1, at(hotbar, 0, -555), at(hotbar, 7, 0))), false)
		check("no such slot", c.ask(take(1, c.known(hotbar, 0), at(hotbar, 36, 0))), false)
		check("negative slot", c.ask(take(1, at(hotbar, -1, 0), at(hotbar, 7, 0))), false)
		check("chest that isn't open", c.ask(take(1, at(types.ContainerUIIds_LEVEL_ENTITY, 0, 0), at(hotbar, 7, 0))), false)
		check("creative item in survival", c.ask(&types.CreativeCreateStackRequestAction{CreativeItemId: 5}, take(64, at(created, 50, 0), at(hotbar, 7, 0))), false)
		check("made of nothing", c.ask(take(64, at(created, 50, 0), at(hotbar, 7, 0))), false)
		check("destroy in survival", c.ask(&types.DestroyStackRequestAction{Count: 1, Source: c.known(hotbar, 0)}), false)
		check("half wrong", c.ask(take(8, c.known(hotbar, 0), at(hotbar, 7, 0)), take(200, c.known(hotbar, 5), at(hotbar, 8, 0))), false)
		check("crafting", c.ask(&types.CraftRecipeStackRequestAction{}), false)
		if n := p.inv.Count(stone); n != 128 || !p.inv.Item(7).Empty() {
			t.Errorf("%d stones in %v", n, p.inv.Items())
		}
		check("drop", c.ask(&types.DropStackRequestAction{Count: 30, Source: c.known(hotbar, 0)}), true)
		if len(p.loc.World.items()) != 1 || p.inv.Item(0).Count != 2 {
			t.Errorf("%d items on the ground, %v in the hand", len(p.loc.World.items()), p.inv.Item(0))
		}

		p.mode = Creative
		for _, e := range []struct {
			id, count int64
			want      bool
		}{{0, 1, false}, {-3, 1, false}, {99999, 1, false}, {1, 65, false}, {1, 64, true}} {
			check(fmt.Sprint("creative ", e), c.ask(&types.CreativeCreateStackRequestAction{CreativeItemId: e.id}, take(e.count, at(created, 50, c.next-2), at(hotbar, 7, 0))), e.want)
		}
		if p.inv.Item(7) != item.Creative()[0].Item.WithCount(64) {
			t.Errorf("made %v", p.inv.Item(7))
		}
		check("destroy", c.ask(&types.DestroyStackRequestAction{Count: 64, Source: c.known(hotbar, 7)}), true)
		p.mode = Spectator
		check("spectator", c.ask(take(1, c.known(hotbar, 0), at(hotbar, 7, 0))), false)
		p.mode = Survival

		// The inventory screen: what is on the cursor comes back when it's closed.
		p.handle(&packet.InteractPacket{Action: packet.InteractPacket_ACTION_OPEN_INVENTORY, TargetActorRuntimeId: p.id})
		check("to the cursor", c.ask(take(2, c.known(hotbar, 0), at(cursor, 0, 0))), true)
		check("to the grid", c.ask(take(1, c.known(cursor, 0), at(types.ContainerUIIds_CRAFTING_INPUT, 28, 0))), true)
		p.handle(packet.ContainerClosePacket_Create(p.view.window, 0, false))
		if p.inv.Count(stone) != 98 || !p.cursor.Item(0).Empty() || !p.grid.Item(0).Empty() || p.view.windowOpen {
			t.Errorf("after closing: %v", p.inv.Items())
		}
	})
}

// Whatever a player sends, there must never be more items than before.
func TestNoItemsFromNothing(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p, r := c.p, rand.New(rand.NewPCG(1, 2))
		kinds := []item.Stack{item.Must("stone", 1), item.Must("diamond", 1), item.Must("ender_pearl", 1), item.Must("diamond_sword", 1), item.Must("diamond_boots", 1)}
		p.inv.Add(kinds[0].WithCount(150), kinds[1].WithCount(100), kinds[2].WithCount(40), kinds[3].WithCount(3), kinds[4].WithCount(2))
		total := func(k item.Stack) (n int) {
			for _, inv := range []*Inventory{p.inv, p.armor, p.offHand, p.cursor, p.grid} {
				for _, s := range inv.Items() {
					if s.Count > s.MaxCount() || s.Count < 0 {
						t.Fatalf("%v in a slot", s)
					}
				}
				n += inv.Count(k)
			}
			for d := range p.loc.World.items() {
				if d.stack.SameType(k) {
					n += d.stack.Count
				}
			}
			return n
		}
		want := map[string]int{}
		for _, k := range kinds {
			want[k.Name] = total(k)
		}
		containers := []int64{hotbar, hotbar, pockets, pockets, cursor, armorUI, types.ContainerUIIds_OFFHAND, types.ContainerUIIds_CRAFTING_INPUT, created}
		somewhere := func() *types.ItemStackRequestSlotInfo {
			box, n := containers[r.IntN(len(containers))], int64(r.IntN(38))-1
			switch box {
			case cursor:
				n = 0
			case armorUI:
				n = int64(r.IntN(4))
			case types.ContainerUIIds_CRAFTING_INPUT:
				n = 28 + int64(r.IntN(4))
			case created:
				n = 50
			}
			i := c.known(box, n)
			if r.IntN(10) == 0 {
				i.StackId = int64(r.IntN(300)) - 150
			} else if r.IntN(4) == 0 {
				i.StackId = c.next - 2 // the request itself
			}
			return i
		}
		count := func() int64 { return []int64{1, 1, 2, 16, 32, 64, 65, 255, 256, 0, -1}[r.IntN(11)] }
		done := 0
		for range 60000 {
			var a []types.ItemStackRequestAction
			for range 1 + r.IntN(3) {
				switch r.IntN(9) {
				case 0, 1, 2, 3:
					a = append(a, take(count(), somewhere(), somewhere()))
				case 4, 5:
					a = append(a, &types.SwapStackRequestAction{Slot1: somewhere(), Slot2: somewhere()})
				case 6:
					if r.IntN(20) == 0 {
						a = append(a, &types.DropStackRequestAction{Count: count(), Source: somewhere()})
					}
				case 7:
					a = append(a, &types.CreativeCreateStackRequestAction{CreativeItemId: int64(r.IntN(2000))})
				case 8:
					a = append(a, &types.DestroyStackRequestAction{Count: count(), Source: somewhere()})
				}
			}
			if c.ask(a...) {
				done++
			}
			if r.IntN(50) == 0 {
				p.view.flush()
				p.emptyHands()
			}
		}
		for _, k := range kinds {
			if n := total(k); n != want[k.Name] {
				t.Errorf("%d x %s became %d", want[k.Name], k.Name, n)
			}
		}
		t.Log(done, "requests were fine")
		if done < 5000 {
			t.Error("too few to say anything")
		}
	})
}

func TestDropByKey(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		p.inv.SetItem(3, item.Must("stone", 10).WithCustomName("Mine"))
		window := types.ContainerIds_INVENTORY
		drop := func(have, count int, name string) {
			w := func(n int) *types.ItemStackWrapper { return looseItem(766, item.Must(name, n)) }
			p.handle(&packet.InventoryTransactionPacket{TrData: &types.NormalTransactionData{Actions: []*types.NetworkInventoryAction{
				{SourceType: types.NetworkInventoryAction_SOURCE_WORLD, OldItem: w(0), NewItem: w(count)},
				{SourceType: types.NetworkInventoryAction_SOURCE_CONTAINER, WindowId: &window, InventorySlot: 3, OldItem: w(have), NewItem: w(have - count)},
			}}})
		}
		drop(10, 1, "stone")
		drop(10, 1, "stone") // has 9
		drop(9, 1, "diamond")
		drop(9, 10, "stone")
		if n := len(p.loc.World.items()); n != 1 || p.inv.Item(3).Count != 9 {
			t.Errorf("%d dropped, %v left", n, p.inv.Item(3))
		}
		for d := range p.loc.World.items() {
			if d.stack.CustomName() != "Mine" || d.stack.Count != 1 {
				t.Errorf("dropped %v", d.stack)
			}
		}
	})
}

func TestDroppedItems(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir)
	stone, gold := item.Must("stone", 40), item.Must("gold_ingot", 5).WithCustomName("Coin")
	step := func(n int) {
		for range n {
			s.defaultWorld.now++
			s.defaultWorld.tickEntities()
		}
	}
	s.defaultWorld.Wait(func() {
		w := s.defaultWorld
		w.SetBlock(world.BlockPos{X: 20, Y: 6, Z: 20}, block.Of("glass"))
		w.SetBlock(world.BlockPos{X: 30, Y: 4, Z: 30}, block.Of("stone_block_slab"))
		still := &Vec3{}
		onGlass := w.DropItem(Vec3{X: 20.5, Y: 9, Z: 20.5}, stone, still)
		w.DropItem(Vec3{X: 20.7, Y: 13, Z: 20.5}, stone.WithCount(10), still)
		w.DropItem(Vec3{X: 20.7, Y: 18, Z: 20.5}, stone.WithCount(30), still) // together too many
		thrown := w.DropItem(Vec3{X: 18.5, Y: 6.4, Z: 20.5}, gold, &Vec3{X: 0.6})
		w.DropItem(Vec3{X: 0.5, Y: -200, Z: 0.5}, stone, still)
		step(100)
		if len(w.items()) != 3 {
			t.Errorf("%d items", len(w.items()))
		}
		if onGlass.removed || onGlass.pos.Y != 7 || onGlass.stack.Count != 50 {
			t.Errorf("on the glass: %+v", onGlass)
		}
		if thrown.pos.X > 20 || thrown.pos.X < 19 || thrown.pos.Y != 4 {
			t.Errorf("the thrown item is at %v", thrown.pos)
		}

		p := ghost(s, 766, nil)
		p.mode = Survival
		p.loc.Pos = Vec3{X: 20.5, Y: 7, Z: 20.5}
		p.offHand.SetItem(0, stone.WithCount(60))
		for i := range 36 {
			p.inv.SetItem(i, item.Must("dirt", 64))
		}
		p.inv.SetItem(5, stone.WithCount(1))
		step(200) // 50 + 30: 4 into the left hand, 63 into the slot
		left := 0
		for d := range w.items() {
			if d.stack.SameType(stone) {
				left += d.stack.Count
			}
		}
		if p.offHand.Item(0).Count != 64 || p.inv.Item(5).Count != 64 || left != 13 {
			t.Errorf("hand %v, slot %v, %d left", p.offHand.Item(0), p.inv.Item(5), left)
		}
		p.loc.Pos = Vec3{Y: 100}
		thrown.SetPickupDelay(-1)
		thrown.SetLife(-1)
		step(itemLife + 10)
		if len(w.items()) != 1 || thrown.removed {
			t.Errorf("%d items after five minutes", len(w.items()))
		}
		p.inv.Clear()
		p.inv.SetItem(35, gold)
		p.armor.SetItem(1, item.Must("elytra", 1))
		p.enderChest.SetItem(26, item.Must("red_wool", 9))
		p.held = 4
		d, err := loadPlayerData(s.Path, "Alex")
		if err != nil {
			t.Fatal(err)
		}
		d.tag.SetTag(lostItems, nbt.NewList(nbt.NewCompound().SetByte("Count", 1)))
		d.set(p)
		if err := d.save(); err != nil {
			t.Fatal(err)
		}
		forget(p)
	})
	stop(t, s)

	s = start(t, dir)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := s.defaultWorld
		w.Block(world.BlockPos{X: 19, Z: 20})
		if len(w.items()) != 1 {
			t.Fatalf("%d items after a restart", len(w.items()))
		}
		for d := range w.items() {
			if !d.stack.Equal(gold) || d.life != -1 || d.delay != -1 || d.pos.Y != 4 {
				t.Errorf("came back as %+v", d)
			}
		}
		d, err := loadPlayerData(s.Path, "Alex")
		if err != nil {
			t.Fatal(err)
		}
		p := ghost(s, 766, nil)
		d.loadItems(p)
		if !p.inv.Item(35).Equal(gold) || p.armor.Item(1).Name != "minecraft:elytra" || p.offHand.Item(0).Count != 64 ||
			p.enderChest.Item(26).Name != "minecraft:red_wool" || p.held != 4 || d.tag.GetListTag(lostItems).Len() != 1 {
			t.Errorf("the player has %v, %v, %v; held %d", p.inv.Items(), p.armor.Items(), p.offHand.Items(), p.held)
		}
		forget(p)
	})
}
