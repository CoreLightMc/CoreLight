package main

import (
	"fmt"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The test of the small things in a flat world: a bot writes a book and puts it on a lectern, opens a beacon, hangs a painting, lights
// a rocket, draws a map, and goes to bed until all bots sleep and it's morning.

type smallTest struct {
	window   byte
	id       byte
	painting string
	pixels   int
	flags    byte // of the player
	slept    bool
	woke     mgl32.Vec3 // where the player got up
}

func (b *bot) handleSmall(pk packet.Packet) {
	b.handleWorld(pk)
	b.mu.Lock()
	defer b.mu.Unlock()
	t := &b.smalls
	switch pk := pk.(type) {
	case *packet.ContainerOpen:
		t.window, t.id = pk.ContainerType, pk.WindowID
	case *packet.AddPainting:
		if d := pk.Position.X() - float32(b.build.x); d > -6 && d < 6 {
			t.painting = pk.Title
		}
	case *packet.SetActorData:
		if pk.EntityRuntimeID == b.me() {
			if v, ok := pk.EntityMetadata[protocol.EntityDataKeyPlayerFlags].(byte); ok {
				if _, bed := pk.EntityMetadata[protocol.EntityDataKeyBedPosition]; bed != (v&2 != 0) {
					b.wrong("a bed position %v with the flags %d", bed, v)
				}
				t.flags = v
				t.slept = t.slept || v&2 != 0
			}
		}
	case *packet.MovePlayer:
		if pk.EntityRuntimeID == b.me() {
			t.woke = pk.Position
			if t.flags&2 != 0 {
				b.wrong("moved while asleep")
			}
		}
	case *packet.ClientBoundMapItemData:
		t.pixels = max(t.pixels, mapPixels(pk))
	}
}

func (b *bot) actSmall(tick uint64) packet.Packet {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, w := &b.build, &b.smalls
	at := func(dx, y int32) protocol.BlockPos { return protocol.BlockPos{t.x + dx, y, t.z + 3} }
	top, front := mgl32.Vec3{0.5, 1, 0.5}, mgl32.Vec3{0.5, 0.5, 0}
	feet := mgl32.Vec3{float32(t.x) + 0.5, 4 + 1.62, float32(t.z) + 0.5}
	const s = 70
	switch tick {
	case 20:
		b.command("/gamemode s")
		b.command("/clear")
		b.command(fmt.Sprintf("/tp %d.5 4 %d.5", t.x, t.z))
	case 40:
		for _, g := range []string{"bed 1", "painting 1", "firework_rocket 1", "empty_map 1", "writable_book 1", "lectern 1", "beacon 1", "bookshelf 1"} {
			b.command("/give " + b.name + " " + g)
		}
	case s:
		b.click(5, at(2, 3), 1, top)
		_ = b.conn.WritePacket(&packet.BookEdit{ActionType: packet.BookActionReplacePage, InventorySlot: 4, Text: "Hello"})
	case s + 6:
		_ = b.conn.WritePacket(&packet.BookEdit{ActionType: packet.BookActionSign, InventorySlot: 4, Title: "Book", Author: b.name})
	case s + 16:
		b.is(at(2, 4), "lectern")
		if n := b.itemOf(b.items.slots[4].Stack); n != "minecraft:written_book" {
			b.wrong("the hand has %s", n)
		}
		b.click(4, at(2, 4), 1, top)
	case s + 26:
		if c, _ := b.nature.tiles[at(2, 4)]["book"].(map[string]any); c == nil || !strings.HasSuffix(fmt.Sprint(c["Name"]), "written_book") {
			b.wrong("the lectern has %v", b.nature.tiles[at(2, 4)])
		}
		b.click(6, at(3, 3), 1, top)
		b.click(7, at(-3, 3), 1, top)
	case s + 34:
		b.is(at(3, 4), "beacon")
		b.is(at(-3, 4), "bookshelf")
		b.click(1, at(-3, 4), 2, front)
		b.click(0, at(3, 4), 1, top)
	case s + 44:
		if w.window != protocol.ContainerTypeBeacon {
			b.wrong("window %d instead of a beacon", w.window)
		}
		if w.painting == "" {
			b.wrong("no painting")
		}
		_ = b.conn.WritePacket(&packet.ContainerClose{WindowID: w.id, ContainerType: w.window})
	case s + 50:
		b.click(2, at(0, 3), 1, top)
	case s + 56:
		if len(b.living.actors["minecraft:fireworks_rocket"]) != 1 {
			b.wrong("%d rockets", len(b.living.actors["minecraft:fireworks_rocket"]))
		}
		b.use(3)
	case s + 66:
		id, ok := b.items.slots[3].Stack.NBTData["map_uuid"].(int64)
		if !ok {
			b.wrong("the map is %v", b.items.slots[3].Stack)
		}
		_ = b.conn.WritePacket(&packet.MapInfoRequest{MapID: id})
	case s + 90:
		if w.pixels != 128*128 {
			b.wrong("the map has %d points", w.pixels)
		}
		b.command("/time set 14000")
	case s + 100:
		b.click(0, at(0, 3), 1, top)
	case s + 108:
		b.is(at(0, 4), "bed")
		b.hold(8)
		b.click(8, at(0, 4), 1, mgl32.Vec3{0.5, 0.5, 0.5})
	case s + 125:
		if !w.slept {
			b.wrong("not asleep")
		}
		w.woke = mgl32.Vec3{}
	}
	if r := b.living.actors["minecraft:fireworks_rocket"]; tick > s+140 && w.slept && w.flags&2 == 0 {
		if len(r) != 1 || !b.living.removed[r[0]] {
			b.wrong("the rocket is still there")
		}
		if d := w.woke.Sub(mgl32.Vec3{float32(t.x) + 0.5, 4 + 1.62, float32(t.z) + 4.5}); d.Len() > 3 {
			b.wrong("got up at %v", w.woke)
		}
		t.finished = true
	}
	if tick < 44 {
		feet = b.at
	}
	return b.input(feet, 0, tick)
}
