package main

import (
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The test of what plugins add, for a flat world on a server with the example plugins (go build -tags examples): a bot mines
// a custom ore, switches on a custom lamp, buys bread in a chest menu, and places furniture and jumps on it.

type customBlock struct {
	name   string
	states int
}

// The custom things of examples/ruby and examples/furniture. The game numbers blocks by a hash of their names, items by their names.
var (
	customBlocks = []customBlock{{"example:ruby_lamp", 8}, {"example:ruby_ore", 1},
		{"furniture:chair", 12}, {"furniture:table", 1}, {"furniture:lamp", 2}, {"furniture:window", 1}, {"furniture:trampoline", 1}, {"furniture:present", 1}}
	customItems = []string{"example:ruby", "example:ruby_apple", "example:ruby_crown", "example:ruby_pickaxe", "example:ruby_sword"}
)

var furniture = []string{"furniture:chair", "furniture:table", "furniture:lamp", "furniture:window", "furniture:trampoline", "furniture:present"}

func nameHash(s string) uint64 {
	h := fnv.New64()
	h.Write([]byte(s))
	return h.Sum64()
}

func customNumbers() map[string]int32 {
	out := map[string]int32{}
	for i, n := range customItems {
		out[n] = 20000 + int32(i)
	}
	blocks := slices.Clone(customBlocks)
	slices.SortFunc(blocks, func(a, b customBlock) int {
		if nameHash(a.name) < nameHash(b.name) {
			return -1
		}
		return 1
	})
	for i, b := range blocks {
		out[b.name] = 10000 + int32(i)
	}
	return out
}

func (b *bot) handlePlugins(pk packet.Packet) {
	b.handleBlocks(pk)
	switch pk := pk.(type) {
	case *packet.NetworkStackLatency:
		if pk.NeedsResponse {
			_ = b.conn.WritePacket(&packet.NetworkStackLatency{Timestamp: pk.Timestamp})
		}
	case *packet.SetActorMotion:
		b.mu.Lock()
		if pk.EntityRuntimeID == b.me() {
			b.thrown = max(b.thrown, pk.Velocity.Y())
		}
		b.mu.Unlock()
	case *packet.InventoryContent:
		b.mu.Lock()
		if int(pk.WindowID) == b.build.window && len(pk.Content) > 0 {
			b.goods = pk.Content[0]
		}
		b.mu.Unlock()
	}
}

func (b *bot) actPlugins(tick uint64) packet.Packet {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, it := &b.build, &b.items
	at := func(dx, y int32) protocol.BlockPos { return protocol.BlockPos{t.x + dx, y, t.z + 3} }
	row := func(n, y int32) protocol.BlockPos { return protocol.BlockPos{t.x + n - 2, y, t.z + 2} }
	top, front := mgl32.Vec3{0.5, 1, 0.5}, mgl32.Vec3{0.5, 0.5, 0}
	feet := mgl32.Vec3{float32(t.x) + 0.5, 4 + 1.62, float32(t.z) + 0.5}
	var acts []protocol.PlayerBlockAction
	hit := func(action int32, p protocol.BlockPos) {
		acts = append(acts, protocol.PlayerBlockAction{Action: action, BlockPos: p, Face: 2})
	}
	has := func(name string) (n int) {
		for _, s := range it.slots {
			if s.Stack.Count > 0 && b.itemOf(s.Stack) == name {
				n += int(s.Stack.Count)
			}
		}
		return n
	}
	switch tick {
	case 20:
		b.command("/gamemode s")
		b.command("/clear")
		b.command(fmt.Sprintf("/tp %d.5 4 %d.5", t.x, t.z))
		game := b.conn.GameData()
		ours := 0
		for _, c := range game.CustomBlocks { // the newest versions get some of the game's own this way too
			if strings.HasPrefix(c.Name, "example:") || strings.HasPrefix(c.Name, "furniture:") {
				ours++
			}
		}
		if ours != len(customBlocks) {
			b.wrong("%d custom blocks", ours)
		}
		if b.offered == 0 {
			b.wrong("the pack with the pictures wasn't offered")
		}
	case 40:
		for _, g := range []string{"example:ruby_ore 2", "example:ruby_lamp 1", "iron_pickaxe 1", "emerald 3", "example:ruby_sword 1"} {
			b.command("/give " + b.name + " " + g)
		}
	case 70:
		if n := has("example:ruby_sword"); n != 1 {
			b.wrong("%d ruby swords", n)
		}
		b.click(0, at(0, 3), 1, top)
	case 80:
		b.is(at(0, 4), "example:ruby_ore")
		b.hold(2)
	case 82:
		t.updates[at(0, 4)] = 0
		hit(protocol.PlayerActionStartBreak, at(0, 4))
	case 98:
		hit(protocol.PlayerActionPredictDestroyBlock, at(0, 4))
	case 112:
		b.is(at(0, 4), "air")
		if n := b.onGround("example:ruby"); t.updates[at(0, 4)] == 0 || n < 1 || n > 2 {
			b.wrong("%d rubies from the ore", n)
		}
		b.click(1, at(1, 3), 1, top)
	case 122:
		b.is(at(1, 4), "example:ruby_lamp")
		t.updates[at(1, 4)] = 0
		b.click(5, at(1, 4), 2, front)
	case 134:
		b.is(at(1, 4), "example:ruby_lamp")
		if t.updates[at(1, 4)] == 0 {
			b.wrong("the lamp wasn't switched on")
		}
		b.command("/shop")
	case 164:
		if t.window < 0 || t.size != 27 {
			b.wrong("window %d with %d slots instead of the shop", t.window, t.size)
		}
		if n := b.itemOf(b.goods.Stack); n != "minecraft:bread" {
			b.wrong("%s instead of bread in the shop", n)
		}
		it.next -= 2
		it.requests[it.next] = false // the bread of the button stays where it is
		_ = b.conn.WritePacket(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: it.next, Actions: []protocol.StackRequestAction{
			move(16, box(boxChest, 0, b.goods.StackNetworkID), box(boxHotbar, 8, 0))}}}})
	case 180:
		if bread, left := has("minecraft:bread"), has("minecraft:emerald"); bread != 16 || left != 2 {
			b.wrong("%d bread and %d emeralds after buying", bread, left)
		}
		_ = b.conn.WritePacket(&packet.ContainerClose{WindowID: byte(t.window)})
	case 195:
		if !t.closed {
			b.wrong("the menu wasn't closed")
		}
		b.command("/clear")
	case 205:
		b.command("/furniture")
	case 225, 228, 231, 234, 237, 240:
		n := int32(tick-225) / 3
		b.click(int(n), row(n, 3), 1, top)
	case 255:
		for n, name := range furniture {
			b.is(row(int32(n), 4), name)
			t.updates[row(int32(n), 4)] = 0
		}
		for _, n := range []int32{0, 2, 5} { // the chair, the lamp and the present
			b.click(8, row(n, 4), 2, front)
		}
	case 270:
		b.is(row(0, 4), "furniture:chair")
		b.is(row(2, 4), "furniture:lamp")
		b.is(row(5, 4), "air")
		if t.updates[row(0, 4)] == 0 || t.updates[row(2, 4)] == 0 {
			b.wrong("a click doesn't change the chair and the lamp")
		}
		if n := has("minecraft:diamond"); n != 1 {
			b.wrong("%d diamonds from the present", n)
		}
		b.thrown = 0
		p := row(4, 13)
		b.command(fmt.Sprintf("/tp %d.5 13 %d.5", p[0], p[2]))
	case 330:
		if b.thrown < 0.9 {
			b.wrong("the trampoline throws with %.2f", b.thrown)
		}
		t.finished = true
	}
	switch {
	case tick < 44, tick >= 270 && tick < 290:
		feet = b.at
	case tick >= 290: // falling on the trampoline and staying there
		p := row(4, 0)
		feet = mgl32.Vec3{float32(p[0]) + 0.5, max(5, 13-0.5*float32(tick-289)) + 1.62, float32(p[2]) + 0.5}
	}
	return b.input(feet, 0, tick, acts...)
}

func (b *bot) checkPlugins() error {
	if err := b.checkBlocks(); err != nil {
		return err
	}
	if b.items.menu["example:ruby_sword"].CreativeItemNetworkID == 0 || b.items.menu["example:ruby_lamp"].CreativeItemNetworkID == 0 {
		return errors.New("the custom things aren't in the creative menu")
	}
	return nil
}
