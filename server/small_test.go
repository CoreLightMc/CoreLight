package server

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

var smallVersions = []int64{589, 748, 766, 2259}

func small(t *testing.T, f func(proto int64, c *client, w *World, k checker, use func(at world.BlockPos, s item.Stack))) {
	for _, proto := range smallVersions {
		t.Run(fmt.Sprint(proto), func(t *testing.T) {
			in(t, proto, func(c *client, w *World, k checker) {
				c.p.mode = Survival
				f(proto, c, w, k, func(at world.BlockPos, s item.Stack) {
					c.p.SetHeldItem(s)
					c.click(at, block.Up, onTop)
				})
			})
		})
	}
}

func TestSleeping(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		p, foot := c.p, pos(8, 64, 10)
		use(side(foot, block.Down), item.Must("bed", 1))
		k.is(foot, "bed")
		head, _, ok := w.bedParts(foot, w.Block(foot))
		if !ok || head != pos(8, 64, 11) {
			t.Fatal("the bed is", head, ok)
		}
		w.SetTime(1000)
		use(foot, item.Stack{})
		if p.Sleeping() || p.respawnAt == nil || !p.respawnAt.rest {
			t.Error("by day: sleeping", p.Sleeping(), p.respawnAt)
		}
		w.SetTime(24000 + 14000)
		use(foot, item.Stack{})
		if !p.Sleeping() || !w.Block(foot).Bit("occupied_bit") || !w.Block(head).Bit("occupied_bit") {
			t.Fatal("not asleep")
		}
		m := p.metadata()
		if v := m[types.EntityMetadataProperties_PLAYER_FLAGS].(*types.ByteMetadataProperty); v.GetValue() != 2 {
			t.Error("the flags are", v)
		}
		c.act(types.PlayerAction_STOP_SLEEPING, foot)
		if p.Sleeping() || w.Block(foot).Bit("occupied_bit") {
			t.Error("still asleep")
		}
		use(foot, item.Stack{})
		w.ticks(sleepTicks + 20)
		if p.Sleeping() || w.Time() < 48000 || w.Time() > 48100 {
			t.Error("in the morning: sleeping", p.Sleeping(), "time", w.Time())
		}
		// back to the bed after death
		p.loc.Pos.X = 2.5
		p.Kill()
		p.Respawn()
		if Distance(p.loc.Pos, middle(foot)) > 3 {
			t.Error("came back at", p.loc.Pos)
		}
		d := &playerData{tag: nbt.NewCompound()}
		d.set(p)
		p.respawnAt = nil
		d.loadLife(p)
		if p.respawnAt == nil || !p.respawnAt.rest || p.respawnAt.Block() != head {
			t.Error("saved", p.respawnAt)
		}
		w.SetTime(14000)
		p.loc.Pos = Vec3{X: 8.5, Y: 64, Z: 8.5}
		use(foot, item.Stack{})
		if !p.Sleeping() {
			t.Fatal("not asleep again")
		}
		w.SetBlock(head, block.Air())
		w.Update(head)
		k.is(foot, "air")
		w.ticks(10)
		if p.Sleeping() {
			t.Error("asleep without a bed")
		}
		p.Kill()
		p.Respawn()
		if p.respawnAt != nil {
			t.Error("the bed is gone, but", p.respawnAt)
		}
	})
}

func TestAnchor(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		at := pos(8, 64, 10)
		w.SetBlock(at, block.Of("respawn_anchor"))
		use(at, item.Must("glowstone", 3))
		if w.Block(at).Int("respawn_anchor_charge") != 1 || c.p.HeldItem().Count != 2 {
			t.Error("the anchor has", w.Block(at))
		}
		On(&Context{Server: w.s}, Normal, func(e *PlayerRespawnAnchorUseEvent) { e.Explodes = false })
		use(at, item.Stack{})
		if r := c.p.respawnAt; r == nil || r.Block() != at {
			t.Error("the spawn is", r)
		}
		c.p.Kill()
		c.p.Respawn()
		if w.Block(at).Int("respawn_anchor_charge") != 0 || Distance(c.p.loc.Pos, middle(at)) > 3 {
			t.Error("came back at", c.p.loc.Pos, w.Block(at))
		}
	})
}

