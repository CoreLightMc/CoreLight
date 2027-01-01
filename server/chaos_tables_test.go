package server

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"corelight/block"
	"corelight/item"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// worth counts things by what they are made of, so that nothing a table makes may be worth more than what went into it.
func worth(now map[string]int, s item.Stack) {
	if s.Empty() {
		return
	}
	n := strings.TrimPrefix(s.Name, "minecraft:")
	count := s.Count
	switch {
	case n == "netherite_sword":
		n = "diamond_sword"
	case n == "enchanted_book":
		n = "book"
	case n == "empty_map", n == "filled_map", n == "paper":
		n = "map"
	case n == "stone":
		n, count = "stone_brick_slab", 2*count
	case isShulker(n):
		n = "shulker_box"
	}
	now[n] += count
	if s.NBT.Has("Mark") { // nothing may get the data of another thing that still has it
		now["marks"] += s.Count
	}
	for _, v := range listOf(s.NBT.GetListTag("Items")) {
		if t, ok := v.(*nbt.Compound); ok {
			if in, _, err := item.Load(t); err == nil {
				now["in boxes"] += in.Count * s.Count
			}
		}
	}
}

func listOf(l *nbt.List) []nbt.Tag {
	if l == nil {
		return nil
	}
	return l.Values
}

// TestChaosTables has a player with a changed client work at all tables: with right requests, and with right ones that have something
// else in the middle. Nothing may become more, and what is refused may change nothing.
func TestChaosTables(t *testing.T) {
	seeds, rounds := 2, 4000
	if n, err := strconv.Atoi(os.Getenv("CORELIGHT_CHAOS")); err == nil {
		seeds, rounds = n, 30000
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { chaosTables(t, uint64(seed), rounds) })
	}
}

