package server

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

const chestUI = types.ContainerUIIds_LEVEL_ENTITY

func (c *client) seen() { c.p.handle(packet.NetworkStackLatencyPacket_Response(0)) }

func (c *client) closeWindow() {
	c.p.handle(packet.ContainerClosePacket_Create(c.p.view.window, 0, false))
}

func TestChestMenu(t *testing.T) {
	for _, proto := range []int64{589, 766, 2259} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) { testChestMenu(t, proto) })
	}
}

func testChestMenu(t *testing.T, proto int64) {
	s, c := setup(t, proto)
	defer stop(t, s)
	var blocks []*packet.UpdateBlockPacket
	opened, forms := 0, 0
	s.defaultWorld.Wait(func() {
		On(&Context{Server: s}, Normal, func(e *PacketSendEvent) {
			switch pk := e.Packet.(type) {
			case *packet.UpdateBlockPacket:
				blocks = append(blocks, pk)
			case *packet.ContainerOpenPacket:
				opened++
			case *packet.ModalFormRequestPacket:
				forms++
			}
		})
		p := c.p
		field(p)
		p.mode = Survival
		diamond, stone := item.Must("diamond", 3), item.Must("stone", 10)
		p.inv.SetItem(0, stone)
		closed, clicked := 0, []int{}
		m := NewChestMenu("Shop", 54)
		m.OnClose = func(o *Player) { closed++ }
		m.Button(13, diamond, func(k *Click) {
			clicked = append(clicked, k.Slot)
			if k.Player != p || k.Menu != m || k.Item.Count != 3 {
				t.Errorf("click %+v", k)
			}
		})
		m.SetItem(40, stone)
		if !p.OpenMenu(m) || p.view.windowOpen || opened != 0 {
			t.Error("it must wait for the client")
			return
		}
		if len(blocks) != 2 || blocks[0].BlockRuntimeId != p.blockID(block.Of("chest")) || len(m.Viewers()) != 1 {
			t.Errorf("blocks %v", blocks)
			return
		}
		c.seen()
		if !p.view.windowOpen || opened != 1 {
			t.Error("it didn't open")
			return
		}
		p.view.flush()

		// Nothing can be moved.
		for _, slot := range []int64{13, 40} {
			if c.ask(take(1, c.known(chestUI, slot), at(hotbar, 5, 0))) {
				t.Error("taken from", slot)
			}
			p.view.flush()
		}
		if c.ask(take(1, c.known(hotbar, 0), at(chestUI, 5, 0))) || c.ask(&types.SwapStackRequestAction{Slot1: c.known(hotbar, 0), Slot2: c.known(chestUI, 13)}) {
			t.Error("something was put in")
		}
		p.view.flush()
		if !slices.Equal(clicked, []int{13, 13}) || m.Count(diamond) != 3 || m.Count(stone) != 10 || p.inv.Count(stone) != 10 || p.inv.Count(diamond) != 0 {
			t.Errorf("clicks %v, menu %v", clicked, m.Items())
		}
		if !c.ask(take(1, c.known(hotbar, 0), at(hotbar, 5, 0))) {
			t.Error("the player's own items are stuck")
		}

		// With OnClick, what the plugin allows.
		m.OnClick = func(k *Click) {
			if k.Slot == 40 && k.New.Count < k.Item.Count {
				k.Allow()
			}
		}
		p.view.flush()
		if !c.ask(take(4, c.known(chestUI, 40), at(hotbar, 6, 0))) || m.Item(40).Count != 6 || p.inv.Item(6).Count != 4 {
			t.Error("it couldn't be taken")
		}
		if c.ask(take(1, c.known(hotbar, 6), c.known(chestUI, 40))) {
			t.Error("it could be put back")
		}

		// A form that is sent with closing waits until the client is done.
		blocks = nil
		p.CloseWindow()
		p.SendForm(&Menu{Title: "x"})
		p.readMail(&p.loc.World.loop)
		if closed != 1 || len(m.Viewers()) != 0 || len(blocks) != 2 || blocks[0].BlockRuntimeId == p.blockID(block.Of("chest")) {
			t.Errorf("closed %d times, blocks %v", closed, blocks)
		}
		if forms != 0 {
			t.Error("the form came too early")
		}
		c.closeWindow()
		if forms != 1 || p.view.closing {
			t.Error("the form didn't come")
		}

		// One menu after the other, from a click.
		small := NewChestMenu("Small", 5)
		m.Button(0, stone, func(k *Click) { k.Player.OpenMenu(small) })
		p.OpenMenu(m)
		c.seen()
		p.view.flush()
		if c.ask(take(1, c.known(chestUI, 0), at(hotbar, 8, 0))) {
			t.Error("taken")
		}
		if p.view.menu != nil || !p.view.closing || closed != 2 || len(small.Viewers()) != 1 {
			t.Error("the second menu doesn't wait")
		}
		c.closeWindow()
		c.seen()
		if p.view.menu == nil || p.view.menu.ChestMenu != small || p.view.windowType != types.WindowTypes_HOPPER {
			t.Error("the second menu isn't open")
		}

		// The client says it couldn't open it: it's tried again, but not for ever.
		for range 2 {
			p.handle(packet.ContainerClosePacket_Create(types.ContainerIds_NONE, 0, false))
			if p.view.menu == nil {
				t.Error("given up too early")
				return
			}
			c.seen()
		}
		p.handle(packet.ContainerClosePacket_Create(types.ContainerIds_NONE, 0, false))
		if p.view.menu != nil || len(small.Viewers()) != 0 {
			t.Error("still trying")
		}

		// A client that never says that it has seen the blocks.
		p.OpenMenu(small)
		for range 3 * TicksPerSecond {
			p.now++
			p.checkWaits()
		}
		if !p.view.windowOpen {
			t.Error("it waits for ever")
		}
		c.closeWindow()

		// A menu that can't be closed: it comes back each time, but not when something else is opened.
		var stubborn *ChestMenu
		stubborn = NewChestMenu("Stay", 27)
		stubborn.OnClose = func(p *Player) { p.OpenMenu(stubborn) }
		p.OpenMenu(stubborn)
		c.seen()
		c.closeWindow()
		c.seen()
		if !p.view.windowOpen || len(stubborn.Viewers()) != 1 {
			t.Error("it didn't come back")
		}
		p.OpenMenu(small)
		c.closeWindow()
		c.seen()
		if len(stubborn.Viewers()) != 0 || len(small.Viewers()) != 1 || p.view.menu.ChestMenu != small {
			t.Error("the wrong menu is open")
		}
		stubborn.OnClose = nil

		// Dying closes it, and then none can be opened.
		p.die()
		if len(small.Viewers()) != 0 || p.OpenMenu(small) {
			t.Error("a menu for the dead")
		}
	})
}