func TestCauldronMix(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		p, at := c.p, pos(8, 64, 10)
		w.SetBlock(at, block.Of("cauldron"))
		level := func(n int) {
			t.Helper()
			if l := w.Block(at).Int("fill_level"); l != n {
				t.Error("the level is", l, "not", n)
			}
		}
		use(at, item.Must("water_bucket", 1))
		use(at, item.Must("red_dye", 2))
		if tile := w.Tile(at); uint32(tile.GetInt("CustomColor"))&0xffffff != 0xb02e26 || p.HeldItem().Count != 1 {
			t.Error("dyed", tile.GetInt("CustomColor"), p.HeldItem())
		}
		use(at, item.Must("leather_chestplate", 1))
		if s := p.HeldItem(); uint32(s.NBT.GetInt("customColor"))&0xffffff != 0xb02e26 {
			t.Error("the leather is", s, s.NBT)
		}
		level(5)
		use(at, item.Must("water_bucket", 1))
		level(6)
		red := item.Must("leather_boots", 1).WithTag("customColor", nbt.Int(5))
		use(at, red)
		if s := p.HeldItem(); s.NBT.Has("customColor") {
			t.Error("not washed", s.NBT)
		}
		level(5)
		use(at, item.Must("red_shulker_box", 1).WithCustomName("x"))
		if s := p.HeldItem(); s.Name != "minecraft:undyed_shulker_box" || s.CustomName() != "x" {
			t.Error("the box is", s)
		}
		level(4)
		night := item.Must("potion", 1)
		night.Meta = 5
		use(at, night)
		level(0)
		use(at, night)
		level(2)
		use(at, item.Must("glass_bottle", 1))
		level(0)
		if s := p.HeldItem(); s.Name != "minecraft:potion" || s.Meta != 5 {
			t.Error("got", s)
		}
	})
}

func TestBooks(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		p := c.p
		p.SetHeldItem(item.Must("writable_book", 1))
		edit := func(kind, page, other int64, text, title string) {
			p.handle(&packet.BookEditPacket{Type: kind, InventorySlot: int64(p.held), PageNumber: page, SecondaryPageNumber: other, Text: text, Title: title, Author: "someone else"})
		}
		edit(packet.BookEditPacket_TYPE_REPLACE_PAGE, 0, 0, "one", "")
		edit(packet.BookEditPacket_TYPE_ADD_PAGE, 1, 0, "two", "")
		edit(packet.BookEditPacket_TYPE_SWAP_PAGES, 0, 1, "", "")
		edit(packet.BookEditPacket_TYPE_ADD_PAGE, 1, 0, "x", "")
		edit(packet.BookEditPacket_TYPE_DELETE_PAGE, 1, 0, "", "")
		edit(packet.BookEditPacket_TYPE_REPLACE_PAGE, 60, 0, "far", "")
		edit(packet.BookEditPacket_TYPE_DELETE_PAGE, 60, 0, "", "")
		if got := fmt.Sprint(BookPages(p.HeldItem())); got != "[two one]" {
			t.Error("the pages are", got)
		}
		edit(packet.BookEditPacket_TYPE_SIGN_BOOK, 0, 0, "", "My book")
		book := p.HeldItem()
		if book.Name != "minecraft:written_book" || book.NBT.GetString("title") != "My book" || book.NBT.GetString("author") != p.Name() || len(BookPages(book)) != 2 {
			t.Error("signed", book, book.NBT)
		}
		edit(packet.BookEditPacket_TYPE_REPLACE_PAGE, 0, 0, "changed", "")
		if BookPages(p.HeldItem())[0] != "two" {
			t.Error("a signed book was changed")
		}

		at := pos(8, 64, 10)
		w.SetBlock(at, block.Of("lectern"))
		use(at, book)
		if !p.HeldItem().Empty() || w.Tile(at).GetInt("totalPages") != 2 {
			t.Error("the lectern has", w.Tile(at))
		}
		if n := publicTile(w.Tile(at), proto).GetCompoundTag("book").GetString("Name"); n != "minecraft:written_book" {
			t.Error("the client sees", n)
		}
		p.handle(&packet.LecternUpdatePacket{Page: 1, TotalPages: 2, BlockPosition: netPos(at)})
		p.handle(&packet.LecternUpdatePacket{Page: 9, TotalPages: 2, BlockPosition: netPos(at)})
		if n := w.Tile(at).GetInt("page"); n != 1 {
			t.Error("the page is", n)
		}
		c.act(types.PlayerAction_START_BREAK, at)
		if g := ground(w); g["minecraft:written_book"] != 1 {
			t.Error("dropped", g)
		}
		k.is(at, "lectern")

		shelf := pos(6, 64, 10)
		w.SetBlock(shelf, block.Of("chiseled_bookshelf").WithFacing(block.North))
		p.SetHeldItem(item.Must("book", 3))
		c.click(shelf, block.North, Vec3{X: 0.9, Y: 0.9}) // looking south, the left side is in the east
		c.click(shelf, block.North, Vec3{X: 0.1, Y: 0.1})
		if n := w.Block(shelf).Int("books_stored"); n != 1|1<<5 || p.HeldItem().Count != 1 {
			t.Errorf("the shelf has %b", n)
		}
		p.SetHeldItem(item.Stack{})
		c.click(shelf, block.North, Vec3{X: 0.9, Y: 0.9})
		if n := w.Block(shelf).Int("books_stored"); n != 1<<5 || p.HeldItem().Name != "minecraft:book" {
			t.Errorf("the shelf has %b, the hand %v", n, p.HeldItem())
		}
		sweep(w)
		w.Break(shelf)
		if g := ground(w); g["minecraft:book"] != 1 {
			t.Error("fell out", g)
		}
	})
}

