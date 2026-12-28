package server

import (
	"slices"
	"testing"
	"time"

	"corelight/block"
	"corelight/item"
	"corelight/nbt"
	"corelight/protocol"
	"corelight/world"
)

// Tests of mistakes that players of the real game have reported.

// A client that wakes up jumps to the last bed position it knows, and it counts its own position differently while it sleeps.
func TestBedPosition(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		p, foot := c.p, pos(8, 64, 10)
		use(side(foot, block.Down), item.Must("bed", 1))
		head, _, _ := w.bedParts(foot, w.Block(foot))
		w.SetTime(14000)
		bed := protocol.EntityMetadataProperties_PLAYER_BED_POSITION
		if _, ok := p.metadata()[bed]; ok {
			t.Error("a bed position while awake")
		}
		var sent []protocol.Packet
		On(&Context{Server: w.s}, Normal, func(e *PacketSendEvent) { sent = append(sent, e.Packet) })
		use(foot, item.Stack{})
		if !p.Sleeping() || blockAt(p.loc.Pos) != head || p.height() != 0.2 {
			t.Fatal("sleeps at", p.loc.Pos, p.height())
		}
		for _, pk := range sent {
			if _, ok := pk.(*protocol.MovePlayerPacket); ok {
				t.Error("the sleeping player was moved, which wakes the client")
			}
		}
		m := p.metadata()
		flags := m[protocol.EntityMetadataProperties_FLAGS2].(*protocol.LongMetadataProperty).GetValue()
		if at, ok := m[bed].(*protocol.BlockPosMetadataProperty); !ok || !at.GetValue().Equals(netPos(head)) || flags&(1<<(protocol.EntityMetadataFlags_SLEEPING-64)) == 0 {
			t.Error("the others don't see the player sleep", m[bed], flags)
		}
		lies := p.loc.Pos
		p.move(Vec3{X: lies.X, Y: lies.Y + 0.2, Z: lies.Z}, 0, 0, 0)
		w.ticks(30)
		if p.loc.Pos != lies || p.dead || p.health != p.maxHealth {
			t.Error("moved while asleep", p.loc.Pos, p.health)
		}
		sent = nil
		w.ticks(sleepTicks)
		if p.Sleeping() || w.Time() < 24000 {
			t.Fatal("still asleep")
		}
		if !solid(w.Block(side(blockAt(p.loc.Pos), block.Down))) || solid(w.Block(blockAt(p.loc.Pos))) || Distance(p.loc.Pos, middle(head)) > 3 {
			t.Error("got up at", p.loc.Pos)
		}
		i := slices.IndexFunc(sent, func(pk protocol.Packet) bool { _, ok := pk.(*protocol.MovePlayerPacket); return ok })
		if i < 0 {
			t.Fatal("the client doesn't know where to go")
		}
		for _, pk := range sent {
			if d, ok := pk.(*protocol.SetActorDataPacket); ok && d.Metadata[bed] != nil && !d.Metadata[bed].(*protocol.BlockPosMetadataProperty).GetValue().Equals(netPos(head)) {
				t.Error("another bed position", d.Metadata[bed])
			}
		}
		up := p.loc.Pos
		p.move(offset(Vec3{X: up.X, Y: up.Y - 6, Z: up.Z}), 0, 0, 0) // where the client thinks it is for a moment
		if p.loc.Pos != up {
			t.Error("went into the ground", p.loc.Pos)
		}
		p.move(offset(up), 0, 0, 0)
		p.move(offset(Vec3{X: up.X, Y: up.Y, Z: up.Z + 0.3}), 0, 0, 0)
		if p.loc.Pos == up {
			t.Error("can't walk after sleeping")
		}
		// a low room, and leaving in bed
		for x := int32(-2); x <= 2; x++ {
			for z := int32(-2); z <= 3; z++ {
				w.SetBlock(foot.Add(x, 1, z), block.Of("stone"))
			}
		}
		p.loc.Pos, p.awaiting = Vec3{X: 8.5, Y: 64, Z: 8.5}, nil
		w.SetTime(14000)
		if !p.sleepIn(head) {
			t.Fatal("not asleep again")
		}
		w.ticks(60)
		if p.health != p.maxHealth {
			t.Error("the ceiling hurts", p.health)
		}
		p.wake(false)
		if blockAt(p.loc.Pos).Y != 64 {
			t.Error("left at", p.loc.Pos)
		}
	})
}

