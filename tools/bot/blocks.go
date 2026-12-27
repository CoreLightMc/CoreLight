package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The block test, for a flat world: a bot places two chests that become one, puts diamonds into it, mines stone too fast
// and then properly, opens a door and breaks the chest.

const boxChest = 7

type blockTest struct {
	x, z     int32
	world    map[protocol.BlockPos]string // the last thing the server said of each block
	updates  map[protocol.BlockPos]int
	window   int // the open window, or -1
	size     int // of the chest
	closed   bool
	doors    int
	problem  error
	finished bool
}

func (b *bot) wrong(format string, a ...any) {
	if b.build.problem == nil {
		b.build.problem = fmt.Errorf(format, a...)
	}
}

func (b *bot) handleBlocks(pk packet.Packet) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := &b.build
	switch pk := pk.(type) {
	case *packet.UpdateBlock:
		name, ok := b.blockName(pk.NewBlockRuntimeID)
		if !ok {
			b.wrong("unknown block number %d", pk.NewBlockRuntimeID)
		}
		if pk.Layer == 0 {
			t.world[pk.Position] = strings.TrimPrefix(name, "minecraft:")
			t.updates[pk.Position]++
		}
	case *packet.ContainerOpen:
		t.window = int(pk.WindowID)
	case *packet.InventoryContent:
		if int(pk.WindowID) == t.window {
			t.size = len(pk.Content)
		}
	case *packet.ContainerClose:
		t.closed = true
	}
}

func (b *bot) command(line string) {
	_ = b.conn.WritePacket(&packet.CommandRequest{CommandLine: line, CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}})
}

func (b *bot) hold(slot int) {
	_ = b.conn.WritePacket(&packet.MobEquipment{EntityRuntimeID: b.conn.GameData().EntityRuntimeID, NewItem: b.items.slots[slot], InventorySlot: byte(slot), HotBarSlot: byte(slot)})
}

func (b *bot) click(slot int, at protocol.BlockPos, face int32, hit mgl32.Vec3) {
	b.hold(slot)
	_ = b.conn.WritePacket(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{ActionType: protocol.UseItemActionClickBlock,
		BlockPosition: at, BlockFace: face, HotBarSlot: int32(slot), HeldItem: b.items.slots[slot], Position: b.at, ClickedPosition: hit}})
}

// is checks a block. The newest bots know no names, so for them it only counts whether anything came.
func (b *bot) is(at protocol.BlockPos, name string) {
	got := b.build.world[at]
	if got == "" {
		b.wrong("nothing came for the %s at %v", name, at)
	} else if !strings.HasPrefix(got, "number") && got != name {
		b.wrong("%s instead of %s at %v", got, name, at)
	}
}