func TestSmallBlocks(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		p := c.p
		for i, name := range []string{"unpowered_repeater", "unpowered_comparator", "noteblock", "bell"} {
			w.SetBlock(pos(6+int32(i), 64, 10), block.Of(name))
		}
		for range 3 {
			use(pos(6, 64, 10), item.Stack{})
			use(pos(7, 64, 10), item.Stack{})
			use(pos(8, 64, 10), item.Stack{})
		}
		if w.Block(pos(6, 64, 10)).Int("repeater_delay") != 3 || !w.Block(pos(7, 64, 10)).Bit("output_subtract_bit") || w.Tile(pos(8, 64, 10)).GetByte("note") != 3 {
			t.Error("the clicks did", w.Block(pos(6, 64, 10)), w.Block(pos(7, 64, 10)), w.Tile(pos(8, 64, 10)))
		}
		rung := 0
		On(&Context{Server: w.s}, Normal, func(*BellRingEvent) { rung++ })
		c.click(pos(9, 64, 10), block.North, Vec3{X: 0.5, Y: 0.5})
		c.click(pos(9, 64, 10), block.East, Vec3{X: 0.5, Y: 0.5})
		if rung != 1 {
			t.Error("the bell rang", rung)
		}

		copper := pos(6, 64, 7)
		for _, step := range [][3]string{{"copper_block", "honeycomb", "waxed_copper"}, {"waxed_copper", "iron_axe", "copper_block"}, {"oxidized_copper", "iron_axe", "weathered_copper"},
			{"exposed_copper", "iron_axe", "copper_block"}, {"exposed_cut_copper_stairs", "honeycomb", "waxed_exposed_cut_copper_stairs"}} {
			w.SetBlock(copper, block.Of(step[0]))
			use(copper, item.Must(step[1], 1))
			k.is(copper, step[2])
		}
		w.SetBlock(copper, block.Of("pumpkin"))
		p.SetHeldItem(item.Must("shears", 1))
		c.click(copper, block.South, Vec3{X: 0.5, Y: 0.5, Z: 1})
		k.is(copper, "carved_pumpkin")
		w.SetBlock(copper, block.Of("composter"))
		for range 7 {
			use(copper, item.Must("cake", 1))
		}
		w.ticks(30)
		sweep(w)
		use(copper, item.Stack{})
		if g := ground(w); g["minecraft:bone_meal"] != 1 || w.Block(copper).Int("composter_fill_level") != 0 {
			t.Error("the composter gave", g, w.Block(copper))
		}
		w.SetBlock(copper, block.Of("dragon_egg"))
		use(copper, item.Stack{})
		k.is(copper, "air")

		p.SetHeldItem(item.Must("goat_horn", 1))
		p.useHeld()
		if p.Cooldown("minecraft:goat_horn") != 140 {
			t.Error("the horn", p.Cooldown("minecraft:goat_horn"))
		}
		p.armor.SetItem(0, item.Must("turtle_helmet", 1))
		p.now = 10
		p.wearing()
		if !p.has(effect.WaterBreathing) {
			t.Error("the turtle shell doesn't help")
		}
	})
}

