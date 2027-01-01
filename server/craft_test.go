package server

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

func TestRecipePackets(t *testing.T) {
	for _, proto := range []int64{589, 594, 618, 622, 630, 649, 662, 671, 685, 686, 712, 729, 748, 766, 776, 786, 800, 818, 819, 827, 844, 859, 898, 924, 944, 975, 1001, 2167, 2259} {
		l := gameBook().forProtocol(proto)
		pk := l.packet.(*packet.CraftingDataPacket)
		w := protocol.NewWriter()
		pk.EncodePayload(w, proto)
		trims(proto).EncodePayload(protocol.NewWriter(), proto)
		t.Logf("%d: %d recipes, %d kB: %d shaped, %d shapeless, %d smithing, %d furnace, %d + %d potions", proto, len(l.byID), len(w.Bytes())/1024,
			len(pk.ShapedRecipes), len(pk.ShapelessRecipes), len(pk.SmithingTransformRecipes)+len(pk.SmithingTrimRecipes), len(pk.FurnaceRecipes), len(pk.PotionTypeRecipes), len(pk.PotionContainerRecipes))
		if len(pk.ShapedRecipes) < 700 || len(pk.PotionTypeRecipes) < 100 || len(pk.PotionContainerRecipes) != 2 || len(pk.SmithingTransformRecipes) < 9 {
			t.Error("too few")
		}
	}
}

func TestOwnRecipes(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	before := len(s.Recipes())
	r := &item.Recipe{Station: item.CraftingTable, Width: 1, Input: []item.Ingredient{item.Any("dirt"), item.Tagged("planks")}, Output: []item.Stack{item.Must("diamond", 2)}}
	if err := s.AddRecipe(r); err != nil || len(s.Recipes()) != before+1 {
		t.Fatal(err)
	}
	if err := s.AddRecipe(&item.Recipe{Station: item.CraftingTable, Width: 2, Input: make([]item.Ingredient, 3)}); err == nil {
		t.Error("a bad recipe was taken")
	}
	s.RemoveRecipes(func(o *item.Recipe) bool { return o != r })
	s.RemoveSpecialRecipes()
	if l := s.recipeBook().forProtocol(c.p.Protocol()); len(l.byID) != 1 || l.byID[1] != r || len(gameBook().list) != before {
		t.Errorf("%d recipes left", len(l.byID))
	}
}

const (
	ui     = types.ContainerUIIds_CRAFTING_INPUT
	result = types.UIInventorySlotOffset_CREATED_ITEM_OUTPUT
)

// find looks up the number of a recipe for the client's version, by the first thing it makes and one of the ingredients.
func (c *client) find(station, makes string, of item.Ingredient) int64 {
	c.t.Helper()
	for id, r := range c.p.s.recipeBook().forProtocol(c.p.Protocol()).byID {
		if r == nil || r.Station != station || makes != "" && (len(r.Output) == 0 || r.Output[0].Name != "minecraft:"+makes) {
			continue
		}
		for _, i := range r.Input {
			if i == of {
				return id
			}
		}
	}
	c.t.Errorf("no recipe for %s", makes)
	return 0
}

func craft(id, times int64) types.ItemStackRequestAction {
	return &types.CraftRecipeStackRequestAction{RecipeId: id, Repetitions: times}
}

func use(n int64, from *types.ItemStackRequestSlotInfo) types.ItemStackRequestAction {
	return &types.CraftingConsumeInputStackRequestAction{Count: n, Source: from}
}

func (c *client) made(n int64, slot int64) types.ItemStackRequestAction {
	return take(n, at(created, result, c.next-2), at(hotbar, slot, 0))
}

func (c *client) expect(what string, ok, want bool) {
	c.t.Helper()
	if ok != want {
		c.t.Errorf("%s: %v", what, ok)
	}
}

// table puts a block down and opens it.
func (c *client) table(name string) world.BlockPos {
	c.t.Helper()
	at, w := pos(8, 64, 10), c.p.loc.World
	c.p.CloseWindow()
	c.p.handle(packet.ContainerClosePacket_Create(c.p.view.window, 0, false))
	w.SetBlock(at, block.Of(name))
	held := c.p.HeldItem()
	c.p.SetHeldItem(item.Stack{})
	c.click(at, block.Up, Vec3{Y: 1})
	c.p.SetHeldItem(held)
	if !c.p.view.windowOpen || c.p.view.table == nil && c.p.view.box == nil {
		c.t.Errorf("the %s didn't open", name)
	}
	return at
}

