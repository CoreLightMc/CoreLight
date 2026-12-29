package server

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// field clears a flat place around the player, who stands at 8.5 64 8.5 and looks south.
func field(p *Player) *World {
	w := p.loc.World
	for x := int32(0); x < 16; x++ {
		for z := int32(0); z < 16; z++ {
			for y := int32(63); y < 72; y++ {
				id := block.Air()
				if y == 63 {
					id = block.Of("grass_block")
				}
				w.set(world.BlockPos{X: x, Y: y, Z: z}, id)
			}
		}
	}
	p.known[world.ChunkPos{}] = struct{}{}
	w.column(world.ChunkPos{}).viewers[p] = struct{}{}
	p.loc = Location{World: w, Pos: Vec3{X: 8.5, Y: 64, Z: 8.5}}
	p.onGround = true
	return w
}

func pos(x, y, z int32) world.BlockPos { return world.BlockPos{X: x, Y: y, Z: z} }

func (c *client) click(at world.BlockPos, face block.Face, hit Vec3) {
	c.p.lastClick = click{}
	c.p.handle(&packet.InventoryTransactionPacket{TrData: &types.UseItemTransactionData{ActionType: types.UseItemTransactionData_ACTION_CLICK_BLOCK,
		BlockPosition: netPos(at), Face: int64(face), HotbarSlot: int64(c.p.held), ClickPosition: hit}})
}

func (c *client) act(action int64, at world.BlockPos) {
	c.p.handle(&packet.PlayerActionPacket{Action: action, BlockPosition: netPos(at), Face: 1})
}

// dig hits a block for some ticks and then says that it's broken.
func (c *client) dig(at world.BlockPos, ticks int) {
	c.act(types.PlayerAction_START_BREAK, at)
	for range ticks {
		c.p.tickBreaking()
	}
	c.act(types.PlayerAction_PREDICT_DESTROY_BLOCK, at)
	c.act(types.PlayerAction_ABORT_BREAK, at)
}

func ground(w *World) map[string]int {
	out := map[string]int{}
	for d := range w.items() {
		out[d.stack.Name] += d.stack.Count
	}
	return out
}

func sweep(w *World) {
	for d := range w.items() {
		d.Remove()
	}
}

func TestPlaceAndBreak(t *testing.T) {
	for _, proto := range []int64{589, 748, 766, 2259} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) { testPlaceAndBreak(t, proto) })
	}
}