func TestSponge(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		for x := int32(2); x < 14; x++ {
			for z := int32(2); z < 14; z++ {
				w.set(pos(x, 64, z), block.Of("water"))
			}
		}
		at := pos(8, 65, 8)
		w.SetBlock(at, block.Of("sponge"))
		w.Update(at)
		k.is(at, "wet_sponge")
		n := 0
		for x := int32(2); x < 14; x++ {
			for z := int32(2); z < 14; z++ {
				if w.Block(pos(x, 64, z)) == block.Air() {
					n++
				}
			}
		}
		if n != 65 {
			t.Error("the sponge took", n)
		}
	})
}

func TestPaintingsAndCrystals(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		p := c.p
		for x := int32(6); x < 10; x++ {
			for y := int32(64); y < 68; y++ {
				w.SetBlock(pos(x, y, 11), block.Of("stone"))
			}
		}
		p.SetHeldItem(item.Must("painting", 2))
		c.click(pos(8, 65, 11), block.North, Vec3{X: 0.5, Y: 0.5})
		c.click(pos(8, 65, 11), block.North, Vec3{X: 0.4, Y: 0.5})
		var a *Painting
		for _, e := range w.Entities() {
			if o, ok := e.(*Painting); ok {
				if a != nil {
					t.Error("two in the same place")
				}
				a = o
			}
		}
		if a == nil || a.picture.width != 4 || a.picture.height != 4 || p.HeldItem().Count != 1 {
			t.Fatal("the painting is", a)
		}
		if d := Distance(a.pos, Vec3{X: 8, Y: 66, Z: 10.97}); d > 0.01 {
			t.Error("it hangs at", a.pos)
		}
		b := loadPainting(w, a.save(), Location{}).(*Painting)
		if b.pos != a.pos || b.picture != a.picture {
			t.Error("read back", b)
		}
		for _, pk := range a.addPackets(proto) {
			pk.EncodePayload(protocol.NewWriter(), proto)
		}
		w.SetBlock(pos(6, 64, 11), block.Air())
		w.ticks(25)
		if !a.Removed() || ground(w)["minecraft:painting"]+p.inv.Count(item.Must("painting", 1)) != 2 {
			t.Error("it still hangs", ground(w))
		}

		w.SetBlock(pos(3, 63, 3), block.Of("obsidian"))
		use(pos(3, 63, 3), item.Must("end_crystal", 2))
		use(pos(3, 63, 3), item.Must("end_crystal", 2))
		if p.HeldItem().Count != 2 {
			t.Error("two crystals in one place")
		}
		for _, e := range w.Entities() {
			if e, ok := e.(*EndCrystal); ok {
				p.loc.Pos = Vec3{X: 6.5, Y: 64, Z: 3.5}
				p.loc.Yaw = 90
				before := p.Health()
				p.touchEntity(e, true)
				if !e.Removed() || p.Health() >= before {
					t.Error("the crystal didn't explode")
				}
			}
		}
		k.is(pos(3, 62, 1), "air")
		m := w.SpawnMob("cow", Location{World: w, Pos: Vec3{X: 12.5, Y: 64, Z: 12.5}})
		p.SetHeldItem(item.Must("name_tag", 1).WithCustomName("Bess"))
		p.nameEntity(m)
		if m.NameTag() != "Bess" || !p.HeldItem().Empty() {
			t.Error("the cow is called", m.NameTag())
		}
	})
}