func TestCrafting(t *testing.T) {
	for _, proto := range []int64{589, 748, 766, 2259} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) { testCrafting(t, proto) })
	}
}

func testCrafting(t *testing.T, proto int64) {
	s, c := setup(t, proto)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		field(p)
		planks, sticks := item.Must("oak_planks", 64), item.Must("stick", 1)
		stick := c.find(item.CraftingTable, "stick", item.Tagged("planks"))
		chest := c.find(item.CraftingTable, "chest", item.Tagged("planks"))

		p.handle(&packet.InteractPacket{Action: packet.InteractPacket_ACTION_OPEN_INVENTORY, TargetActorRuntimeId: p.id})
		p.grid.SetItem(0, planks.WithCount(5))
		p.grid.SetItem(2, planks.WithCount(5))
		one := func(n int64) []types.ItemStackRequestAction {
			return []types.ItemStackRequestAction{craft(stick, 1), use(1, c.known(ui, 28)), use(1, c.known(ui, 30)), c.made(n, 0)}
		}
		c.expect("sticks", c.ask(one(4)...), true)
		c.expect("too many sticks", c.ask(one(5)...), false)
		c.expect("sticks left over", c.ask(one(3)...), false)
		c.expect("without using anything", c.ask(craft(stick, 1), c.made(4, 0)), false)
		c.expect("used twice", c.ask(append([]types.ItemStackRequestAction{use(1, c.known(ui, 28))}, one(4)...)...), false)
		c.expect("two recipes", c.ask(append(one(4), one(4)...)...), false)
		c.expect("no recipe", c.ask(craft(999999, 1), c.made(1, 0)), false)
		c.expect("no times", c.ask(&types.CraftRecipeAutoStackRequestAction{RecipeId: stick, Repetitions: 0}), false)
		if p.inv.Count(sticks) != 4 || p.grid.Count(planks) != 8 {
			t.Errorf("%v from %v", p.inv.Item(0), p.grid.Items())
		}
		if proto >= protocol.PROTOCOL_1_21_20 {
			c.expect("three times", c.ask(craft(stick, 3), use(3, c.known(ui, 28)), use(3, c.known(ui, 30)), take(12, at(created, result, c.next-2), c.known(hotbar, 0))), true)
			if p.inv.Count(sticks) != 16 {
				t.Errorf("%v", p.inv.Items())
			}
		}
		// The recipe book takes things straight out of the inventory.
		p.inv.SetItem(9, planks)
		auto := &types.CraftRecipeAutoStackRequestAction{RecipeId: stick, Repetitions: 10}
		c.expect("book", c.ask(auto, use(20, c.known(pockets, 9)), c.made(40, 1)), true)
		c.expect("a chest by hand", c.ask(craft(chest, 1), use(8, c.known(pockets, 9)), c.made(1, 2)), false)
		c.expect("dropped", c.ask(auto, use(20, c.known(pockets, 9)), &types.DropStackRequestAction{Count: 40, Source: at(created, result, c.next-2)}), true)
		if g := ground(p.loc.World); g["minecraft:stick"] != 40 || p.inv.Item(9).Count != 24 {
			t.Errorf("%v on the ground, %v", g, p.inv.Item(9))
		}

		before := p.inv.Count(planks) + p.grid.Count(planks)
		where := c.table("crafting_table")
		if p.inv.Count(planks) != before {
			t.Error("the grid wasn't given back")
		}
		p.inv.Clear()
		grid := p.view.table.Inventory
		for i := range 9 {
			if i != 4 {
				grid.SetItem(i, planks.WithCount(2))
			}
		}
		all := func(n int64) (out []types.ItemStackRequestAction) {
			for i := range int64(9) {
				if i != 4 {
					out = append(out, use(n, c.known(ui, 32+i)))
				}
			}
			return out
		}
		c.expect("chest", c.ask(append(append([]types.ItemStackRequestAction{craft(chest, 1)}, all(1)...), c.made(1, 0))...), true)
		c.expect("a chest of 7 planks", c.ask(append(append([]types.ItemStackRequestAction{craft(chest, 1)}, all(1)[1:]...), c.made(1, 1))...), false)
		honey := c.find(item.CraftingTable, "honey_block", item.Any("honey_bottle"))
		p.inv.SetItem(20, item.Must("honey_bottle", 4))
		c.expect("honey", c.ask(&types.CraftRecipeAutoStackRequestAction{RecipeId: honey, Repetitions: 1}, use(4, c.known(pockets, 20)),
			&types.CraftingCreateSpecificResultStackRequestAction{ResultIndex: 0}, c.made(1, 3)), true)
		if p.inv.Count(item.Must("glass_bottle", 1)) != 4 || p.inv.Count(item.Must("honey_block", 1)) != 1 {
			t.Errorf("honey: %v", p.inv.Items())
		}
		On(&Context{Server: s}, Normal, func(e *CraftItemEvent) { e.Cancel() })
		c.expect("cancelled", c.ask(append(append([]types.ItemStackRequestAction{craft(chest, 1)}, all(1)...), c.made(1, 1))...), false)
		p.loc.World.SetBlock(where, block.Air())
		p.view.watchBox()
		if p.view.windowOpen || p.inv.Count(planks) != 8 || p.inv.Count(item.Must("chest", 1)) != 1 {
			t.Errorf("after the table was broken: %v", p.inv.Items())
		}
	})
}