func testPlaceAndBreak(t *testing.T, proto int64) {
	s, c := setup(t, proto)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		w := field(p)
		top := Vec3{X: 0.5, Y: 1, Z: 0.5}
		is := func(at world.BlockPos, name string) {
			t.Helper()
			if got := w.Block(at).Name(); got != "minecraft:"+name {
				t.Errorf("%v is %s, not %s", at, got, name)
			}
		}
		p.SetHeldItem(item.Must("stone", 3))
		c.click(pos(8, 63, 10), block.Up, top)
		is(pos(8, 64, 10), "stone")
		c.click(pos(8, 64, 10), block.Up, top)
		is(pos(8, 65, 10), "stone")
		c.click(pos(8, 63, 8), block.Up, top) // where the player stands
		is(pos(8, 64, 8), "air")
		c.click(pos(8, 63, 20), block.Up, top) // too far
		if n := p.HeldItem().Count; n != 1 {
			t.Errorf("%d stones left", n)
		}

		// Stone needs 7.5 seconds by hand and drops nothing.
		c.dig(pos(8, 65, 10), 20)
		is(pos(8, 65, 10), "stone")
		c.dig(pos(8, 65, 10), 150)
		is(pos(8, 65, 10), "air")
		if g := ground(w); len(g) != 0 {
			t.Errorf("stone dropped %v without a pickaxe", g)
		}
		p.SetHeldItem(item.Must("iron_pickaxe", 1))
		c.act(types.PlayerAction_PREDICT_DESTROY_BLOCK, pos(8, 64, 10)) // without hitting it first
		is(pos(8, 64, 10), "stone")
		c.dig(pos(8, 64, 10), 8)
		is(pos(8, 64, 10), "air")
		if g := ground(w); g["minecraft:cobblestone"] != 1 || p.HeldItem().Damage() != 1 {
			t.Errorf("dropped %v, tool %v", g, p.HeldItem().Damage())
		}
		sweep(w)
		w.SetBlock(pos(9, 64, 9), block.Of("bedrock"))
		c.dig(pos(9, 64, 9), 10000)
		is(pos(9, 64, 9), "bedrock")
		w.SetBlock(pos(9, 64, 9), block.Air())

		// A door: two halves, both go with one drop.
		p.SetHeldItem(item.Must("wooden_door", 1))
		c.click(pos(7, 63, 10), block.Up, top)
		is(pos(7, 64, 10), "wooden_door")
		is(pos(7, 65, 10), "wooden_door")
		c.click(pos(7, 65, 10), block.North, top)
		if !w.Block(pos(7, 64, 10)).Open() || !w.Block(pos(7, 65, 10)).Open() {
			t.Error("the door didn't open")
		}
		c.dig(pos(7, 65, 10), 100)
		is(pos(7, 64, 10), "air")
		if g := ground(w); g["minecraft:wooden_door"] != 1 {
			t.Errorf("the door dropped %v", g)
		}
		sweep(w)

		// A torch falls when its wall goes, and so does the one on the ground below a mined block.
		p.SetHeldItem(item.Must("torch", 5))
		w.SetBlock(pos(6, 64, 10), block.Of("dirt"))
		c.click(pos(6, 64, 10), block.North, Vec3{X: 0.5, Y: 0.5})
		c.click(pos(6, 64, 10), block.Up, top)
		is(pos(6, 64, 9), "torch")
		is(pos(6, 65, 10), "torch")
		p.SetHeldItem(item.Stack{})
		c.dig(pos(6, 64, 10), 15)
		is(pos(6, 64, 9), "air")
		is(pos(6, 65, 10), "air")
		if g := ground(w); g["minecraft:torch"] != 2 || g["minecraft:dirt"] != 1 {
			t.Errorf("dropped %v", g)
		}
		sweep(w)

		// Sand falls to the ground.
		w.SetBlock(pos(5, 66, 10), block.Of("stone"))
		w.SetBlock(pos(5, 67, 10), block.Of("sand"))
		w.SetBlock(pos(5, 66, 10), block.Air())
		w.Update(pos(5, 66, 10))
		if len(each[*FallingBlock](w)) != 1 {
			t.Error("the sand doesn't fall")
		}
		w.ticks(20)
		is(pos(5, 64, 10), "sand")

		// Plugins can say no, and change what drops.
		ctx := &Context{Server: s}
		w.SetBlock(pos(9, 64, 10), block.Of("dirt"))
		On(ctx, Normal, func(e *BlockPlaceEvent) { e.Cancel() })
		On(ctx, Normal, func(e *BlockBreakEvent) { e.Drops = []item.Stack{item.Must("diamond", 2)} })
		p.SetHeldItem(item.Must("stone", 3))
		c.click(pos(9, 64, 10), block.Up, top)
		is(pos(9, 65, 10), "air")
		c.dig(pos(9, 64, 10), 20)
		if g := ground(w); g["minecraft:diamond"] != 2 || g["minecraft:dirt"] != 0 || p.HeldItem().Count != 3 {
			t.Errorf("dropped %v", g)
		}
		p.mode = Adventure
		w.SetBlock(pos(9, 64, 10), block.Of("dirt"))
		c.dig(pos(9, 64, 10), 200)
		is(pos(9, 64, 10), "dirt")
	})
}

func TestChests(t *testing.T) {
	for _, proto := range []int64{589, 748, 766, 2259} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) { testChests(t, proto) })
	}
}