func TestSignAgain(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		p, at := c.p, pos(8, 64, 10)
		var opened []*protocol.OpenSignPacket
		On(&Context{Server: w.s}, Normal, func(e *PacketSendEvent) {
			if pk, ok := e.Packet.(*protocol.OpenSignPacket); ok {
				opened = append(opened, pk)
			}
		})
		text := func(side string) *nbt.Compound { return w.Tile(at).GetCompoundTag(side) }
		write := func(side, s string) {
			p.handle(protocol.BlockActorDataPacket_Create(netPos(at), protocol.NewCacheableNbt(nbt.NewCompound().
				SetTag("FrontText", text("FrontText").Clone()).SetTag("BackText", text("BackText").Clone()).SetTag(side, nbt.NewCompound().SetString("Text", s)))))
		}
		want := func(side, s string) {
			t.Helper()
			if got := text(side).GetString("Text"); got != s {
				t.Errorf("%s says %q, not %q", side, got, s)
			}
		}
		p.loc.Pos, p.loc.Yaw = Vec3{X: 8.5, Y: 64, Z: 8.5}, 0
		use(side(at, block.Down), item.Must("oak_sign", 1))
		write("FrontText", "one")
		use(at, item.Stack{})
		if len(opened) != 2 || !opened[1].IsFront() {
			t.Fatal("not opened again", len(opened))
		}
		write("FrontText", "two")
		want("FrontText", "two")
		write("FrontText", "three")
		want("FrontText", "two")
		p.loc.Pos.Z = 12.5
		use(at, item.Stack{})
		if len(opened) != 3 || opened[2].IsFront() {
			t.Fatal("the back wasn't opened")
		}
		write("BackText", "behind")
		want("BackText", "behind")
		want("FrontText", "two")
		// its look
		p.loc.Pos.Z = 8.5
		use(at, item.Must("red_dye", 2))
		if c := uint32(text("FrontText").GetInt("SignTextColor")); c != 0xffb02e26 || p.HeldItem().Count != 1 || uint32(text("BackText").GetInt("SignTextColor")) != 0xff000000 {
			t.Errorf("the colour is %x, left %v", c, p.HeldItem())
		}
		use(at, item.Must("glow_ink_sac", 1))
		if text("FrontText").GetByte("IgnoreLighting") != 1 || !p.HeldItem().Empty() {
			t.Error("doesn't glow")
		}
		want("FrontText", "two")
		n := len(opened)
		use(at, item.Must("honeycomb", 1))
		use(at, item.Stack{})
		write("FrontText", "waxed")
		want("FrontText", "two")
		if len(opened) != n || w.Tile(at).GetByte("IsWaxed") != 1 {
			t.Error("a waxed sign was opened")
		}
		// one from an old world
		w.SetBlock(at, block.Of("standing_sign"))
		w.putTile(at, nbt.NewCompound().SetString("id", "Sign").SetString("Text", "old"))
		p.mode = Adventure
		use(at, item.Stack{})
		if len(opened) != n {
			t.Error("opened in adventure mode")
		}
		p.mode = Survival
		use(at, item.Stack{})
		want("FrontText", "old")
		write("FrontText", "new")
		want("FrontText", "new")
	})
}

