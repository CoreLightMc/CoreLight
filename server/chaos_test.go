package server

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// tally counts things wherever they are: also within the data of other items and of blocks.
type tally map[string]int

func (c tally) item(s item.Stack) {
	name := strings.TrimPrefix(s.Name, "minecraft:")
	if strings.HasSuffix(name, "shulker_box") {
		name = "shulker_box"
	}
	if _, ok := c[name]; ok {
		c[name] += s.Count
	}
	for range s.Count {
		c.tag(s.NBT)
		if s.NBT.Len() == 0 {
			break
		}
	}
}

func (c tally) tag(t nbt.Tag) {
	switch t := t.(type) {
	case *nbt.Compound:
		if t == nil {
			return
		}
		if t.Has("Count") && t.Has("Name") {
			if s, _, err := item.Load(t); err == nil {
				c.item(s)
			}
			return
		}
		for _, k := range t.Keys() {
			c.tag(t.Get(k))
		}
	case *nbt.List:
		if t != nil {
			for _, v := range t.Values {
				c.tag(v)
			}
		}
	}
}

// TestChaos has two players with changed clients do everything one can do with items, in any order. Nothing may become more or less.
func TestChaos(t *testing.T) {
	seeds, rounds := 3, 3000
	if n, err := strconv.Atoi(os.Getenv("CORELIGHT_CHAOS")); err == nil {
		seeds, rounds = n, 20000
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { chaos(t, uint64(seed), rounds) })
	}
}

