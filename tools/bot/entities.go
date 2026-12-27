package main

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The test of everything that lives or flies, for a flat world: a zombie, an NPC, a floating text, experience, arrows and an ender pearl.

type entityTest struct {
	x, z     int32
	begin    uint64
	actors   map[string][]uint64 // type -> IDs
	names    map[string]uint64   // players and NPCs
	tags     map[uint64]string
	events   map[uint64]map[byte]int
	removed  map[uint64]bool
	moved    map[uint64]mgl32.Vec3
	taken    int
	level    map[string]float32
	jump     mgl32.Vec3 // where the server moved the bot last
	thrown   float32    // where the pearl was thrown
	problem  error
	finished bool
}

func newEntities(x, z int32) entityTest {
	return entityTest{x: x, z: z, actors: map[string][]uint64{}, names: map[string]uint64{}, tags: map[uint64]string{}, events: map[uint64]map[byte]int{}, removed: map[uint64]bool{},
		moved: map[uint64]mgl32.Vec3{}, level: map[string]float32{}}
}

func (b *bot) handleEntities(pk packet.Packet) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := &b.living
	// Every bot does the same at its own place, so only what is near counts.
	mine := func(v mgl32.Vec3) bool {
		return math.Abs(float64(v.X())-float64(t.x)-0.5) < 5 && math.Abs(float64(v.Z())-float64(t.z)-0.5) < 12
	}
	switch pk := pk.(type) {
	case *packet.AddActor:
		if mine(pk.Position) {
			t.actors[pk.EntityType] = append(t.actors[pk.EntityType], pk.EntityRuntimeID)
			t.moved[pk.EntityRuntimeID] = pk.Position
			if s, ok := pk.EntityMetadata[protocol.EntityDataKeyName].(string); ok {
				t.tags[pk.EntityRuntimeID] = s
			}
		}
	case *packet.SetActorData:
		if s, ok := pk.EntityMetadata[protocol.EntityDataKeyName].(string); ok {
			t.tags[pk.EntityRuntimeID] = s
		}
	case *packet.AddPlayer:
		if mine(pk.Position) {
			t.names[pk.Username] = pk.EntityRuntimeID
		}
	case *packet.ActorEvent:
		if t.events[pk.EntityRuntimeID] == nil {
			t.events[pk.EntityRuntimeID] = map[byte]int{}
		}
		t.events[pk.EntityRuntimeID][byte(pk.EventType)]++
	case *packet.RemoveActor:
		t.removed[uint64(pk.EntityUniqueID)] = true
	case *packet.MoveActorAbsolute:
		if _, ok := t.moved[pk.EntityRuntimeID]; ok {
			t.moved[pk.EntityRuntimeID] = pk.Position
		}
	case *packet.TakeItemActor:
		if pk.TakerEntityRuntimeID == b.me() {
			t.taken++
		}
	case *packet.MovePlayer:
		if pk.EntityRuntimeID == b.me() {
			t.jump = pk.Position
		}
	case *packet.UpdateAttributes:
		if pk.EntityRuntimeID == b.me() {
			for _, a := range pk.Attributes {
				t.level[a.Name] = a.Value
			}
		}
	}
}

func (b *bot) letGo(slot int) {
	_ = b.conn.WritePacket(&packet.InventoryTransaction{TransactionData: &protocol.ReleaseItemTransactionData{ActionType: protocol.ReleaseItemActionRelease,
		HotBarSlot: int32(slot), HeldItem: b.items.slots[slot], HeadPosition: b.at}})
}