func testChests(t *testing.T, proto int64) {
	dir := t.TempDir()
	s := start(t, dir)
	c := &client{t: t}
	const ui = types.ContainerUIIds_LEVEL_ENTITY
	a, b := pos(8, 64, 10), pos(7, 64, 10)
	s.defaultWorld.Wait(func() {
		c.p = ghost(s, proto, func(pk packet.Packet) {
			pk.EncodePayload(protocol.NewWriter(), proto)
			if r, ok := pk.(*packet.ItemStackResponsePacket); ok {
				c.response = r.Responses[len(r.Responses)-1]
			}
		})
		p := c.p
		p.mode = Survival
		w := field(p)
		top := Vec3{X: 0.5, Y: 1, Z: 0.5}
		p.SetHeldItem(item.Must("chest", 2))
		c.click(pos(8, 63, 10), block.Up, top)
		c.click(pos(7, 63, 10), block.Up, top)
		if o, ok := w.partner(a); !ok || o != b {
			t.Fatal("the chests aren't one", w.Tile(a), w.Tile(b))
		}
		p.SetHeldItem(item.Must("diamond", 10))
		c.click(a, block.North, Vec3{X: 0.5, Y: 0.5})
		if p.view.box == nil || len(p.view.box.parts) != 2 {
			t.Fatal("the chest didn't open")
		}
		if !c.ask(take(4, c.known(hotbar, 0), at(ui, 0, 0))) || !c.ask(take(6, c.known(hotbar, 0), at(ui, 53, 0))) {
			t.Error("can't put anything in")
		}
		if c.ask(take(1, c.known(ui, 0), at(ui, 54, 0))) {
			t.Error("there is no slot 54")
		}
		first, second := p.view.box.parts[0], p.view.box.parts[1]
		if first.Item(0).Count != 4 || second.Item(26).Count != 6 {
			t.Error("wrong slots", first.Items(), second.Items())
		}
		p.view.flush()
		p.handle(packet.ContainerClosePacket_Create(p.view.window, 0, false))
		if p.view.box != nil || len(p.view.tracked) != 5 || c.ask(take(1, at(ui, 0, 0), at(hotbar, 3, 0))) {
			t.Error("the chest is still open")
		}
		w.SetBlock(pos(6, 64, 10), block.Of("barrel"))
		w.Container(pos(6, 64, 10)).SetItem(3, item.Must("stick", 7))
	})
	stop(t, s)

	s = start(t, dir)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		c.p = ghost(s, proto, nil)
		p := c.p
		p.mode = Survival
		w := p.loc.World
		p.known[world.ChunkPos{}] = struct{}{}
		p.loc.Pos, p.onGround = Vec3{X: 8.5, Y: 64, Z: 8.5}, true
		n := 0
		for _, at := range []world.BlockPos{a, b} {
			n += w.Container(at).Count(item.Must("diamond", 1))
		}
		if n != 10 || w.Container(pos(6, 64, 10)).Item(3).Count != 7 {
			t.Errorf("%d diamonds after a restart", n)
		}
		// Broken while someone looks into it.
		c.click(a, block.North, Vec3{X: 0.5, Y: 0.5})
		if p.view.box == nil {
			t.Fatal("the chest didn't open")
		}
		had := w.Container(a).Count(item.Must("diamond", 1))
		c.dig(a, 200)
		if g := ground(w); g["minecraft:diamond"] != had || g["minecraft:chest"] != 1 || p.view.box != nil || p.view.windowOpen {
			t.Errorf("dropped %v of %d", g, had)
		}
		if _, ok := w.partner(b); ok || w.Tile(b).Has("pairx") {
			t.Error("the other half thinks it still has a partner")
		}
	})
}

func TestShulker(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		w := field(p)
		at := pos(8, 64, 10)
		p.SetHeldItem(item.Must("red_shulker_box", 1).WithCustomName("Box"))
		c.click(pos(8, 63, 10), block.Up, Vec3{X: 0.5, Y: 1, Z: 0.5})
		inv := w.Container(at)
		if inv == nil {
			t.Fatal("no shulker box:", w.Block(at))
		}
		inv.SetItem(5, item.Must("diamond", 33))
		c.click(at, block.North, Vec3{})
		p.inv.SetItem(4, item.Must("shulker_box", 1))
		if c.ask(take(1, c.known(hotbar, 4), at2(types.ContainerUIIds_SHULKER_BOX, 0))) {
			t.Error("a shulker box in a shulker box")
		}
		p.view.close()
		c.dig(at, 200)
		var box item.Stack
		for d := range w.items() {
			box = d.stack
		}
		if len(w.items()) != 1 || box.Name != "minecraft:red_shulker_box" || box.CustomName() != "Box" {
			t.Fatalf("dropped %v", ground(w))
		}
		sweep(w)
		p.SetHeldItem(box)
		c.click(pos(8, 63, 10), block.Up, Vec3{X: 0.5, Y: 1, Z: 0.5})
		if n := w.Container(at).Item(5).Count; n != 33 || !p.HeldItem().Empty() {
			t.Errorf("%d diamonds after moving the box", n)
		}
	})
}