// actBlocks does what is due in this tick and returns the packet that says how the bot moves.
func (b *bot) actBlocks(tick uint64) packet.Packet {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, it := &b.build, &b.items
	at := func(dx, y int32) protocol.BlockPos { return protocol.BlockPos{t.x + dx, y, t.z + 3} }
	top, front := mgl32.Vec3{0.5, 1, 0.5}, mgl32.Vec3{0.5, 0.5, 0}
	feet := mgl32.Vec3{float32(t.x) + 0.5, 4 + 1.62, float32(t.z) + 0.5}
	var acts []protocol.PlayerBlockAction
	hit := func(action int32, p protocol.BlockPos) {
		acts = append(acts, protocol.PlayerBlockAction{Action: action, BlockPos: p, Face: 2})
	}
	ask := func(want bool, a ...protocol.StackRequestAction) {
		it.next -= 2
		it.requests[it.next] = want
		_ = b.conn.WritePacket(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: it.next, Actions: a}}})
	}
	const s = 70
	switch tick {
	case 20:
		b.command("/gamemode s")
		b.command("/clear")
		b.command(fmt.Sprintf("/tp %d.5 4 %d.5", t.x, t.z))
	case 40:
		for _, g := range []string{"chest 2", "iron_pickaxe 1", "wooden_door 1", "stone 5", "diamond 10"} {
			b.command("/give " + b.name + " " + g)
		}
	case s:
		b.click(0, at(0, 3), 1, top)
	case s + 10:
		b.is(at(0, 4), "chest")
		b.click(0, at(1, 3), 1, top)
	case s + 20:
		b.is(at(1, 4), "chest")
		b.click(0, at(0, 4), 2, front)
	case s + 32:
		if t.window < 0 || t.size != 54 {
			b.wrong("window %d with %d slots instead of a big chest", t.window, t.size)
		}
		ask(true, move(10, box(boxHotbar, 4, it.slots[4].StackNetworkID), box(boxChest, 53, 0)))
	case s + 42:
		ask(false, move(1, box(boxChest, 54, 0), box(boxHotbar, 5, 0)))
		_ = b.conn.WritePacket(&packet.ContainerClose{WindowID: byte(t.window)})
	case s + 52:
		if !t.closed {
			b.wrong("the server didn't confirm the closed window")
		}
		b.click(3, at(-1, 3), 1, top)
	case s + 62:
		b.is(at(-1, 4), "stone")
		b.hold(1)
	case s + 66: // too fast
		t.updates[at(-1, 4)] = 0
		hit(protocol.PlayerActionStartBreak, at(-1, 4))
	case s + 67:
		hit(protocol.PlayerActionPredictDestroyBlock, at(-1, 4))
	case s + 77:
		if t.updates[at(-1, 4)] == 0 {
			b.wrong("the stone wasn't sent again after it broke too fast")
		}
		b.is(at(-1, 4), "stone")
		hit(protocol.PlayerActionAbortBreak, at(-1, 4))
	case s + 80:
		t.updates[at(-1, 4)] = 0
		hit(protocol.PlayerActionStartBreak, at(-1, 4))
	case s + 89:
		hit(protocol.PlayerActionPredictDestroyBlock, at(-1, 4))
	case s + 99:
		b.is(at(-1, 4), "air")
		if t.updates[at(-1, 4)] == 0 {
			b.wrong("the stone didn't break")
		}
		if n := b.onGround("minecraft:cobblestone"); n != 1 {
			b.wrong("%d cobblestone", n)
		}
		b.click(2, at(-2, 3), 1, top)
	case s + 109:
		b.is(at(-2, 4), "wooden_door")
		b.is(at(-2, 5), "wooden_door")
		t.updates[at(-2, 4)], t.updates[at(-2, 5)] = 0, 0
		b.click(2, at(-2, 5), 2, front)
	case s + 119:
		if t.updates[at(-2, 4)] == 0 || t.updates[at(-2, 5)] == 0 {
			b.wrong("the door didn't open")
		}
		b.hold(1)
		hit(protocol.PlayerActionStartBreak, at(1, 4))
		hit(protocol.PlayerActionStartBreak, at(0, 4))
	case s + 119 + 78:
		hit(protocol.PlayerActionPredictDestroyBlock, at(0, 4))
	case s + 119 + 90:
		b.is(at(0, 4), "air")
		hit(protocol.PlayerActionStartBreak, at(1, 4))
	case s + 119 + 90 + 78:
		hit(protocol.PlayerActionPredictDestroyBlock, at(1, 4))
	case s + 119 + 90 + 90:
		b.is(at(1, 4), "air")
		if c, d := b.onGround("minecraft:chest"), b.onGround("minecraft:diamond"); c != 2 || d != 10 {
			b.wrong("%d chests and %d diamonds fell out", c, d)
		}
		t.finished = true
	}
	if tick < 44 {
		feet = b.at
	}
	return b.input(feet, 0, tick, acts...)
}

// onGround counts the dropped items near the bot.
func (b *bot) onGround(name string) (n int) {
	for id, s := range b.items.dropped {
		p := b.items.where[id]
		if dx, dz := p.X()-float32(b.build.x), p.Z()-float32(b.build.z); dx > -4 && dx < 5 && dz > -4 && dz < 7 && b.itemOf(s) == name {
			n += int(s.Count)
		}
	}
	return n
}

func (b *bot) checkBlocks() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.build.problem != nil:
		return b.build.problem
	case b.items.problem != nil:
		return b.items.problem
	case !b.build.finished:
		return errors.New("the block test needs more time")
	case b.items.answers != len(b.items.requests):
		return fmt.Errorf("%d answers to %d requests", b.items.answers, len(b.items.requests))
	}
	return nil
}
