package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The crafting test, for a flat world: a bot makes planks by hand and a chest at a table, smelts iron, names a sword at an
// anvil, enchants it, upgrades it to netherite and throws all of it down to see what it is.

const (
	boxAnvil    = 0
	boxCrafting = 13
	boxEnchant  = 22
	boxLapis    = 23
	boxFuel     = 24
	boxSmelting = 25
	boxSmelted  = 26
	boxSmithing = 3
	boxMaterial = 4
	boxTemplate = 61
	windowUI    = 124
)

// recipe is what matters here of a recipe, whatever the version calls it.
type recipe struct {
	id      uint32
	station string
	makes   string
	in      int
	tag     string // of the first ingredient, if any item with it will do
}

type craftTest struct {
	recipes  []recipe
	station  map[string]int
	ui       map[byte]protocol.ItemInstance
	offers   []protocol.EnchantmentOption
	bars     int
	smelted  bool
	finished bool
}

func (b *bot) handleCraft(pk packet.Packet) {
	b.handleBlocks(pk)
	b.mu.Lock()
	defer b.mu.Unlock()
	c := &b.crafts
	switch pk := pk.(type) {
	case *packet.CraftingData:
		c.recipes, c.station = b.recipesOf(pk), map[string]int{}
		for _, r := range c.recipes {
			c.station[r.station]++
		}
		if len(pk.PotionRecipes) < 100 || len(pk.PotionContainerChangeRecipes) != 2 {
			b.wrong("%d potions", len(pk.PotionRecipes))
		}
	case *packet.InventorySlot:
		if pk.WindowID == windowUI {
			c.ui[byte(pk.Slot)] = pk.NewItem
		} else if int(pk.WindowID) == b.build.window && pk.Slot == 2 && pk.NewItem.Stack.Count > 0 {
			c.smelted = b.itemOf(pk.NewItem.Stack) == "minecraft:iron_ingot"
			c.ui[2] = pk.NewItem
		}
	case *packet.ItemStackResponse:
		for _, r := range pk.Responses {
			for _, box := range r.ContainerInfo {
				for _, s := range box.SlotInfo {
					if box.Container.ContainerID != boxHotbar {
						i := c.ui[s.Slot]
						i.StackNetworkID = s.StackNetworkID
						c.ui[s.Slot] = i
					}
				}
			}
		}
	case *packet.PlayerEnchantOptions:
		c.offers = pk.Options
	case *packet.ContainerSetData:
		c.bars++
	}
}

func tagOf(in []protocol.ItemDescriptorCount) string {
	if len(in) > 0 {
		if t, ok := in[0].Descriptor.(*protocol.ItemTagItemDescriptor); ok {
			return t.Tag
		}
	}
	return ""
}

func (b *bot) recipe(station, makes, tag string, in int) uint32 {
	for _, r := range b.crafts.recipes {
		if r.station == station && r.makes == "minecraft:"+makes && (in == 0 || r.in == in) && (tag == "" || r.tag == tag) {
			return r.id
		}
	}
	b.wrong("no recipe for %s", makes)
	return 0
}