func TestTables(t *testing.T) {
	for _, proto := range []int64{589, 748, 766, 2259} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) { testTables(t, proto) })
	}
}

func testTables(t *testing.T, proto int64) {
	s, c := setup(t, proto)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		w := field(p)
		put := func(items ...item.Stack) {
			for i, s := range items {
				p.view.table.SetItem(i, s)
			}
			p.inv.Clear()
		}

		c.table("stonecutter_block")
		put(item.Must("stone", 10))
		cut := c.find(item.Stonecutter, "stone_brick_slab", item.Ingredient{Name: "minecraft:stone"})
		in := types.ContainerUIIds_STONECUTTER_INPUT
		c.expect("cut", c.ask(craft(cut, 1), use(1, c.known(in, 3)), c.made(2, 0)), true)
		c.expect("cut in a crafting grid", c.ask(craft(c.find(item.CraftingTable, "stick", item.Tagged("planks")), 1)), false)

		// an anvil
		anvil := c.table("anvil")
		sword := item.Must("diamond_sword", 1)
		first, second := types.ContainerUIIds_ANVIL_INPUT, types.ContainerUIIds_ANVIL_MATERIAL
		combine := func(name string, used int64) bool {
			c.next -= 2
			acts := []types.ItemStackRequestAction{&types.CraftRecipeOptionalStackRequestAction{}, use(1, c.known(first, 1))}
			if used > 0 {
				acts = append(acts, use(used, c.known(second, 2)))
			}
			acts = append(acts, take(1, at(created, result, c.next), at(hotbar, 0, 0)))
			p.handle(&packet.ItemStackRequestPacket{Requests: []*types.ItemStackRequest{{RequestId: c.next, Actions: acts, FilterStrings: []string{name}}}})
			return c.response.Result == types.ItemStackResponse_RESULT_OK
		}
		put(sword.WithDamage(1000), item.Must("diamond", 5))
		p.setXP(3, 0)
		c.expect("too dear", combine("Blade", 3), false)
		p.setXP(10, 0)
		c.expect("wrong number", combine("Blade", 2), false)
		c.expect("repair", combine("Blade", 3), true)
		if got := p.inv.Item(0); got.Damage() != 0 || got.CustomName() != "Blade" || p.level != 6 || p.view.table.Item(1).Count != 2 {
			t.Errorf("repaired %v %v, level %d, left %v", got, got.NBT, p.level, p.view.table.Items())
		}
		put(sword, item.Stack{})
		c.expect("long name", combine(strings.Repeat("x", 51), 0), false)
		c.expect("nothing to do", combine("", 0), false)
		for range 3 {
			w.useAnvil(anvil, true)
		}
		if w.Block(anvil) != block.Air() {
			t.Errorf("worn off to %v", w.Block(anvil))
		}

		// the enchanting table, between shelves
		where := pos(8, 64, 10)
		for x := int32(-2); x <= 2; x++ {
			for y := range int32(2) {
				for _, z := range []int32{-2, 2} {
					w.SetBlock(where.Add(x, y, z), block.Of("bookshelf"))
					w.SetBlock(where.Add(z, y, x), block.Of("bookshelf"))
				}
			}
		}
		if n := w.shelves(where); n != 15 {
			t.Errorf("%d shelves", n)
		}
		c.table("enchanting_table")
		put(sword, item.Must("lapis_lazuli", 5))
		offer := func(cost int) int64 {
			for id, o := range p.view.table.offers {
				if o.cost == cost {
					return id
				}
			}
			t.Errorf("no offer %d in %v", cost, p.view.table.offers)
			return 0
		}
		thing, powder := types.ContainerUIIds_ENCHANTING_INPUT, types.ContainerUIIds_ENCHANTING_MATERIAL
		seed := p.enchantSeed
		p.setXP(29, 0)
		best := offer(3)
		c.expect("level 29", c.ask(craft(best, 1), use(1, c.known(thing, 14)), use(3, c.known(powder, 15)), c.made(1, 0)), false)
		p.setXP(30, 0)
		c.expect("cheap", c.ask(craft(best, 1), use(1, c.known(thing, 14)), use(1, c.known(powder, 15)), c.made(1, 0)), false)
		c.expect("no such offer", c.ask(craft(best+1, 1), use(1, c.known(thing, 14)), use(3, c.known(powder, 15)), c.made(1, 0)), false)
		c.expect("enchant", c.ask(craft(best, 1), use(1, c.known(thing, 14)), use(3, c.known(powder, 15)), c.made(1, 0)), true)
		if got := p.inv.Item(0); len(got.Enchantments()) == 0 || p.level != 27 || p.view.table.Item(1).Count != 2 || p.enchantSeed == seed {
			t.Errorf("enchanted %v %v, level %d", got, got.NBT, p.level)
		}
		for x := int32(-2); x <= 2; x++ {
			for y := range int32(2) {
				for _, z := range []int32{-2, 2} {
					w.SetBlock(where.Add(x, y, z), block.Air())
					w.SetBlock(where.Add(z, y, x), block.Air())
				}
			}
		}

		// the grindstone
		c.table("grindstone")
		put(sword.WithEnchantment(item.Sharpness, 5).WithDamage(1500), sword.WithDamage(1500))
		x, y := types.ContainerUIIds_GRINDSTONE_INPUT, types.ContainerUIIds_GRINDSTONE_ADDITIONAL
		c.expect("grind", c.ask(&types.GrindstoneStackRequestAction{Repetitions: 1}, use(1, c.known(x, 16)), use(1, c.known(y, 17)), c.made(1, 0)), true)
		if got := p.inv.Item(0); got.Damage() != 1562-62-62-78 || len(got.Enchantments()) != 0 {
			t.Errorf("ground %v %v", got, got.NBT)
		}

		// the smithing table
		c.table("smithing_table")
		netherite := c.find(item.SmithingTable, "netherite_sword", item.Any("diamond_sword"))
		put(item.Must("netherite_upgrade_smithing_template", 2), sword.WithEnchantment(item.Sharpness, 5).WithDamage(9), item.Must("netherite_ingot", 2))
		a, b, d := types.ContainerUIIds_SMITHING_TABLE_TEMPLATE, types.ContainerUIIds_SMITHING_TABLE_INPUT, types.ContainerUIIds_SMITHING_TABLE_MATERIAL
		smith := func(id, slot int64) bool {
			return c.ask(craft(id, 1), use(1, c.known(a, 53)), use(1, c.known(b, 51)), use(1, c.known(d, 52)), c.made(1, slot))
		}
		c.expect("upgrade", smith(netherite, 0), true)
		c.expect("upgrade of nothing", smith(netherite, 1), false)
		if got := p.inv.Item(0); got.Name != "minecraft:netherite_sword" || got.Enchantment(item.Sharpness) != 5 || got.Damage() != 9 || p.view.table.Item(0).Count != 1 {
			t.Errorf("upgraded %v %v", got, got.NBT)
		}
		trim := c.find(item.SmithingTable, "", item.Tagged("trimmable_armors"))
		put(item.Must("sentry_armor_trim_smithing_template", 1), item.Must("iron_helmet", 1), item.Must("gold_ingot", 1))
		c.expect("trim", smith(trim, 0), true)
		if tag := p.inv.Item(0).NBT.GetCompoundTag("Trim"); tag.GetString("Pattern") != "sentry" || tag.GetString("Material") != "gold" {
			t.Errorf("trim %v", tag)
		}

		// the loom
		c.table("loom")
		put(item.Must("banner", 3), item.Must("red_dye", 3), item.Stack{})
		f, g := types.ContainerUIIds_LOOM_INPUT, types.ContainerUIIds_LOOM_DYE
		c.expect("weave", c.ask(&types.LoomStackRequestAction{PatternId: "mc", Repetitions: 1}, use(1, c.known(f, 9)), use(1, c.known(g, 10)), c.made(1, 0)), true)
		c.expect("a creeper without the drawing", c.ask(&types.LoomStackRequestAction{PatternId: "cre", Repetitions: 1}, use(1, c.known(f, 9)), use(1, c.known(g, 10)), c.made(1, 1)), false)
		if l := p.inv.Item(0).NBT.GetListTag("Patterns"); l.Len() != 1 || l.Values[0].(*nbt.Compound).GetInt("Color") != 1 {
			t.Errorf("banner %v", p.inv.Item(0).NBT)
		}
	})
}