func at2(container, slot int64) *types.ItemStackRequestSlotInfo { return at(container, slot, 0) }

func TestSign(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		w := field(p)
		at := pos(8, 64, 10)
		write := func(text string) {
			p.handle(packet.BlockActorDataPacket_Create(netPos(at), types.NewCacheableNbt(nbt.NewCompound().
				SetTag("FrontText", nbt.NewCompound().SetString("Text", text)))))
		}
		p.SetHeldItem(item.Must("oak_sign", 1))
		c.click(pos(8, 63, 10), block.Up, Vec3{X: 0.5, Y: 1, Z: 0.5})
		write("Hello\nWorld\n3\n4\n5")
		if got := w.Tile(at).GetCompoundTag("FrontText").GetString("Text"); got != "Hello\nWorld\n3\n4" {
			t.Errorf("the sign says %q", got)
		}
		write("changed")
		if got := w.Tile(at).GetCompoundTag("FrontText").GetString("Text"); got == "changed" {
			t.Error("anyone can change a sign")
		}
	})
}

// Two players go through the same big chest at the same time, with any nonsense they can think of.
func TestChestNoItemsFromNothing(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		r := rand.New(rand.NewPCG(3, 4))
		p := c.p
		w := field(p)
		p.mode = Creative
		q := &client{t: t, p: ghost(s, 748, func(packet.Packet) {})}
		q.p.known[world.ChunkPos{}] = struct{}{}
		q.p.loc = p.loc
		q.p.mode, p.mode = Survival, Survival
		a, b := pos(8, 64, 10), pos(7, 64, 10)
		build := func() {
			for _, at := range []world.BlockPos{a, b} {
				if w.Block(at) == block.Air() {
					w.SetBlock(at, block.Of("chest").WithFacing(block.North))
					w.pair(at)
				}
			}
		}
		build()
		kinds := []item.Stack{item.Must("stone", 1), item.Must("diamond", 1), item.Must("diamond_sword", 1)}
		p.inv.Add(kinds[0].WithCount(300), kinds[1].WithCount(200), kinds[2].WithCount(4))
		q.p.inv.Add(kinds[0].WithCount(300))
		total := func(k item.Stack) (n int) {
			invs := []*Inventory{w.Container(a), w.Container(b)}
			for _, o := range []*Player{p, q.p} {
				invs = append(invs, o.inv, o.offHand, o.cursor, o.grid)
			}
			for _, inv := range invs {
				if inv != nil {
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
		done := 0
		for i := range 40000 {
			who := []*client{c, q}[r.IntN(2)]
			switch r.IntN(60) {
			case 0:
				who.p.handle(packet.ContainerClosePacket_Create(who.p.view.window, 0, false))
			case 1, 2, 3, 4, 5, 6:
				if who.p.view.box == nil {
					who.click([]world.BlockPos{a, b}[r.IntN(2)], block.North, Vec3{X: 0.5, Y: 0.5})
				}
			case 7:
				if r.IntN(20) == 0 {
					p.breaking = nil
					p.breakBlock([]world.BlockPos{a, b}[r.IntN(2)])
					build()
				}
			}
			who.p.view.flush()
			spot := func() *types.ItemStackRequestSlotInfo {
				switch r.IntN(5) {
				case 0, 1:
					return who.known(types.ContainerUIIds_LEVEL_ENTITY, int64(r.IntN(56))-1)
				case 2:
					return who.known(cursor, 0)
				case 3:
					i := who.known(hotbar, int64(r.IntN(9)))
					i.StackId += int64(r.IntN(12) / 11)
					return i
				}
				return who.known(pockets, int64(r.IntN(36)))
			}
			var act types.ItemStackRequestAction = take([]int64{1, 7, 32, 64, 65}[r.IntN(5)], spot(), spot())
			if r.IntN(3) == 0 {
				act = &types.SwapStackRequestAction{Slot1: spot(), Slot2: spot()}
			}
			who.next -= 2
			c.response = nil
			who.p.handle(&packet.ItemStackRequestPacket{Requests: []*types.ItemStackRequest{{RequestId: who.next, Actions: []types.ItemStackRequestAction{act}}}})
			if c.response != nil && c.response.Result == types.ItemStackResponse_RESULT_OK {
				done++
			}
			if i%1000 == 0 {
				for k := range kinds {
					if n := total(kinds[k]); n != want[k] {
						t.Fatalf("round %d: %d x %s became %d", i, want[k], kinds[k].Name, n)
					}
				}
			}
		}
		t.Log(done, "requests were fine")
		if done < 1000 {
			t.Error("too few to say anything")
		}
	})
}

func TestCarries(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := field(c.p)
		w.SetBlock(pos(4, 65, 4), block.Of("stone"))
		w.SetBlock(pos(10, 64, 4), block.Of("oak_fence"))
		for _, e := range []struct {
			at   Vec3
			want bool
		}{{Vec3{X: 8.5, Y: 64, Z: 8.5}, true}, {Vec3{X: 8.5, Y: 65, Z: 8.5}, false}, {Vec3{X: 5.2, Y: 66, Z: 4.5}, true}, {Vec3{X: 5.4, Y: 66, Z: 4.5}, false},
			{Vec3{X: 10.5, Y: 65.5, Z: 4.5}, true}} {
			if got := w.carries(e.at); got != e.want {
				t.Errorf("%v: %v", e.at, got)
			}
		}
	})
}