func (b *bot) actEntities(tick uint64) packet.Packet {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := &b.living
	wrong := func(format string, a ...any) {
		if t.problem == nil {
			t.problem = fmt.Errorf(format, a...)
		}
	}
	first := func(kind string) uint64 {
		if ids := t.actors["minecraft:"+kind]; len(ids) > 0 {
			return ids[0]
		}
		return 0
	}
	at := mgl32.Vec3{float32(t.x) + 0.5, 4 + 1.62, float32(t.z) + 0.5}
	if t.begin == 0 {
		if tick >= 30 && len(b.items.slots) > 0 {
			t.begin = tick
			b.command("/gamemode s")
			b.command("/clear")
			b.command(fmt.Sprintf("/tp %d.5 4 %d.5", t.x, t.z+5))
		}
		return b.input(b.at, 0, tick)
	}
	switch n := tick - t.begin; {
	case n < 25:
		return b.input(b.at, 0, tick)
	case n < 45: // everything is put where the bot stands, so it does that at a distance
		at[2] += 5
		switch n {
		case 25:
			b.command("/summon zombie Bob")
			b.command("/summon text Line one")
			b.command("/give " + b.name + " bow 1")
			b.command("/give " + b.name + " ender_pearl 2")
			b.command("/give " + b.name + " arrow 5")
			b.command("/give " + b.name + " diamond_sword 1")
		case 35:
			b.command(fmt.Sprintf("/tp %d.5 4 %d.5", t.x, t.z))
		}
		if n >= 36 {
			at[2] -= 5
		}
	default:
		switch n {
		case 50:
			b.command("/summon npc §aShop")
			z := first("zombie")
			if z == 0 || t.tags[z] != "Bob" {
				wrong("no zombie, or it's called %q", t.tags[z])
			}
			if x := first("falling_block"); t.tags[x] != "Line one" {
				wrong("the text is %q", t.tags[x])
			}
			b.use(0)
		case 76:
			b.letGo(0)
		case 90:
			if first("arrow") == 0 {
				wrong("no arrow")
			}
			if t.events[first("zombie")][packet.ActorEventHurt] == 0 {
				wrong("the arrow doesn't hurt the zombie at %v; bot at %v, arrow at %v, removed %v", t.moved[first("zombie")], b.at, t.moved[first("arrow")], t.removed[first("arrow")])
			}
			if !t.removed[first("arrow")] {
				wrong("the arrow stays")
			}
			if c := b.items.slots[2].Stack.Count; c != 4 {
				wrong("%d arrows left", c)
			}
			if t.names["§aShop"] == 0 {
				wrong("no NPC in %v", t.names)
			} else {
				b.attack(3, t.names["§aShop"])
			}
			t.jump = mgl32.Vec3{}
		case 95, 107, 119, 131: // the hits push it away
			v := t.moved[first("zombie")]
			b.command(fmt.Sprintf("/tp %.2f 4 %.2f", v.X(), v.Z()-2))
		case 103, 115, 127, 139:
			b.attack(3, first("zombie"))
		case 150:
			if t.events[first("zombie")][packet.ActorEventDeath] == 0 {
				wrong("the zombie lives: %v", t.events[first("zombie")])
			}
			b.command(fmt.Sprintf("/tp %d.5 4 %d.5", t.x, t.z))
		case 158:
			b.command("/summon xp 30")
		case 180:
			if !t.removed[first("zombie")] {
				wrong("the zombie's body stays")
			}
		case 200:
			if len(t.actors["minecraft:xp_orb"]) == 0 || t.taken == 0 || t.level["minecraft:player.level"] < 3 {
				wrong("experience: %d orbs, %d taken, level %v", len(t.actors["minecraft:xp_orb"]), t.taken, t.level["minecraft:player.level"])
			}
			t.thrown = t.jump.Z()
			b.use(1)
		case 235:
			if first("ender_pearl") == 0 || t.jump.Z() < t.thrown+5 {
				wrong("the ender pearl brings the bot to %v", t.jump)
			}
			t.finished = true
		}
		if n > 95 && t.jump != (mgl32.Vec3{}) {
			at = t.jump
		}
	}
	return b.input(at, 0, tick)
}

func (b *bot) checkEntities() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch t := &b.living; {
	case t.problem != nil:
		var kinds []string
		for k, ids := range t.actors {
			kinds = append(kinds, fmt.Sprintf("%s=%d", strings.TrimPrefix(k, "minecraft:"), len(ids)))
		}
		return fmt.Errorf("%w (%v)", t.problem, kinds)
	case !t.finished:
		return errors.New("the entity test needs more time")
	}
	return nil
}