func (b *bot) actCraft(tick uint64) packet.Packet {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, it, c := &b.build, &b.items, &b.crafts
	at := func(dx, y int32) protocol.BlockPos { return protocol.BlockPos{t.x + dx, y, t.z + 3} }
	top, front := mgl32.Vec3{0.5, 1, 0.5}, mgl32.Vec3{0.5, 0.5, 0}
	feet := mgl32.Vec3{float32(t.x) + 0.5, 4 + 1.62, float32(t.z) + 0.5}
	ask := func(want bool, names []string, acts ...protocol.StackRequestAction) {
		it.requests[it.next] = want
		_ = b.conn.WritePacket(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: it.next, Actions: acts, FilterStrings: names}}})
	}
	next := func() int32 { it.next -= 2; return it.next }
	hotbar := func(slot byte) protocol.StackRequestSlotInfo {
		return box(boxHotbar, slot, it.slots[slot].StackNetworkID)
	}
	ui := func(container, slot byte) protocol.StackRequestSlotInfo {
		return box(container, slot, c.ui[slot].StackNetworkID)
	}
	use := func(n byte, from protocol.StackRequestSlotInfo) protocol.StackRequestAction {
		a := &protocol.ConsumeStackRequestAction{}
		a.Count, a.Source = n, from
		return a
	}
	craft := func(id uint32) protocol.StackRequestAction {
		return &protocol.CraftRecipeStackRequestAction{RecipeNetworkID: id, NumberOfCrafts: 1}
	}
	made := func(n, slot byte) protocol.StackRequestAction {
		return move(n, box(boxCreated, 50, it.next), hotbar(slot))
	}
	shut := func() { _ = b.conn.WritePacket(&packet.ContainerClose{WindowID: byte(t.window)}) }
	drop := func(slot byte) {
		next()
		ask(true, nil, &protocol.DropStackRequestAction{Count: 1, Source: hotbar(slot)})
	}
	// Each station: put it down, open it, use it, close it.
	const s = 60
	switch tick {
	case 20:
		for _, l := range []string{"/gamemode s", "/clear", fmt.Sprintf("/tp %d.5 4 %d.5", t.x, t.z), "/xp 40L"} {
			b.command(l)
		}
	case 40:
		for _, g := range []string{"oak_log 3", "crafting_table 1", "furnace 1", "anvil 1", "enchanting_table 1", "smithing_table 1", "diamond_sword 1"} {
			b.command("/give " + b.name + " " + g)
		}
	case s: // by hand
		_ = b.conn.WritePacket(&packet.Interact{ActionType: packet.InteractActionOpenInventory, TargetEntityRuntimeID: b.conn.GameData().EntityRuntimeID, Position: protocol.Option(mgl32.Vec3{})})
		next()
		ask(true, nil, move(3, hotbar(0), ui(boxCrafting, 28)))
	case s + 10:
		planks := b.recipe("crafting_table", "oak_planks", "", 1)
		for i := range byte(3) {
			next()
			from := ui(boxCrafting, 28)
			if i > 0 { // the answer isn't here yet, so the stack has the number of the last request
				from.StackNetworkID = it.next + 2
			}
			to := made(4, 0).(*protocol.TakeStackRequestAction)
			if i > 0 {
				to.Destination.StackNetworkID = it.next + 2
			} else {
				to.Destination.StackNetworkID = 0
			}
			ask(true, nil, craft(planks), use(1, from), to)
		}
		next()
		ask(false, nil, craft(planks), move(4, box(boxCreated, 50, it.next), box(boxHotbar, 8, 0)))
	case s + 20:
		shut()
	case s + 25:
		b.click(1, at(0, 3), 1, top)
	case s + 32:
		b.is(at(0, 4), "crafting_table")
		b.click(1, at(0, 4), 2, front)
	case s + 40:
		var acts []protocol.StackRequestAction
		next()
		for i := range byte(9) {
			if i != 4 {
				from := hotbar(0)
				if i > 0 {
					from.StackNetworkID = it.next
				}
				acts = append(acts, move(1, from, ui(boxCrafting, 32+i)))
			}
		}
		ask(true, nil, acts...)
	case s + 48:
		next()
		acts := []protocol.StackRequestAction{craft(b.recipe("crafting_table", "chest", "minecraft:planks", 9))}
		for i := range byte(9) {
			if i != 4 {
				acts = append(acts, use(1, ui(boxCrafting, 32+i)))
			}
		}
		ask(true, nil, append(acts, made(1, 1))...)
	case s + 56:
		shut()
		b.command("/give " + b.name + " raw_iron 1") // slot 7, then 8
		b.command("/give " + b.name + " coal 1")
	case s + 62:
		b.click(2, at(1, 3), 1, top)
	case s + 69:
		b.is(at(1, 4), "furnace")
		b.click(2, at(1, 4), 2, front)
	case s + 77:
		clear(c.ui)
		next()
		ask(true, nil, move(1, hotbar(7), box(boxSmelting, 0, 0)))
		next()
		ask(true, nil, move(1, hotbar(8), box(boxFuel, 1, 0)))
	case s + 77 + 215:
		b.is(at(1, 4), "lit_furnace")
		if !c.smelted || c.bars < 200 {
			b.wrong("no iron in the furnace; %d bars", c.bars)
		}
		next()
		ask(true, nil, move(1, box(boxSmelted, 2, c.ui[2].StackNetworkID), hotbar(2)))
	case s + 300:
		shut()
		drop(1) // the chest
		drop(2) // the iron
		clear(c.ui)
	case s + 306:
		b.click(3, at(-1, 3), 1, top)
	case s + 313:
		b.is(at(-1, 4), "anvil")
		b.click(3, at(-1, 4), 2, front)
	case s + 320:
		next()
		ask(true, nil, move(1, hotbar(6), box(boxAnvil, 1, 0)))
	case s + 327:
		next()
		ask(true, []string{"Blade"}, &protocol.CraftRecipeOptionalStackRequestAction{}, use(1, ui(boxAnvil, 1)), made(1, 6))
	case s + 335:
		shut()
		b.command("/clear " + b.name + " coal")
		b.command("/give " + b.name + " lapis_lazuli 3")
		b.click(4, at(-2, 3), 1, top)
	case s + 342:
		b.is(at(-2, 4), "enchanting_table")
		b.click(4, at(-2, 4), 2, front)
	case s + 350:
		next()
		ask(true, nil, move(1, hotbar(6), box(boxEnchant, 14, 0)))
		for i, k := range it.slots[:9] {
			if k.Stack.Count > 0 && b.itemOf(k.Stack) == "minecraft:lapis_lazuli" {
				next()
				ask(true, nil, move(3, hotbar(byte(i)), box(boxLapis, 15, 0)))
				break
			}
		}
	case s + 360:
		if len(c.offers) != 3 || c.offers[0].Name == "" {
			b.wrong("the table offers %v", c.offers)
			break
		}
		next()
		ask(true, nil, craft(c.offers[0].RecipeNetworkID), use(1, ui(boxEnchant, 14)), use(1, ui(boxLapis, 15)), made(1, 6))
	case s + 368:
		shut()
		b.click(5, at(2, 3), 1, top)
		b.command("/give " + b.name + " netherite_upgrade_smithing_template 1")
		b.command("/give " + b.name + " netherite_ingot 1")
	case s + 376:
		b.is(at(2, 4), "smithing_table")
		b.click(5, at(2, 4), 2, front)
	case s + 384:
		put := map[string]protocol.StackRequestSlotInfo{"netherite_upgrade_smithing_template": box(boxTemplate, 53, 0), "diamond_sword": box(boxSmithing, 51, 0), "netherite_ingot": box(boxMaterial, 52, 0)}
		for i, k := range it.slots[:9] {
			if to, ok := put[strings.TrimPrefix(b.itemOf(k.Stack), "minecraft:")]; ok && k.Stack.Count > 0 {
				next()
				ask(true, nil, move(1, hotbar(byte(i)), to))
				delete(put, strings.TrimPrefix(b.itemOf(k.Stack), "minecraft:"))
			}
		}
		if len(put) > 0 {
			have := []string{}
			for _, k := range it.slots[:12] {
				have = append(have, fmt.Sprint(k.Stack.Count, " ", b.itemOf(k.Stack), " #", k.Stack.NetworkID))
			}
			b.wrong("only %v is in the inventory", have)
		}
	case s + 392:
		next()
		ask(true, nil, craft(b.recipe("smithing_table", "netherite_sword", "", 0)), use(1, ui(boxTemplate, 53)), use(1, ui(boxSmithing, 51)), use(1, ui(boxMaterial, 52)), made(1, 6))
	case s + 400:
		shut()
		drop(6)
	case s + 408:
		for _, n := range []string{"chest", "iron_ingot", "netherite_sword"} {
			if got := b.onGround("minecraft:" + n); got != 1 {
				b.wrong("%d x %s was made", got, n)
			}
		}
		for _, i := range it.dropped {
			if b.itemOf(i) == "minecraft:netherite_sword" && (len(i.NBTData) < 2 || !strings.Contains(fmt.Sprint(i.NBTData), "Blade") || i.NBTData["ench"] == nil) {
				b.wrong("the sword has %v", i.NBTData)
			}
		}
		c.finished = true
	}
	if tick < 44 {
		feet = b.at
	}
	return b.input(feet, 0, tick)
}

func (b *bot) checkCraft() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := &b.crafts
	switch {
	case len(c.recipes) < 1500 || c.station["crafting_table"] < 1000 || c.station["stonecutter"] < 100 || c.station["smithing_table"] < 9:
		return fmt.Errorf("only %d recipes: %v", len(c.recipes), c.station)
	case b.build.problem != nil:
		return b.build.problem
	case b.items.problem != nil:
		return b.items.problem
	case !c.finished:
		return errors.New("the crafting test needs more time")
	case b.items.answers != len(b.items.requests):
		return fmt.Errorf("%d answers to %d requests", b.items.answers, len(b.items.requests))
	}
	return nil
}