// Fences of old maps are joined when they are loaded, but that alone is no reason to save the map again.
func TestOldMapsJoin(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir)
	at := []world.BlockPos{pos(4, 70, 4), pos(5, 70, 4), pos(15, 70, 4), pos(16, 70, 4)}
	fence := block.Of("oak_fence")
	s.defaultWorld.Wait(func() {
		w := s.DefaultWorld()
		for _, p := range at {
			w.column(p.Chunk()).SetBlock(uint8(p.X&15), p.Y, uint8(p.Z&15), 0, fence)
		}
	})
	stop(t, s)
	s = start(t, dir)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := s.DefaultWorld()
		var cols []*column
		for _, p := range at {
			cols = append(cols, w.column(p.Chunk()))
		}
		for i, p := range at {
			if got := w.Block(p); got == fence || got.Name() != fence.Name() {
				t.Errorf("%v isn't joined: %v", p, got)
			}
			if cols[i].Changed() || cols[i].OtherChanged {
				t.Errorf("the chunk of %v counts as changed", p)
			}
		}
	})
}

func TestCreativeBreaksOnce(t *testing.T) {
	s, c := setup(t, 748)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := field(c.p)
		c.p.mode = Creative
		for y := int32(64); y < 67; y++ {
			w.SetBlock(pos(8, y, 10), block.Of("sand"))
		}
		c.act(types.PlayerAction_START_BREAK, pos(8, 64, 10))
		c.act(types.PlayerAction_PREDICT_DESTROY_BLOCK, pos(8, 64, 10))
		w.ticks(20)
		if w.Block(pos(8, 65, 10)).Name() != "minecraft:sand" || w.Block(pos(8, 66, 10)) != block.Air() || len(w.items()) != 0 {
			t.Error("not one block was broken", w.Block(pos(8, 65, 10)), w.Block(pos(8, 66, 10)))
		}
	})
}

func TestFallingStackLandsBottomFirst(t *testing.T) {
	s, c := setup(t, 748)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := field(c.p)
		// Both blocks cross their landing height this tick. Supply the upper one first.
		top := w.SpawnFallingBlock(Vec3{X: 8.5, Y: 65.01, Z: 10.5}, block.Of("gravel"))
		bottom := w.SpawnFallingBlock(Vec3{X: 8.5, Y: 64.01, Z: 10.5}, block.Of("sand"))
		if top == nil || bottom == nil {
			t.Error("could not spawn falling stack")
			return
		}
		w.tickFallingBlocks([]*FallingBlock{top, bottom})
		low, high := w.Block(pos(8, 64, 10)), w.Block(pos(8, 65, 10))
		if low != block.Of("sand") || high != block.Of("gravel") || !top.Removed() || !bottom.Removed() || len(w.items()) != 0 {
			t.Errorf("expected sand below gravel with no drops, got %v below %v", low, high)
		}
	})
}