// grid lays things into the crafting table that is open, or takes the last ones away.
func (c *client) grid(list ...item.Stack) {
	for i := range 9 {
		s := item.Stack{}
		if i < len(list) {
			s = list[i]
		}
		c.p.view.table.SetItem(i, s)
	}
}

func (c *client) specialID() int64 {
	for id, r := range c.p.s.recipeBook().forProtocol(c.p.Protocol()).byID {
		if r == nil {
			return id
		}
	}
	c.t.Fatal("no special recipes")
	return 0
}

// makes asks for something out of what lies in the grid, n of it.
func (c *client) makes(id int64, n int64) bool {
	c.t.Helper()
	c.p.inv.Clear()
	actions := []types.ItemStackRequestAction{craft(id, 1)}
	for i, s := range c.p.view.table.Items() {
		if !s.Empty() {
			actions = append(actions, use(1, c.known(ui, int64(32+i))))
		}
	}
	c.next -= 2
	actions = append(actions, take(n, at(created, result, c.next), at(hotbar, 0, 0)))
	c.next += 2
	return c.ask(actions...)
}

func TestSpecialRecipes(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		p := c.p
		c.table("crafting_table")
		id := c.specialID()
		got := func(what string, n int64, list ...item.Stack) item.Stack {
			t.Helper()
			c.grid(list...)
			if !c.makes(id, n) {
				t.Error(what, "wasn't made")
			}
			return p.inv.Item(0)
		}
		m := func(n string) item.Stack { return item.Must(n, 1) }
		if s := got("a pickaxe", 1, m("iron_pickaxe").WithDamage(200), item.Stack{}, m("iron_pickaxe").WithDamage(100)); s.Name != "minecraft:iron_pickaxe" || s.Damage() != 251-51-151-12 {
			t.Error("repaired", s, s.Damage())
		}
		book := NewBook("T", "A", "one")
		if s := got("two books", 2, book, m("writable_book"), m("writable_book")); s.Count != 2 || s.NBT.GetInt("generation") != 1 || BookPages(s)[0] != "one" || p.inv.Count(book) != 1 {
			t.Error("copied", s, s.NBT, p.inv.Count(book))
		}
		flag := m("banner").WithTag("Patterns", nbt.NewList(nbt.NewCompound().SetInt("Color", 1).SetString("Pattern", "bo")))
		if s := got("a banner", 1, m("banner"), flag); !s.SameType(flag) || p.inv.Count(flag) != 2 {
			t.Error("copied", s, p.inv.Count(flag))
		}
		star := got("a star", 1, m("gunpowder"), m("red_dye"), m("lime_dye"), m("gold_nugget"), m("diamond"), m("glowstone_dust"))
		e := star.NBT.GetCompoundTag("FireworksItem")
		if string(e.Get("FireworkColor").(nbt.ByteArray)) != "\x01\x0a" || e.GetByte("FireworkType") != 2 || e.GetByte("FireworkTrail") != 1 || e.GetByte("FireworkFlicker") != 1 {
			t.Error("the star is", star, star.NBT)
		}
		star = got("a fading star", 1, star, m("white_dye"))
		rocket := got("rockets", 3, m("paper"), m("gunpowder"), m("gunpowder"), star, star)
		if f := rocket.NBT.GetCompoundTag("Fireworks"); rocket.Count != 3 || f.GetByte("Flight") != 2 || f.GetListTag("Explosions").Len() != 2 {
			t.Error("the rocket is", rocket, rocket.NBT)
		}
		pot := got("a pot", 1, item.Stack{}, m("brick"), item.Stack{}, m("angler_pottery_sherd"), item.Stack{}, m("brick"), item.Stack{}, m("brick"))
		if l := pot.NBT.GetListTag("sherds"); l.Len() != 4 || l.Values[1].(nbt.String) != "minecraft:angler_pottery_sherd" {
			t.Error("the pot is", pot, pot.NBT)
		}
		c.grid(m("dirt"), m("paper"))
		if c.makes(id, 1) {
			t.Error("made something of dirt")
		}
		c.grid()

		box := m("undyed_shulker_box").WithCustomName("Box")
		c.grid(box, m("red_dye"))
		if proto >= 748 {
			dye := c.find(item.CraftingTable, "red_shulker_box", item.Ingredient{Name: "minecraft:undyed_shulker_box"})
			if !c.makes(dye, 1) || p.inv.Item(0).Name != "minecraft:red_shulker_box" || p.inv.Item(0).CustomName() != "Box" {
				t.Error("the box is", p.inv.Item(0))
			}
		}
		c.grid()
		p.view.close()

		at := pos(12, 64, 12)
		w.SetBlock(pos(12, 63, 12), block.Of("stone"))
		use(pos(12, 63, 12), pot)
		if l := w.Tile(at).GetListTag("sherds"); l.Len() != 4 {
			t.Error("the pot has", w.Tile(at))
		}
		if d := w.drops(at, w.Block(at), item.Stack{}); len(d) != 1 || !d[0].SameType(pot) {
			t.Error("it drops", d)
		}

		p.mode = Survival
		p.loc.Yaw = 0
		p.SetHeldItem(rocket)
		c.click(pos(6, 63, 10), block.Up, onTop)
		rockets := each[*Rocket](w)
		if len(rockets) != 1 || p.HeldItem().Count != 2 {
			t.Fatal("rockets:", rockets)
		}
		for _, pk := range rockets[0].addPackets(proto) {
			pk.EncodePayload(protocol.NewWriter(), proto)
		}
		w.ticks(30)
		if rockets[0].pos.Y < 66 {
			t.Error("the rocket is at", rockets[0].pos)
		}
		w.ticks(30)
		if !rockets[0].Removed() {
			t.Error("the rocket still flies")
		}
		p.gliding = true
		p.armor.SetItem(1, m("elytra"))
		p.SetHeldItem(rocket)
		p.useHeld()
		if r := each[*Rocket](w); len(r) != 1 || r[0].pulls != p {
			t.Error("no boost")
		}
		w.ticks(1)
		if p.motion == (Vec3{}) {
			w.ticks(1)
		}
	})
}