func chaos(t *testing.T, seed uint64, rounds int) {
	s, c := setup(t, 766)
	defer stop(t, s)
	w := s.defaultWorld
	w.Wait(func() {
		r := rand.New(rand.NewPCG(seed, 77))
		field(c.p)
		second(s, 766)
		var who [2]*client
		names := [2]string{"Alex", "Bea"}
		come := func(i int) {
			p := s.players[strings.ToLower(names[i])]
			if p == nil {
				p = ghost(s, 766, nil)
				p.login.Name, p.nameTag = names[i], names[i]
				p.SetDisplayName(names[i])
				s.mu.Lock()
				if delete(s.players, "alex"); i == 1 {
					for _, o := range s.online {
						if o.Name() == "Alex" {
							s.players["alex"] = o
						}
					}
				}
				s.players[strings.ToLower(names[i])] = p
				s.mu.Unlock()
			}
			var err error
			if p.data, err = s.files.load(s.Path, names[i]); err != nil {
				t.Fatal(err)
			}
			p.data.loadItems(p)
			p.known[world.ChunkPos{}] = struct{}{}
			w.column(world.ChunkPos{}).viewers[p] = struct{}{}
			p.mode, p.onGround = Survival, true
			p.loc = Location{World: w, Pos: Vec3{X: 7.5 + float64(i), Y: 64, Z: 8.5}}
			who[i] = &client{t: t, p: p, next: -2}
		}
		come(0)
		come(1)
		c = who[0]

		blocks := []struct {
			at   world.BlockPos
			name string
		}{{pos(8, 64, 10), "chest"}, {pos(7, 64, 10), "chest"}, {pos(6, 64, 10), "barrel"}, {pos(9, 64, 10), "jukebox"}, {pos(10, 64, 10), "lectern"},
			{pos(6, 64, 8), "chiseled_bookshelf"}, {pos(10, 64, 8), "crafting_table"}, {pos(6, 65, 10), "hopper"}, {pos(10, 64, 7), "ender_chest"},
			{pos(9, 65, 10), "frame"}, {pos(6, 64, 7), "cauldron"}, {pos(10, 64, 9), "grindstone"}, {pos(8, 64, 6), "furnace"}, {pos(7, 64, 6), "decorated_pot"}}
		build := func() {
			for _, b := range blocks {
				if w.Block(b.at) == block.Air() {
					id := block.Of(b.name)
					if b.name == "chest" {
						id = id.WithFacing(block.North)
					}
					w.SetBlock(b.at, id)
					w.pair(b.at)
				}
			}
		}
		build()
		kinds := tally{"diamond": 0, "diamond_sword": 0, "shulker_box": 0, "writable_book": 0, "music_disc_cat": 0, "leather_chestplate": 0, "emerald": 0}
		for _, x := range who {
			x.p.inv.Add(item.Must("diamond", 100), item.Must("diamond_sword", 2), item.Must("writable_book", 2), item.Must("music_disc_cat", 2), item.Must("leather_chestplate", 2),
				item.Must("undyed_shulker_box", 1), item.Must("undyed_shulker_box", 1), item.Must("undyed_shulker_box", 1).WithTag("Items", nbt.NewList(item.Must("emerald", 64).Save(3))),
				item.Must("red_dye", 64), item.Must("water_bucket", 1))
		}
		count := func() tally {
			now := tally{}
			for k := range kinds {
				now[k] = 0
			}
			for _, x := range who {
				invs := append([]*Inventory{x.p.inv, x.p.armor, x.p.offHand, x.p.enderChest}, x.p.hands()...)
				for _, inv := range invs {
					for _, s := range inv.Items() {
						if s.Count < 0 || s.Count > s.MaxCount() {
							t.Errorf("%v in a slot", s)
						}
						now.item(s)
					}
				}
				now.tag(x.p.data.lost)
			}
			for _, c := range w.chunks {
				for p := range c.Tiles {
					tile := w.Tile(p)
					now.tag(tile)
					if tile.GetString("id") == "ShulkerBox" {
						now["shulker_box"]++
					}
				}
			}
			for d := range w.items() {
				now.item(d.stack)
			}
			return now
		}
		want := count()
		dyes := map[string][]int64{} // by the box that they take
		for id, x := range s.recipeBook().forProtocol(766).byID {
			if x != nil && x.KeepsData && isShulker(x.Output[0].Name) && x.Input[1].Name == "minecraft:red_dye" {
				dyes[x.Input[0].Name] = append(dyes[x.Input[0].Name], id)
			}
		}
		fine, last := map[string]int{}, ""
		for i := range rounds {
			n := r.IntN(2)
			x := who[n]
			p := x.p
			if i := r.IntN(36); p.inv.Item(i).Name == "minecraft:red_shulker_box" { // so that it can be dyed again
				white := p.inv.Item(i)
				white.Name = "minecraft:undyed_shulker_box"
				white.Block = item.Must(white.Name, 1).Block
				p.inv.SetItem(i, white)
			}
			if p.inv.Count(item.Must("red_dye", 1)) == 0 {
				p.inv.Add(item.Must("red_dye", 3))
			}
			p.view.flush()
			spot := func() *types.ItemStackRequestSlotInfo {
				var i *types.ItemStackRequestSlotInfo
				switch r.IntN(9) {
				case 0, 1, 2:
					i = x.known(types.ContainerUIIds_LEVEL_ENTITY, int64(r.IntN(56))-1)
					for range 5 {
						if tr, n, ok := p.view.locateUI(types.ContainerUIIds_LEVEL_ENTITY, i.SlotId); ok && tr.Item(n).Empty() {
							i = x.known(types.ContainerUIIds_LEVEL_ENTITY, int64(r.IntN(54)))
						}
					}
				case 3:
					i = x.known(cursor, 0)
				case 4:
					i = x.known(ui, 28+int64(r.IntN(13)))
				case 5:
					i = x.known([]int64{types.ContainerUIIds_OFFHAND, armorUI}[r.IntN(2)], int64(r.IntN(4)))
				case 6:
					i = x.known(types.ContainerUIIds_GRINDSTONE_INPUT, 16+int64(r.IntN(2)))
				default:
					i = x.known(pockets, int64(r.IntN(36)))
				}
				if r.IntN(12) == 0 {
					i.StackId = x.next - 2
				}
				return i
			}
			find := func(f func(item.Stack) bool) *types.ItemStackRequestSlotInfo {
				for range 60 {
					if n := r.IntN(36); f(p.inv.Item(n)) {
						i := x.known(pockets, int64(n))
						if r.IntN(3) == 0 {
							i.StackId = x.next - 2
						}
						return i
					}
				}
				return spot()
			}
			have := func() *types.ItemStackRequestSlotInfo {
				i := spot()
				for range 40 {
					if tr, n, ok := p.view.locateUI(i.ContainerName.ContainerId, i.SlotId); ok && !tr.Item(n).Empty() {
						break
					}
					i = spot()
				}
				return i
			}
			box, dye := func(s item.Stack) bool { return isShulker(s.Name) }, func(s item.Stack) bool { return strings.HasSuffix(s.Name, "_dye") }
			op := r.IntN(100)
			switch {
			case op < 45:
				var a []types.ItemStackRequestAction
				if r.IntN(4) == 0 {
					from := find(box)
					var id int64
					if tr, n, ok := p.view.locateUI(from.ContainerName.ContainerId, from.SlotId); ok && len(dyes[tr.Item(n).Name]) > 0 {
						id = dyes[tr.Item(n).Name][0]
					}
					a = append(a, craft(id, 1), use(1, from), use(1, find(dye)), take(1, at(created, result, x.next-2), at(pockets, int64(max(0, p.inv.FirstEmpty())), 0)))
				}
				for range r.IntN(4) {
					m := []int64{1, 1, 1, 1, 2, 7, 32, 64, 65}[r.IntN(9)]
					var y types.ItemStackRequestAction = take(m, have(), spot())
					switch r.IntN(8) {
					case 0, 1, 2:
						y = &types.SwapStackRequestAction{Slot1: find(box), Slot2: []func() *types.ItemStackRequestSlotInfo{spot, have, func() *types.ItemStackRequestSlotInfo { return find(box) }}[r.IntN(3)]()}
					case 3:
						if r.IntN(6) == 0 {
							y = &types.DropStackRequestAction{Count: m, Source: have()}
						}
					case 4:
						if len(a) > 0 {
							y = use(1, have())
						}
					case 5:
						y = &types.PlaceStackRequestAction{Count: m, Source: have(), Destination: spot()}
					}
					a = append(a[:len(a):len(a)], y)
					k := r.IntN(len(a))
					a[k], a[len(a)-1] = a[len(a)-1], a[k]
				}
				last = fmt.Sprintf("request %T", a)
				if len(a) > 0 {
					x.next -= 2
					var got *types.ItemStackResponse
					got = p.stackRequest(&types.ItemStackRequest{RequestId: x.next, Actions: a})()
					if got.Result == types.ItemStackResponse_RESULT_OK {
						fine["requests"]++
						for _, y := range a {
							if _, ok := y.(*types.CraftRecipeStackRequestAction); ok {
								fine["dyed"]++
							}
						}
					}
				}
			case op < 65:
				p.held = r.IntN(9)
				b := blocks[r.IntN(len(blocks))]
				face := block.North
				if b.at.Z < 8 {
					face = block.South
				}
				if r.IntN(4) == 0 {
					face = block.Up
				}
				p.sneaking = r.IntN(4) == 0
				last = "click on " + b.name + " with " + p.HeldItem().Name
				x.click(b.at, face, Vec3{X: r.Float64(), Y: r.Float64(), Z: r.Float64()})
				p.sneaking = false
				if p.view.box != nil || p.view.table != nil {
					fine["opened"]++
				}
			case op < 72:
				last = "close"
				p.handle(packet.ContainerClosePacket_Create(p.view.window, 0, false))
			case op < 76:
				at := blocks[r.IntN(len(blocks))].at
				if r.IntN(2) == 0 {
					at = pos(5+int32(r.IntN(7)), 64+int32(r.IntN(3)), 5+int32(r.IntN(7)))
				}
				last = "break " + w.Block(at).Name()
				p.breaking = nil
				if w.Block(at) != block.Air() && p.breakBlock(at) {
					fine["broken"]++
				}
				build()
			case op < 80:
				p.held = r.IntN(9)
				last = "place " + p.HeldItem().Name
				x.click(pos(5+int32(r.IntN(7)), 63, 5+int32(r.IntN(7))), block.Up, Vec3{X: 0.5, Y: 1, Z: 0.5})
			case op < 84:
				last = "hit a block"
				b := blocks[r.IntN(len(blocks))]
				x.act(types.PlayerAction_START_BREAK, b.at)
				x.act(types.PlayerAction_ABORT_BREAK, b.at)
			case op < 86:
				last = "drop by key"
				slot, have := r.IntN(9), item.Stack{}
				if have = p.inv.Item(slot); !have.Empty() {
					window, m := types.ContainerIds_INVENTORY, 1+r.IntN(have.Count)
					wrap := func(n int) *types.ItemStackWrapper { return looseItem(766, have.WithCount(n)) }
					p.handle(&packet.InventoryTransactionPacket{TrData: &types.NormalTransactionData{Actions: []*types.NetworkInventoryAction{
						{SourceType: types.NetworkInventoryAction_SOURCE_WORLD, OldItem: wrap(0), NewItem: wrap(m)},
						{SourceType: types.NetworkInventoryAction_SOURCE_CONTAINER, WindowId: &window, InventorySlot: int64(slot), OldItem: wrap(have.Count), NewItem: wrap(have.Count - m)}}}})
				}
			case op < 95:
				last = "ticks"
				before := len(ground(w))
				for d := range w.items() {
					d.life, d.delay = itemLife, r.IntN(5)
					d.Teleport(Location{World: w, Pos: p.loc.Pos})
				}
				for range 15 {
					w.now++
					w.tickEntities()
					w.tickMachines()
				}
				if len(ground(w)) != before {
					fine["picked up"]++
				}
			case op < 96:
				last = "death"
				p.safeTicks, p.hurtTicks = 0, 0
				if p.Damage(1000, ByMagic); p.dead {
					fine["died"]++
					x.next -= 2
					p.handle(&packet.ItemStackRequestPacket{Requests: []*types.ItemStackRequest{{RequestId: x.next, Actions: []types.ItemStackRequestAction{take(1, x.known(pockets, 0), at(cursor, 0, 0))}}}})
					p.Respawn()
					p.known[world.ChunkPos{}] = struct{}{}
					w.column(world.ChunkPos{}).viewers[p] = struct{}{}
					p.loc = Location{World: w, Pos: Vec3{X: 7.5 + float64(n), Y: 64, Z: 8.5}}
				}
			case op < 97:
				last = "quit"
				p.leave("test")
				come(n)
				fine["came back"]++
			default:
				p.selectSlot(r.IntN(9))
			}
			if now := count(); fmt.Sprint(now) != fmt.Sprint(want) {
				t.Errorf("seed %d, round %d, after %s:\nbefore %v\nnow    %v", seed, i, last, want, now)
				if want = now; t.Failed() {
					return
				}
			}
		}
		t.Log(fine)
		for _, what := range []string{"requests", "dyed", "opened", "broken", "picked up", "died", "came back"} {
			if fine[what] < 5 {
				t.Errorf("too few to say anything: %s %d", what, fine[what])
			}
		}
	})
}