func TestSignFront(t *testing.T) {
	at := pos(0, 64, 0)
	south, north, east, west := Vec3{X: 0.5, Z: 3}, Vec3{X: 0.5, Z: -3}, Vec3{X: 3, Z: 0.5}, Vec3{X: -3, Z: 0.5}
	for i, x := range []struct {
		id          block.ID
		front, back Vec3
	}{
		{block.Of("standing_sign"), south, north},
		{block.Of("standing_sign").WithInt("ground_sign_direction", 4), west, east},
		{block.Of("standing_sign").WithInt("ground_sign_direction", 8), north, south},
		{block.Of("wall_sign").WithInt("facing_direction", 2), north, south},
		{block.Of("wall_sign").WithInt("facing_direction", 3), south, north},
		{block.Of("wall_sign").WithInt("facing_direction", 4), west, east},
		{block.Of("wall_sign").WithInt("facing_direction", 5), east, west},
		{block.Of("oak_hanging_sign").WithInt("facing_direction", 5), east, west},
	} {
		if !signFront(at, x.id, x.front) || signFront(at, x.id, x.back) {
			t.Error("sign", i, x.id, "has its front elsewhere")
		}
	}
}

// The client of a player takes the original of a copy out of the results, instead of waiting for it.
func TestCopyTakesOriginal(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, _ func(world.BlockPos, item.Stack)) {
		p := c.p
		c.table("crafting_table")
		id := c.specialID()
		book, empty := NewBook("T", "A", "one"), item.Must("writable_book", 1)
		try := func(first, second bool, more ...protocol.ItemStackRequestAction) bool {
			t.Helper()
			p.inv.Clear()
			c.grid(book, empty)
			actions := []protocol.ItemStackRequestAction{craft(id, 1), use(1, c.known(ui, 32)), use(1, c.known(ui, 33))}
			made := at(created, result, c.next-2)
			if first {
				actions = append(actions, &protocol.CraftingCreateSpecificResultStackRequestAction{ResultIndex: 0})
			}
			actions = append(actions, take(1, made, at(hotbar, 0, 0)))
			if second {
				actions = append(actions, &protocol.CraftingCreateSpecificResultStackRequestAction{ResultIndex: 1}, take(1, made, at(hotbar, 1, 0)))
			}
			return c.ask(append(actions, more...)...)
		}
		for _, x := range [][2]bool{{true, true}, {false, true}, {true, false}, {false, false}} {
			if !try(x[0], x[1]) || p.inv.Count(book) != 1 || p.inv.Item(0).NBT.GetInt("generation") != 1 || p.inv.Item(1).NBT.GetInt("generation") != 0 {
				t.Error("asked", x, "and got", p.inv.Items()[:3])
			}
		}
		// in any order, and the original back into the grid
		pick := func(i int64) protocol.ItemStackRequestAction {
			return &protocol.CraftingCreateSpecificResultStackRequestAction{ResultIndex: i}
		}
		for i, f := range []func(made *protocol.ItemStackRequestSlotInfo) []protocol.ItemStackRequestAction{
			func(m *protocol.ItemStackRequestSlotInfo) []protocol.ItemStackRequestAction {
				return []protocol.ItemStackRequestAction{pick(1), take(1, m, at(hotbar, 1, 0)), pick(0), take(1, m, at(hotbar, 0, 0))}
			},
			func(m *protocol.ItemStackRequestSlotInfo) []protocol.ItemStackRequestAction {
				return []protocol.ItemStackRequestAction{pick(0), pick(1), take(1, m, at(hotbar, 1, 0))}
			},
			func(m *protocol.ItemStackRequestSlotInfo) []protocol.ItemStackRequestAction {
				return []protocol.ItemStackRequestAction{pick(0), take(1, m, at(hotbar, 0, 0)), pick(1)}
			},
			func(m *protocol.ItemStackRequestSlotInfo) []protocol.ItemStackRequestAction {
				return []protocol.ItemStackRequestAction{pick(0), take(1, m, at(hotbar, 0, 0)), pick(1), take(1, m, at(ui, 32, 0))}
			},
			func(m *protocol.ItemStackRequestSlotInfo) []protocol.ItemStackRequestAction {
				return []protocol.ItemStackRequestAction{pick(1), take(1, m, at(ui, 32, m.StackId)), pick(0), take(1, m, at(hotbar, 0, 0))}
			},
		} {
			p.inv.Clear()
			c.grid(book, empty)
			ok := c.ask(append([]protocol.ItemStackRequestAction{craft(id, 1), use(1, c.known(ui, 32)), use(1, c.known(ui, 33))}, f(at(created, result, c.next-2))...)...)
			copies, originals := 0, 0
			for _, s := range append(p.inv.Items(), p.view.table.Items()...) {
				if s.Name == book.Name && s.NBT.GetInt("generation") == 0 {
					originals += s.Count
				} else if s.Name == book.Name {
					copies += s.Count
				} else if !s.Empty() {
					t.Error("way", i, "left", s)
				}
			}
			if !ok || copies != 1 || originals != 1 {
				t.Error("way", i, ok, "copies", copies, "originals", originals)
			}
		}
		p.view.table.Clear()
		made := at(created, result, c.next-2)
		if try(true, true, &protocol.CraftingCreateSpecificResultStackRequestAction{ResultIndex: 1}, take(1, made, at(hotbar, 2, 0))) {
			t.Error("the original was taken twice")
		}
		if try(true, true, &protocol.CraftingCreateSpecificResultStackRequestAction{ResultIndex: 0}, take(1, made, at(hotbar, 2, 0))) {
			t.Error("the copy was taken twice")
		}
	})
}

