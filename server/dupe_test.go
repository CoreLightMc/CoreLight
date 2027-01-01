package server

import (
	"testing"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// A changed client may exchange the ingredients in the middle of a request. What is made must have the data of what was used up.
func TestDyeTakesTheRightBox(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		empty := item.Must("undyed_shulker_box", 1)
		full := empty.WithTag("Items", nbt.NewList(item.Must("diamond", 64).Save(0)))
		p.inv.SetItem(0, full)
		p.inv.SetItem(1, empty)
		p.inv.SetItem(2, item.Must("red_dye", 1))
		p.view.flush()
		dye := c.find(item.CraftingTable, "red_shulker_box", item.Ingredient{Name: "minecraft:undyed_shulker_box"})
		use := func(slot int64) types.ItemStackRequestAction {
			i := c.known(hotbar, slot)
			i.StackId = c.next - 2
			return &types.CraftingConsumeInputStackRequestAction{Count: 1, Source: i}
		}
		craft := &types.CraftRecipeStackRequestAction{RecipeId: dye, Repetitions: 1}
		swap := &types.SwapStackRequestAction{Slot1: c.known(hotbar, 0), Slot2: c.known(hotbar, 1)}
		ok := c.ask(craft, swap, use(0), use(2), take(1, at(created, 50, c.next-2), at(hotbar, 5, 0)))
		n := 0
		for _, s := range p.inv.Items() {
			if s.NBT.GetListTag("Items").Len() > 0 {
				n++
			}
		}
		if n != 1 || ok {
			t.Errorf("%d full boxes (accepted: %v): %v", n, ok, p.inv.Items())
		}
	})
}

// A plugin may empty a furnace or a brewing stand while it's asked about them. What it took must not be made into something as well.
func TestMachinesEmptiedByPlugins(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := field(c.p)
		at, stand := pos(8, 64, 10), pos(10, 64, 10)
		w.SetBlock(at, block.Of("furnace"))
		w.SetBlock(stand, block.Of("brewing_stand"))
		b, brew := w.box(at), w.box(stand)
		takes := -1
		On(&Context{Server: s}, Normal, func(e *FurnaceBurnEvent) {
			if takes == slotFuel {
				b.SetItem(slotFuel, item.Stack{})
			}
		})
		On(&Context{Server: s}, Normal, func(e *FurnaceSmeltEvent) {
			if takes != slotFuel {
				b.SetItem(takes, item.Stack{})
			}
		})
		calls := 0
		On(&Context{Server: s}, Normal, func(e *BrewItemEvent) { calls++; brew.SetItem(1, item.Stack{}) })
		run := func(n int) {
			for range n {
				w.tickMachines()
			}
		}
		for _, takes = range []int{slotFuel, slotSmelting, slotSmelted} {
			b.Clear()
			b.machine.(*furnace).left = 0
			b.SetItem(slotSmelting, item.Must("raw_iron", 1))
			b.SetItem(slotFuel, item.Must("coal", 1))
			b.SetItem(slotSmelted, item.Must("iron_ingot", 5))
			run(205)
			if n := b.Item(slotSmelted).Count; takes == slotFuel && (n != 5 || b.Item(slotSmelting).Count != 1) || takes == slotSmelting && n != 5 || takes == slotSmelted && n > 1 {
				t.Errorf("slot %d was emptied: %v", takes, b.Items())
			}
		}
		brew.SetItem(0, item.Must("nether_wart", 1))
		brew.SetItem(1, item.Must("potion", 1))
		brew.SetItem(4, item.Must("blaze_powder", 1))
		run(450)
		if calls == 0 || !brew.Item(1).Empty() {
			t.Errorf("after %d calls the stand has %v", calls, brew.Items())
		}
	})
}

// Things of a plugin that isn't there at the moment must stay where they are.
func TestUnknownItemsStay(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		w := field(p)
		// A block that can't be read makes the item unknown, as with the blocks of a missing plugin.
		gone := item.Must("stone", 7).Save(0).SetString("Name", "other:block")
		gone.SetTag("Block", nbt.NewCompound().SetString("name", "other:block").SetTag("states", nbt.NewCompound()).SetInt("version", 18153475))
		if _, _, err := item.Load(gone); err == nil {
			t.Fatal("the item is known")
		}
		at := pos(8, 64, 10)
		w.SetBlock(at, block.Of("chest"))
		w.SetTile(at, w.tileOf(at, w.Block(at)).SetTag("Items", nbt.NewList(gone.Clone())))
		p.inv.SetItem(0, item.Must("diamond", 5))
		c.click(at, block.North, Vec3{X: 0.5, Y: 0.5})
		if p.view.box == nil {
			t.Fatal("the chest didn't open")
		}
		if c.ask(take(5, c.known(hotbar, 0), c.known(types.ContainerUIIds_LEVEL_ENTITY, 0))) {
			t.Error("something was put in the place of the unknown item")
		}
		if !c.ask(take(5, c.known(hotbar, 0), c.known(types.ContainerUIIds_LEVEL_ENTITY, 1))) {
			t.Error("the slot beside it is refused as well")
		}
		p.view.close()
		w.box(at).store()
		if l := w.Tile(at).GetListTag("Items"); l.Len() != 2 {
			t.Errorf("saved: %v", l)
		}

		frame, jukebox, lectern := pos(6, 65, 10), pos(10, 64, 10), pos(10, 64, 8)
		w.SetBlock(frame, block.Of("frame"))
		w.SetBlock(jukebox, block.Of("jukebox"))
		w.SetBlock(lectern, block.Of("lectern"))
		for at, tag := range map[world.BlockPos]string{frame: "Item", jukebox: "RecordItem", lectern: "book"} {
			w.SetTile(at, w.tileOf(at, w.Block(at)).SetTag(tag, gone.Clone()))
		}
		p.SetHeldItem(item.Stack{})
		p.takeFromFrame(frame, w.Block(frame))
		p.useDecoration(jukebox, w.Block(jukebox))
		p.takeBook(lectern, w.Block(lectern))
		for at, tag := range map[world.BlockPos]string{frame: "Item", jukebox: "RecordItem", lectern: "book"} {
			if w.Tile(at).GetCompoundTag(tag).Len() == 0 {
				t.Errorf("what was in the %s is gone", w.Block(at).Name())
			}
		}
	})
}

