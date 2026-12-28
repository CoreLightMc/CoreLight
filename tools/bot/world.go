package main

import (
	"errors"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The test of what happens by itself in a flat world: water flows and dries up, a pot and a frame show what is in them, bone meal
// makes grass grow, sand falls and TNT explodes.

type worldTest struct {
	tiles map[protocol.BlockPos]map[string]any
	z     float32
}

func (b *bot) handleWorld(pk packet.Packet) {
	b.handleBlocks(pk)
	b.handleEntities(pk)
	if pk, ok := pk.(*packet.BlockActorData); ok {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.nature.tiles[pk.Position] = pk.NBTData
	}
}

func (b *bot) actWorld(tick uint64) packet.Packet {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, w := &b.build, &b.nature
	at := func(dx, y int32) protocol.BlockPos { return protocol.BlockPos{t.x + dx, y, t.z + 3} }
	top := mgl32.Vec3{0.5, 1, 0.5}
	feet := mgl32.Vec3{float32(t.x) + 0.5, 4 + 1.62, float32(t.z) + 0.5 + w.z}
	inside := func(p protocol.BlockPos, key, field string, names ...string) {
		c, _ := w.tiles[p][key].(map[string]any)
		if c == nil {
			b.wrong("no %s in the data at %v: %v", key, p, w.tiles[p])
			return
		}
		for _, n := range names {
			if c[field] == "minecraft:"+n {
				return
			}
		}
		b.wrong("%v in the %s at %v", c, key, p)
	}
	actors := func(kind string) []uint64 { return b.living.actors["minecraft:"+kind] }
	var acts []protocol.PlayerBlockAction
	hit := func(action int32, p protocol.BlockPos) {
		acts = append(acts, protocol.PlayerBlockAction{Action: action, BlockPos: p, Face: 1})
	}
	const s = 70
	switch tick {
	case 20:
		b.command("/gamemode s")
		b.command("/clear")
		b.command(fmt.Sprintf("/tp %d.5 4 %d.5", t.x, t.z))
	case 40:
		for _, g := range []string{"water_bucket 1", "flower_pot 1", "poppy 1", "flint_and_steel 1", "tnt 1", "sand 2", "bone_meal 5", "frame 1", "diamond 1"} {
			b.command("/give " + b.name + " " + g)
		}
	case s:
		b.click(0, at(0, 3), 1, top)
	case s + 25:
		b.is(at(0, 4), "flowing_water")
		b.is(at(1, 4), "flowing_water")
		b.is(at(-2, 4), "flowing_water")
		if n := b.itemOf(b.items.slots[0].Stack); n != "minecraft:bucket" {
			b.wrong("the hand has %s", n)
		}
		b.click(0, at(0, 4), 1, top)
	case s + 105:
		b.is(at(0, 4), "air")
		b.is(at(1, 4), "air")
		b.is(at(-2, 4), "air")
		if n := b.itemOf(b.items.slots[0].Stack); n != "minecraft:water_bucket" {
			b.wrong("the hand has %s", n)
		}
		b.click(1, at(-1, 3), 1, top)
	case s + 112:
		b.is(at(-1, 4), "flower_pot")
		b.click(2, at(-1, 4), 1, top)
	case s + 119:
		if len(actors("tnt")) == 0 { // names of blocks in the data are never numbers
			inside(at(-1, 4), "PlantBlock", "name", "poppy", "red_flower")
		}
		b.click(7, at(2, 3), 1, top)
	case s + 126:
		b.is(at(2, 4), "frame")
		b.click(8, at(2, 4), 1, top)
	case s + 133:
		inside(at(2, 4), "Item", "Name", "diamond")
		clear(t.updates)
		b.click(6, at(-3, 3), 1, top)
	case s + 140:
		b.click(5, at(3, 3), 1, top)
	case s + 146:
		grown := 0
		for p := range t.updates {
			if p.Y() == 4 && p != at(3, 4) && t.world[p] != "air" {
				grown++
			}
		}
		if grown == 0 {
			b.wrong("no grass grew")
		}
		b.is(at(3, 4), "sand")
		b.click(5, at(3, 4), 1, top)
	case s + 152:
		b.is(at(3, 5), "sand")
		hit(protocol.PlayerActionStartBreak, at(3, 4))
	case s + 172:
		hit(protocol.PlayerActionPredictDestroyBlock, at(3, 4))
	case s + 190:
		if len(actors("falling_block")) != 1 || !b.living.removed[actors("falling_block")[0]] {
			b.wrong("%d falling blocks", len(actors("falling_block")))
		}
		b.is(at(3, 4), "sand")
		b.is(at(3, 5), "air")
		b.click(4, at(0, 3), 1, top)
	case s + 197:
		b.is(at(0, 4), "tnt")
		b.click(3, at(0, 4), 1, top)
	case s + 204:
		b.is(at(0, 4), "air")
		if len(actors("tnt")) != 1 {
			b.wrong("%d lit TNT", len(actors("tnt")))
		}
		b.command(fmt.Sprintf("/tp %d.5 4 %d.5", t.x, t.z-9))
	case s + 208:
		w.z = -9
	case s + 295:
		if len(actors("tnt")) != 1 || !b.living.removed[actors("tnt")[0]] {
			b.wrong("the TNT is still there")
		}
		b.is(at(0, 3), "air")
		b.is(at(-1, 4), "air")
		t.finished = true
	}
	if tick < 44 {
		feet = b.at
	}
	return b.input(feet, 0, tick, acts...)
}

func (b *bot) checkWorld() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.build.problem != nil:
		return b.build.problem
	case !b.build.finished:
		return errors.New("the world test needs more time")
	}
	return nil
}