// A player who comes from another world mustn't see anything of it, nor fall because the ground isn't there yet.
func TestCleanArrival(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := worlds(t, s, 2)[1]
	var p *Player
	early, there := 0, 0 // how often the client was told to go to its place
	s.defaultWorld.Wait(func() {
		p = ghost(s, 766, func(pk protocol.Packet) {
			if m, ok := pk.(*protocol.MovePlayerPacket); ok && m.Mode == protocol.MovePlayerPacket_MODE_TELEPORT {
				if there++; p.arriving != nil || len(p.stale) > 0 || len(p.known) < 9 {
					early++
				}
			}
		})
		p.orderChunks()
	})
	wait := func(w *World, what string, f func() bool) {
		t.Helper()
		for range 200 {
			ok := false
			if w.Wait(func() { ok = p.in(w) && f() }); ok {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal(what)
	}
	all := len(chunkOffsets(4))
	wait(s.defaultWorld, "no chunks", func() bool { return len(p.known) == all })
	s.defaultWorld.Wait(func() { p.Teleport(w.SpawnLocation()) })
	wait(w, "never arrived", func() bool {
		if p.arriving != nil {
			at := p.loc
			p.move(Vec3{X: at.Pos.X + 1, Y: at.Pos.Y + eyeHeight, Z: at.Pos.Z}, 0, 0, 0)
			if _, ok := p.reach(netPos(at.Block())); ok || p.loc != at {
				t.Error("the client did something in a world that it doesn't show yet")
			}
			return false
		}
		return there == 1
	})
	wait(w, "chunks are missing", func() bool { return len(p.known) == all && !p.hurry })
	// Back and forth, before the chunks have come. In the end all must be there and nothing old.
	w.Wait(func() {
		p.TeleportThen(s.defaultWorld.SpawnLocation(), func() {
			if len(p.stale) != all || p.arriving == nil {
				t.Error(len(p.stale), "chunks of the last world")
			}
			p.TeleportThen(w.SpawnLocation(), func() {
				p.Teleport(Location{Pos: Vec3{X: 1000, Y: 10, Z: 1000}})
				if len(p.arriving.need) != 9 {
					t.Error("waits for", len(p.arriving.need))
				}
			})
		})
	})
	wait(w, "never came back", func() bool { return p.arriving == nil && len(p.known) == all && len(p.stale) == 0 })
	w.Wait(func() {
		if early > 0 || there != 2 || p.loc.Pos.X != 1000 {
			t.Error(early, "of", there, "times too early, now at", p.loc.Pos)
		}
		// Even if the disk hangs, the player arrives at some time.
		p.arriving = &arrival{need: map[world.ChunkPos]struct{}{{X: 9999}: {}}, until: p.now + 3}
	})
	wait(w, "waits forever", func() bool { return p.arriving == nil })
	w.Wait(func() { forget(p) })
}