func TestFurnaceXP(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		at := pos(8, 64, 10)
		w.SetBlock(at, block.Of("furnace"))
		b := w.box(at)
		b.SetItem(slotSmelting, item.Must("gold_ore", 3))
		b.SetItem(slotFuel, item.Must("coal", 1))
		for range 650 {
			w.tickMachines()
		}
		f := b.machine.(*furnace)
		if f.xp != 3 || b.Item(slotSmelted).Count != 3 {
			t.Fatal("the furnace has", f.xp, b.Items())
		}
		b.store()
		if w.Tile(at).GetInt("StoredXPInt") != 3 {
			t.Error("saved", w.Tile(at))
		}
		c.p.SetHeldItem(item.Stack{})
		c.click(at, block.North, Vec3{X: 0.5, Y: 0.5})
		c.p.view.windowOpen = true
		if !c.ask(take(1, c.known(types.ContainerUIIds_FURNACE_RESULT, slotSmelted), atEmpty(hotbar, 3))) {
			t.Error("the gold can't be taken")
		}
		if n := len(each[*Orb](w)); f.xp != 0 || n == 0 {
			t.Error("left", f.xp, "orbs", n)
		}
	})
}

func atEmpty(container, slot int64) *types.ItemStackRequestSlotInfo { return at(container, slot, 0) }