func chaosTables(t *testing.T, seed uint64, rounds int) {
	s, c := setup(t, 766)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		r := rand.New(rand.NewPCG(seed, 99))
		p, w := c.p, field(c.p)
		mark := func(s item.Stack) item.Stack { return s.WithTag("Mark", nbt.Int(1)) }
		sword := item.Must("diamond_sword", 1)
		// what the tables take, slot by slot
		type kind struct {
			block string
			ids   []int64
			takes []string
		}
		kinds := []kind{
			{"anvil", []int64{types.ContainerUIIds_ANVIL_INPUT, types.ContainerUIIds_ANVIL_MATERIAL}, []string{"sword book shulker", "sword book diamond"}},
			{"enchanting_table", []int64{types.ContainerUIIds_ENCHANTING_INPUT, types.ContainerUIIds_ENCHANTING_MATERIAL}, []string{"sword book", "lapis"}},
			{"grindstone", []int64{types.ContainerUIIds_GRINDSTONE_INPUT, types.ContainerUIIds_GRINDSTONE_ADDITIONAL}, []string{"sword book", "sword book"}},
			{"smithing_table", []int64{types.ContainerUIIds_SMITHING_TABLE_TEMPLATE, types.ContainerUIIds_SMITHING_TABLE_INPUT, types.ContainerUIIds_SMITHING_TABLE_MATERIAL},
				[]string{"template", "sword", "netherite_ingot"}},
			{"loom", []int64{types.ContainerUIIds_LOOM_INPUT, types.ContainerUIIds_LOOM_DYE, types.ContainerUIIds_LOOM_MATERIAL}, []string{"banner", "dye", "nothing"}},
			{"cartography_table", []int64{types.ContainerUIIds_CARTOGRAPHY_INPUT, types.ContainerUIIds_CARTOGRAPHY_ADDITIONAL}, []string{"map paper", "map paper glass_pane compass"}},
			{"stonecutter_block", []int64{types.ContainerUIIds_STONECUTTER_INPUT}, []string{"stone"}},
		}
		netherite := c.find(item.SmithingTable, "netherite_sword", item.Any("diamond_sword"))
		cut := c.find(item.Stonecutter, "stone_brick_slab", item.Ingredient{Name: "minecraft:stone"})
		chart := w.NewMap(p.loc.Pos, 0).Item()

		supply := func() {
			if r.IntN(2) == 0 {
				p.inv.Clear() // or it fills up with what nobody needs
			}
			for _, s := range []item.Stack{mark(sword), sword.WithEnchantment(item.Sharpness, 1+r.IntN(5)), mark(sword.WithDamage(r.IntN(1500))), item.Must("diamond", 20), item.Must("lapis_lazuli", 40),
				item.Must("book", 3), item.Must("enchanted_book", 1).WithEnchantment(item.Sharpness, 1+r.IntN(5)), item.Must("netherite_upgrade_smithing_template", 3),
				item.Must("netherite_ingot", 5), mark(item.Must("banner", 5)), item.Must("red_dye", 9), chart, item.Must("empty_map", 3), item.Must("paper", 9), item.Must("glass_pane", 2),
				item.Must("compass", 1), item.Must("stone", 20), mark(item.Must("undyed_shulker_box", 1).WithTag("Items", nbt.NewList(item.Must("emerald", 7).Save(2))))} {
				p.inv.Add(s)
			}
			p.setXP(30+r.IntN(20), 0)
		}
		count := func() (map[string]int, string) {
			now := map[string]int{}
			var all strings.Builder
			for _, inv := range append([]*Inventory{p.inv, p.armor, p.offHand}, p.hands()...) {
				for i, s := range inv.Items() {
					worth(now, s)
					if !s.Empty() {
						if s.Count < 0 || s.Count > s.MaxCount() {
							t.Errorf("%v in a slot", s)
						}
						fmt.Fprint(&all, i, s, s.NBT.Len(), ";")
					}
				}
			}
			for d := range w.items() {
				worth(now, d.stack)
			}
			return now, all.String()
		}
		fine := map[string]int{}
		var k kind
		open := func() {
			k = kinds[r.IntN(len(kinds))]
			if r.IntN(3) == 0 { // the offers of an enchanting table depend on its shelves
				for z := int32(8); z <= 12; z++ {
					w.SetBlock(pos(10, 64, z), block.Of([]string{"bookshelf", "air"}[r.IntN(2)]))
				}
			}
			c.table(k.block)
		}
		supply()
		open()
		for i := range rounds {
			if r.IntN(12) == 0 {
				open()
			}
			if r.IntN(25) == 0 {
				sweep(w)
				supply()
			}
			if p.view.table == nil { // an anvil breaks at some point
				open()
			}
			p.view.flush()
			// Lay something that fits into an empty slot.
			for slot, names := range k.takes {
				if !p.view.table.Item(slot).Empty() && r.IntN(6) > 0 {
					continue
				}
				for range 60 {
					from := r.IntN(36)
					if s := p.inv.Item(from); !s.Empty() && slices.ContainsFunc(strings.Fields(names), func(n string) bool { return strings.Contains(s.Name, n) }) {
						old := p.view.table.Item(slot)
						p.view.table.SetItem(slot, s)
						p.inv.SetItem(from, old)
						break
					}
				}
			}
			p.view.flush()
			before, beforeAll := count()
			level := p.level

			table := p.view.table
			c.next -= 2
			fresh := func(i *types.ItemStackRequestSlotInfo) *types.ItemStackRequestSlotInfo {
				if r.IntN(2) == 0 {
					i.StackId = c.next
				}
				return i
			}
			from := func(slot int) *types.ItemStackRequestSlotInfo {
				return c.known(k.ids[slot], table.tableKind.slots[slot])
			}
			anywhere := func() *types.ItemStackRequestSlotInfo {
				switch r.IntN(4) {
				case 0:
					return c.known(cursor, 0)
				case 1:
					return c.known(pockets, int64(r.IntN(36)))
				}
				return from(r.IntN(len(k.ids)))
			}
			var a []types.ItemStackRequestAction
			n, spend := int64(1), make([]int64, len(k.ids))
			for i := range spend {
				spend[i] = int64(min(1, table.Item(i).Count))
			}
			switch k.block {
			case "anvil":
				a = append(a, &types.CraftRecipeOptionalStackRequestAction{FilterStringIndex: int64(r.IntN(2))})
				if got, ok := table.Item(0).Combine(table.Item(1), "Name"); ok {
					spend[0], spend[1], n = int64(table.Item(0).Count), int64(got.Used), int64(got.Item.Count)
				}
			case "enchanting_table":
				id, cost := int64(1), 1
				for _, x := range slices.Sorted(maps.Keys(table.offers)) {
					if id, cost = x, table.offers[x].cost; r.IntN(2) == 0 {
						break
					}
				}
				a = append(a, craft(id, 1))
				spend[1] = int64(cost)
			case "grindstone":
				a = append(a, &types.GrindstoneStackRequestAction{Repetitions: 1})
				if spend[1] == 0 {
					spend[0] = int64(table.Item(0).Count)
				}
			case "smithing_table":
				a = append(a, craft(netherite, 1))
			case "loom":
				if most := min(table.Item(0).Count, table.Item(1).Count); most > 0 {
					n = 1 + int64(r.IntN(most))
				}
				spend[0], spend[1] = n, n
				a = append(a, &types.LoomStackRequestAction{PatternId: "mc", Repetitions: n})
			case "cartography_table":
				a = append(a, &types.CraftRecipeOptionalStackRequestAction{FilterStringIndex: -1})
				if table.Item(0).Name == "minecraft:filled_map" && table.Item(1).Name == "minecraft:empty_map" {
					n = 2
				}
			case "stonecutter_block":
				if table.Item(0).Count > 0 {
					spend[0] = 1 + int64(r.IntN(table.Item(0).Count))
				}
				a = append(a, craft(cut, spend[0]))
				n = 2 * spend[0]
			}
			for i, m := range spend {
				if m > 0 {
					a = append(a, use(m, from(i)))
				}
			}
			free := int64(max(0, p.inv.FirstEmpty()))
			a = append(a, take(n, at(created, result, c.next), c.known(pockets, free)))
			changed := r.IntN(2) == 0
			if changed {
				for range 1 + r.IntN(3) {
					var y types.ItemStackRequestAction
					m := int64(1 + r.IntN(3))
					switch r.IntN(6) {
					case 0, 1, 2:
						y = &types.SwapStackRequestAction{Slot1: fresh(anywhere()), Slot2: fresh(anywhere())}
					case 3:
						y = take(m, fresh(anywhere()), fresh(anywhere()))
					case 4:
						y = use(m, fresh(anywhere()))
					case 5:
						y = take(m, at(created, result, c.next), fresh(anywhere()))
					}
					a = slices.Insert(a, r.IntN(len(a)+1), y)
				}
				for _, y := range a { // what was exchanged before has another number now
					if u, ok := y.(*types.CraftingConsumeInputStackRequestAction); ok && r.IntN(3) == 0 {
						u.Source.StackId = c.next
					}
				}
				if r.IntN(4) == 0 {
					j := r.IntN(len(a))
					a = slices.Delete(a, j, j+1)
				}
			}
			got := p.stackRequest(&types.ItemStackRequest{RequestId: c.next, Actions: a, FilterStrings: []string{"Name", "Other"}})()
			ok := got.Result == types.ItemStackResponse_RESULT_OK
			now, nowAll := count()
			what := func() string {
				var b strings.Builder
				for _, x := range a {
					fmt.Fprintf(&b, "\n  %T %+v", x, x)
				}
				return fmt.Sprintf("seed %d, round %d, %s, accepted %v:%s\nbefore %s\nnow    %s", seed, i, k.block, ok, b.String(), beforeAll, nowAll)
			}
			if !ok && (beforeAll != nowAll || p.level != level) {
				t.Fatal("a refused request changed something: ", what())
			}
			for name, n := range now {
				if n > before[name] {
					t.Fatalf("%d %s became %d: %s", before[name], name, n, what())
				}
			}
			if now["in boxes"] != before["in boxes"] || now["shulker_box"] != before["shulker_box"] {
				t.Fatal("a box was lost: ", what())
			}
			if p.level > level {
				t.Fatal("the level has risen: ", what())
			}
			if ok {
				if fine[k.block]++; changed {
					fine[k.block+", changed"]++
				}
			}
			if r.IntN(40) == 0 {
				p.view.close()
				p.handle(packet.ContainerClosePacket_Create(p.view.window, 0, false))
			}
		}
		t.Log(fine)
		for _, k := range kinds {
			if fine[k.block] < 20 || fine[k.block+", changed"] == 0 {
				t.Errorf("too few to say anything: %s %d", k.block, fine[k.block])
			}
		}
	})
}