func TestFurnace(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		w := field(p)
		at := c.table("furnace")
		facing := w.Block(at).Property("minecraft:cardinal_direction")
		b := w.box(at)
		p.inv.SetItem(0, item.Must("raw_iron", 10))
		p.inv.SetItem(1, item.Must("coal", 2))
		in, fuel, out := types.ContainerUIIds_FURNACE_INGREDIENT, types.ContainerUIIds_FURNACE_FUEL, types.ContainerUIIds_FURNACE_RESULT
		c.expect("iron as fuel", c.ask(take(1, c.known(hotbar, 0), c.known(fuel, 1))), false)
		c.expect("put in", c.ask(take(10, c.known(hotbar, 0), c.known(in, 0))), true)
		c.expect("fuel", c.ask(take(2, c.known(hotbar, 1), c.known(fuel, 1))), true)
		c.expect("into the result", c.ask(take(1, c.known(in, 0), c.known(out, 2))), false)
		run := func(n int) {
			for range n {
				w.tickMachines()
			}
		}
		run(1)
		if w.Block(at).Name() != "minecraft:lit_furnace" || w.Block(at).Property("minecraft:cardinal_direction") != facing || b.Item(1).Count != 1 {
			t.Errorf("%v with %v", w.Block(at), b.Items())
		}
		run(198)
		if !b.Item(2).Empty() {
			t.Error("done too early")
		}
		run(1)
		if got := b.Item(2); got.Name != "minecraft:iron_ingot" || got.Count != 1 || b.Item(0).Count != 9 {
			t.Errorf("smelted %v", b.Items())
		}
		run(50)
		// what it was doing is saved
		b.store()
		if tag := w.Tile(at); tag.GetShort("CookTime") != 50 || tag.GetShort("BurnTime") != 1600-250 || tag.GetListTag("Items").Len() != 3 {
			t.Errorf("saved %v", tag)
		}
		p.CloseWindow()
		col := w.chunks[at.Chunk()]
		delete(col.boxes, at)
		clear(w.machines)
		w.wake(col)
		run(150)
		if b = w.box(at); b.Item(2).Count != 2 {
			t.Errorf("after loading: %v", b.Items())
		}
		run(1600)
		if b.Item(2).Count != 10 || !b.Item(0).Empty() || b.Item(1).Count != 0 {
			t.Errorf("at the end: %v", b.Items())
		}
		run(3000)
		if w.Block(at).Name() != "minecraft:furnace" || len(w.machines) != 0 {
			t.Errorf("still burning: %v", w.Block(at))
		}
		c.table("furnace")
		b = w.box(at)
		b.SetItem(2, item.Must("iron_ingot", 10))
		c.p.inv.Clear()
		c.expect("half of the result", c.ask(take(5, c.known(out, 2), c.known(hotbar, 0))), true)
		b.SetItem(0, item.Must("sand", 1))
		b.SetItem(1, item.Must("lava_bucket", 1))
		b.SetItem(2, item.Stack{})
		run(200)
		if b.Item(1).Name != "minecraft:bucket" || b.Item(2).Name != "minecraft:glass" {
			t.Errorf("with lava: %v", b.Items())
		}
		if got := item.PickBlock(w.Block(at), 1); got.Name != "minecraft:furnace" {
			t.Errorf("a burning furnace is %v", got)
		}
		sweep(w)
		c.p.mode = Survival
		drops := append(w.drops(at, w.Block(at), item.Must("iron_pickaxe", 1)), w.contents(at, w.Block(at))...)
		if len(drops) != 3 {
			t.Errorf("leaves %v", drops)
		}

		// brewing: water and nether wart, then gunpowder
		c.table("brewing_stand")
		b = w.box(at)
		water := item.Must("potion", 1)
		b.SetItem(1, water)
		b.SetItem(3, water)
		b.SetItem(0, item.Must("nether_wart", 1))
		run(5)
		if w.Block(at).Property("brewing_stand_slot_a_bit") != nbt.Byte(1) || w.Block(at).Property("brewing_stand_slot_b_bit") != nbt.Byte(0) {
			t.Errorf("bottles don't show: %v", w.Block(at))
		}
		b.SetItem(4, item.Must("blaze_powder", 2))
		run(399)
		if b.Item(1).Meta != 0 {
			t.Error("brewed too early")
		}
		run(1)
		if b.Item(1).Meta != 4 || b.Item(3).Meta != 4 || !b.Item(0).Empty() || b.Item(4).Count != 1 {
			t.Errorf("brewed %v", b.Items())
		}
		b.SetItem(0, item.Must("gunpowder", 3))
		run(400)
		if b.Item(1).Name != "minecraft:splash_potion" || b.Item(1).Meta != 4 || b.Item(0).Count != 2 || b.Item(4).Count != 1 {
			t.Errorf("brewed %v", b.Items())
		}
	})
}