// Two players do whatever they like with a menu that lets items through, while it's opened and closed.
func TestMenuNoItemsFromNothing(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		r := rand.New(rand.NewPCG(5, 6))
		p := c.p
		w := field(p)
		q := &client{t: t}
		q.p = ghost(s, 748, func(pk packet.Packet) {
			if r, ok := pk.(*packet.ItemStackResponsePacket); ok {
				q.response = r.Responses[len(r.Responses)-1]
			}
		})
		q.p.known[world.ChunkPos{}] = struct{}{}
		q.p.loc = p.loc
		q.p.mode, p.mode = Survival, Survival
		kinds := []item.Stack{item.Must("stone", 1), item.Must("diamond", 1), item.Must("diamond_sword", 1)}
		m := NewChestMenu("Trade", 27)
		m.OnClick = func(k *Click) {
			if r.IntN(4) > 0 {
				k.Allow()
			}
			switch r.IntN(200) {
			case 0:
				k.Player.CloseWindow()
			case 1:
				k.Player.OpenMenu(m)
			}
		}
		p.inv.Add(kinds[0].WithCount(300), kinds[1].WithCount(200), kinds[2].WithCount(4))
		m.Add(kinds[0].WithCount(100))
		total := func(k item.Stack) (n int) {
			n = m.Count(k)
			for _, o := range []*Player{p, q.p} {
				for _, inv := range []*Inventory{o.inv, o.offHand, o.cursor, o.grid} {
					n += inv.Count(k)
				}
			}
			for d := range w.items() {
				if d.stack.SameType(k) {
					n += d.stack.Count
				}
			}
			return n
		}
		var want []int
		for _, k := range kinds {
			want = append(want, total(k))
		}
		done, both := 0, 0
		for i := range 30000 {
			who := []*client{c, q}[r.IntN(2)]
			if v := who.p.view; v.menu == nil && !v.closing {
				who.p.OpenMenu(m)
			}
			switch r.IntN(40) {
			case 0:
				who.closeWindow()
			case 1, 2, 3, 4, 5, 6, 7, 8:
				who.seen()
			}
			who.p.view.flush()
			somewhere := func() *types.ItemStackRequestSlotInfo {
				if r.IntN(2) == 0 {
					return who.known(chestUI, int64(r.IntN(29))-1)
				}
				return who.known([]int64{hotbar, pockets, cursor}[r.IntN(3)], int64(r.IntN(36)))
			}
			var a types.ItemStackRequestAction
			switch r.IntN(4) {
			case 0:
				a = &types.SwapStackRequestAction{Slot1: somewhere(), Slot2: somewhere()}
			case 1:
				a = &types.DropStackRequestAction{Count: int64(r.IntN(5)), Source: somewhere()}
			default:
				a = take(int64(r.IntN(40)), somewhere(), somewhere())
			}
			if who.ask(a) {
				done++
			}
			if len(m.Viewers()) == 2 {
				both++
			}
			for j, k := range kinds {
				if n := total(k); n != want[j] {
					t.Errorf("step %d: %d of %s, there were %d", i, n, k.Name, want[j])
					return
				}
			}
		}
		if done < 1000 || both < 1000 {
			t.Errorf("only %d requests worked, %d with both looking", done, both)
		}
	})
}