func TestCauldronTakesOne(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		w := field(p)
		at := pos(8, 64, 10)
		w.SetBlock(at, block.Of("cauldron").WithInt("fill_level", 6))
		p.SetHeldItem(item.Must("leather_chestplate", 3).WithTag(leatherColor, nbt.Int(5))) // only plugins make such stacks
		p.useCauldron(at, w.Block(at))
		n := 0
		for _, s := range p.inv.Items() {
			n += s.Count
		}
		if n != 3 {
			t.Errorf("3 became %d: %v", n, p.inv.Items())
		}
	})
}

// What an enchanting table offers is for the item that lies on it. A changed client may exchange it in the same request.
func TestOfferIsForOneItem(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		field(p)
		c.table("enchanting_table")
		p.setXP(30, 0)
		p.inv.Clear()
		p.view.table.SetItem(0, item.Must("wooden_sword", 1))
		p.view.table.SetItem(1, item.Must("lapis_lazuli", 10))
		rich := item.Must("diamond_sword", 1).WithEnchantment(item.Sharpness, 5)
		for _, other := range []item.Stack{rich, item.Must("stick", 1), item.Must("diamond_sword", 1)} {
			p.inv.SetItem(3, other)
			p.view.flush()
			thing, powder := types.ContainerUIIds_ENCHANTING_INPUT, types.ContainerUIIds_ENCHANTING_MATERIAL
			for id, o := range p.view.table.offers {
				swapped := c.known(thing, 14)
				swapped.StackId = c.next - 2
				if c.ask(&types.SwapStackRequestAction{Slot1: c.known(thing, 14), Slot2: c.known(hotbar, 3)}, craft(id, 1), use(1, swapped), use(int64(o.cost), c.known(powder, 15)), c.made(1, 5)) {
					t.Errorf("the offer for a wooden sword made %v %v", p.inv.Item(5), p.inv.Item(5).NBT)
				}
			}
		}
	})
}

// When what they are in is broken, they must still be there as soon as their plugin is back.
func TestUnknownItemsOutliveTheirBlock(t *testing.T) {
	s, _ := setup(t, 766)
	defer stop(t, s)
	w := s.defaultWorld
	w.Wait(func() {
		gone := item.Must("stone", 7).Save(3).SetString("Name", "other:block")
		gone.SetTag("Block", nbt.NewCompound().SetString("name", "other:block").SetTag("states", nbt.NewCompound()).SetInt("version", 18153475))
		at := pos(8, 64, 10)
		for name, tag := range map[string]string{"chest": "Items", "furnace": "Items", "jukebox": "RecordItem", "lectern": "book", "frame": "Item"} {
			c := w.column(at.Chunk())
			c.Entities = nil
			w.SetBlock(at, block.Of(name))
			tile := w.tileOf(at, w.Block(at))
			if tag == "Items" {
				tile.SetTag(tag, nbt.NewList(gone.Clone()))
			} else {
				tile.SetTag(tag, gone.Clone())
			}
			if name == "furnace" {
				gone.SetByte("Slot", 1)
				tile.SetTag(tag, nbt.NewList(gone.Clone()))
			}
			w.SetTile(at, tile)
			w.fallApart(at, w.Block(at))
			w.takeEntities(c)
			if len(c.Entities) != 1 {
				t.Errorf("%s: %d things are left in the chunk", name, len(c.Entities))
				continue
			}
			// Now the block is known.
			c.Entities[0].GetCompoundTag("Item").SetString("Name", "minecraft:stone").SetTag("Block", item.Must("stone", 1).Save(-1).GetCompoundTag("Block"))
			before := 0
			for range w.items() {
				before++
			}
			w.takeEntities(c)
			after, n := 0, 0
			for d := range w.items() {
				if after++; d.stack.Name == "minecraft:stone" && d.life < 0 {
					n += d.stack.Count
					d.Remove()
				}
			}
			if n != 7 || after != before+1 || len(c.Entities) != 0 {
				t.Errorf("%s: %d of 7 came back", name, n)
			}
		}
	})
}