// Whatever is asked for at a crafting table, the wood must stay the same: a chest is 8 planks, a stick is half of one.
func TestNoWoodFromNothing(t *testing.T) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p, r := c.p, rand.New(rand.NewPCG(3, 4))
		w := field(p)
		c.table("crafting_table")
		stick, chest := c.find(item.CraftingTable, "stick", item.Tagged("planks")), c.find(item.CraftingTable, "chest", item.Tagged("planks"))
		worth := map[string]int{"minecraft:oak_planks": 2, "minecraft:birch_planks": 2, "minecraft:stick": 1, "minecraft:chest": 16}
		total := func() (n int) {
			for _, inv := range []*Inventory{p.inv, p.cursor, p.grid, p.view.table.Inventory} {
				for _, s := range inv.Items() {
					n += worth[s.Name] * s.Count
				}
			}
			for d := range w.items() {
				n += worth[d.stack.Name] * d.stack.Count
			}
			return n
		}
		p.inv.Add(item.Must("oak_planks", 640), item.Must("birch_planks", 640))
		want, done, made := total(), 0, 0
		somewhere := func() *types.ItemStackRequestSlotInfo {
			switch r.IntN(6) {
			case 0, 1:
				return c.known(ui, 32+int64(r.IntN(9)))
			case 2:
				i := c.known(created, result)
				i.StackId = c.next - 2
				return i
			case 3:
				return c.known(cursor, 0)
			}
			return c.known(pockets, int64(r.IntN(36)))
		}
		planks := func() *types.ItemStackRequestSlotInfo {
			for range 20 {
				if n := r.IntN(36); strings.HasSuffix(p.inv.Item(n).Name, "planks") {
					return c.known(pockets, int64(n))
				}
			}
			return somewhere()
		}
		for range 40000 {
			var a []types.ItemStackRequestAction
			if r.IntN(3) > 0 {
				times := int64(1 + r.IntN(4))
				id, needs, gives := stick, 2*times, 4*times
				if r.IntN(3) == 0 {
					id, needs, gives = chest, 8*times, times
				}
				if r.IntN(2) == 0 {
					a = append(a, craft(id, times))
				} else {
					a = append(a, &types.CraftRecipeAutoStackRequestAction{RecipeId: id, Repetitions: times})
				}
				a = append(a, use(needs, planks()), take(gives, at(created, result, c.next-2), somewhere()))
			}
			for range r.IntN(3) {
				var x types.ItemStackRequestAction
				switch n := int64(1 + r.IntN(8)); r.IntN(6) {
				case 0:
					x = use(n, somewhere())
				case 1:
					x = craft([]int64{stick, chest}[r.IntN(2)], n)
				case 2:
					x = &types.CraftingCreateSpecificResultStackRequestAction{ResultIndex: int64(r.IntN(3)) - 1}
				case 3:
					x = &types.SwapStackRequestAction{Slot1: somewhere(), Slot2: somewhere()}
				default:
					x = take(n, somewhere(), somewhere())
				}
				a = slices.Insert(a, r.IntN(len(a)+1), x)
			}
			if len(a) > 0 && c.ask(a...) {
				if done++; len(a) > 1 {
					if _, ok := a[0].(*types.TakeStackRequestAction); !ok {
						made++
					}
				}
			}
			if now := total(); now != want {
				t.Errorf("the wood went from %d to %d with %d actions: %v", want, now, len(a), a)
				return
			}
		}
		t.Log(done, "requests were fine,", made, "of them made something")
		if made < 200 {
			t.Error("too few to say anything")
		}
	})
}