func TestBeacon(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		p, at := c.p, pos(8, 66, 11)
		for x := int32(-2); x <= 2; x++ {
			for z := int32(-2); z <= 2; z++ {
				w.SetBlock(at.Add(x, -2, z), block.Of("iron_block"))
				if x*x < 4 && z*z < 4 {
					w.SetBlock(at.Add(x, -1, z), block.Of("gold_block"))
				}
			}
		}
		p.loc.Pos = Vec3{X: 8.5, Y: 66, Z: 9.5}
		p.SetHeldItem(item.Must("beacon", 1))
		c.click(at.Add(0, -1, 0), block.Up, onTop)
		k.is(at, "beacon")
		if n := w.pyramid(at); n != 2 {
			t.Fatal("levels:", n)
		}
		p.SetHeldItem(item.Stack{})
		c.click(at, block.Up, onTop)
		if p.station() != stationBeacon {
			t.Fatal("no window")
		}
		pay := func(first, second int64) bool {
			p.view.table.SetItem(0, item.Must("iron_ingot", 2))
			slot := c.known(types.ContainerUIIds_BEACON_PAYMENT, types.UIInventorySlotOffset_BEACON_PAYMENT)
			return c.ask(&types.BeaconPaymentStackRequestAction{PrimaryEffectId: first, SecondaryEffectId: second}, types.NewDestroyStackRequestAction(1, slot))
		}
		if pay(int64(effect.Strength), 0) || pay(int64(effect.Speed), int64(effect.Regeneration)) {
			t.Error("too much for two levels")
		}
		if !pay(int64(effect.JumpBoost), 0) || p.view.table.Item(0).Count != 1 {
			t.Error("not paid", p.view.table.Item(0))
		}
		w.ticks(3)
		if !p.has(effect.JumpBoost) {
			t.Error("no effect", w.Tile(at))
		}
	})
}

func TestMaps(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
		p := c.p
		s := item.Must("empty_map", 1)
		s.Meta = 2
		p.SetHeldItem(s)
		p.useHeld()
		s = p.HeldItem()
		if s.Name != "minecraft:filled_map" || p.mapOf(s) == nil {
			t.Fatal("the map is", s)
		}
		m := p.mapOf(s)
		if m.x != 0 || m.z != 0 {
			t.Error("the middle is", m.x, m.z)
		}
		p.wantsMap(m.id)
		w.ticks(70)
		if m.pixels[64*mapSize+72]&0xff != 0xff || m.pixels[72*mapSize+66]>>24 == 0 {
			t.Errorf("drawn %x", m.pixels[72*mapSize+66])
		}
		m.markers(p).EncodePayload(protocol.NewWriter(), proto)
		if again := decodeMap(w, m.id, m.encode()); again == nil || again.pixels != m.pixels || again.x != m.x {
			t.Error("not read back")
		}
		c.table("cartography_table")
		chart := func(with string, n int64) item.Stack {
			t.Helper()
			p.inv.Clear()
			p.view.table.SetItem(0, s)
			p.view.table.SetItem(1, item.Must(with, 1))
			ok := c.ask(&types.CraftRecipeOptionalStackRequestAction{FilterStringIndex: -1}, usedUp(c.known(types.ContainerUIIds_CARTOGRAPHY_INPUT, 12)),
				usedUp(c.known(types.ContainerUIIds_CARTOGRAPHY_ADDITIONAL, 13)), take(n, at(created, result, c.next-2), at(hotbar, 0, 0)))
			if !ok {
				t.Error(with, "didn't work")
			}
			return p.inv.Item(0)
		}
		if o := chart("empty_map", 2); o.Count != 2 || mapID(o) != m.id {
			t.Error("copied", o)
		}
		big := p.mapOf(chart("paper", 1))
		if big == nil || big.scale != 1 || big.x != 64 || big.pixels[34*mapSize+36] == 0 {
			t.Error("zoomed", big)
		}
		if l := p.mapOf(chart("glass_pane", 1)); l == nil || !l.locked || l.pixels != m.pixels {
			t.Error("not locked")
		}
	})
}

func usedUp(from *types.ItemStackRequestSlotInfo) types.ItemStackRequestAction {
	return use(1, from)
}

func TestMapsAreSaved(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir)
	var id int64
	s.defaultWorld.Wait(func() {
		m := s.defaultWorld.NewMap(Vec3{}, 2)
		m.pixels[5], id = 0x112233ff, m.id
	})
	stop(t, s)
	s = start(t, dir)
	defer stop(t, s)
	found := make(chan *Map, 1)
	s.defaultWorld.Wait(func() {
		p := ghost(s, 766, func(packet.Packet) {})
		p.findMap(id, "", func(m *Map) { found <- m })
	})
	select {
	case m := <-found:
		if m.pixels[5] != 0x112233ff || m.scale != 2 {
			t.Error("read", m.scale)
		}
	case <-time.After(5 * time.Second):
		t.Error("the map is gone")
	}
}

func TestMoreCommands(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	p := c.p
	run := func(line string) {
		t.Helper()
		s.defaultWorld.Wait(func() { s.Execute(s.Console(), line) })
	}
	run("ban-ip 10.0.0.7 spam")
	if b, ok := s.lists.bannedIP("10.0.0.7"); !ok || b.Reason != "spam" {
		t.Error("not banned", b)
	}
	run("pardon-ip 10.0.0.7")
	if _, ok := s.lists.bannedIP("10.0.0.7"); ok {
		t.Error("still banned")
	}
	run("defaultgamemode creative")
	run("save-off")
	if s.DefaultGameMode() != Creative || !s.noSaving.Load() {
		t.Error("mode", s.DefaultGameMode(), "saving off", s.noSaving.Load())
	}
	run("save-on")
	if s.noSaving.Load() {
		t.Error("saving is still off")
	}

	var errs []string
	c.p.s.defaultWorld.Wait(func() { p.mode = Creative; p.login.Skin = testSkin(t) })
	text, err := os.ReadFile("../docs/TEST.md")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(string(text), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "/") || strings.Contains(line, "example:") || line == "/shop" {
			continue
		}
		n++
		name, _, _ := strings.Cut(line[1:], " ")
		cmd := s.commands.find(name)
		if cmd == nil {
			t.Error("no such command:", line)
			continue
		}
		p.loc.World.Wait(func() {
			if err := cmd.Run(p, SplitArgs(line)[1:]); err != nil {
				errs = append(errs, line+": "+err.Error())
			}
		})
		time.Sleep(30 * time.Millisecond)
	}
	if n < 15 || len(errs) > 0 {
		t.Error(n, "commands,", errs)
	}
}

// A changed client can't get two things for one.
func TestNoCopies(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, use2 func(world.BlockPos, item.Stack)) {
		p := c.p
		c.table("crafting_table")
		id := c.specialID()
		twice := func(what string, n int64, s item.Stack, more ...item.Stack) {
			t.Helper()
			p.inv.Clear()
			c.grid(append([]item.Stack{s}, more...)...)
			c.next -= 2
			made := c.next
			actions := []types.ItemStackRequestAction{craft(id, 1), use(1, c.known(ui, 32)), use(1, c.known(ui, 32))}
			for i := range more {
				actions = append(actions, use(1, c.known(ui, int64(33+i))))
			}
			ok := c.ask(append(actions, take(n, at(created, result, made), at(hotbar, 0, 0)))...)
			c.next += 2
			if ok || !p.inv.Item(0).Empty() {
				t.Error(what, "was made of one", p.inv.Item(0))
			}
		}
		twice("a pickaxe", 1, item.Must("iron_pickaxe", 1).WithDamage(200))
		twice("a book", 1, NewBook("T", "A", "x"), item.Must("writable_book", 1))
		for _, times := range []int64{0, -1, 1 << 40} {
			c.grid(item.Must("paper", 1), item.Must("gunpowder", 1))
			if c.ask(craft(id, times), use(1, c.known(ui, 32)), use(1, c.known(ui, 33))) {
				t.Error("made", times, "times")
			}
		}
	})
}
