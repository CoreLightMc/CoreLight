package main

import (
	"errors"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The test of health and fights, for a flat world: a bot kills another one of the same version with a sword, falls from
// a height, gets effects and experience, gets hungry and eats.

type fightTest struct {
	foe        *bot // nil for the foe itself
	is         bool
	x, z       int32
	begin      uint64 // when both were ready
	attributes map[string]float32
	effects    map[int32]int32 // type -> amplifier
	events     map[uint64]map[byte]int
	added      map[string][]uint64
	removed    map[uint64]int
	pushed     int
	screen     bool // the death screen
	spawnOK    bool
	food       float32
	problem    error
	finished   bool
}

func newFight(x, z int32) fightTest {
	return fightTest{is: true, x: x, z: z, attributes: map[string]float32{}, effects: map[int32]int32{}, events: map[uint64]map[byte]int{}, added: map[string][]uint64{},
		removed: map[uint64]int{}}
}

func (b *bot) me() uint64 { return b.conn.GameData().EntityRuntimeID }

func (b *bot) handleFight(pk packet.Packet) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := &b.fight
	switch pk := pk.(type) {
	case *packet.UpdateAttributes:
		if pk.EntityRuntimeID == b.me() {
			for _, a := range pk.Attributes {
				t.attributes[a.Name] = a.Value
			}
		}
	case *packet.MobEffect:
		if pk.EntityRuntimeID == b.me() {
			if pk.Operation == packet.MobEffectRemove {
				delete(t.effects, pk.EffectType)
			} else {
				t.effects[pk.EffectType] = pk.Amplifier
			}
		}
	case *packet.ActorEvent:
		if t.events[pk.EntityRuntimeID] == nil {
			t.events[pk.EntityRuntimeID] = map[byte]int{}
		}
		t.events[pk.EntityRuntimeID][byte(pk.EventType)]++
	case *packet.SetActorMotion:
		if pk.EntityRuntimeID == b.me() {
			t.pushed++
		}
	case *packet.AddPlayer:
		t.added[pk.Username] = append(t.added[pk.Username], pk.EntityRuntimeID)
	case *packet.RemoveActor:
		t.removed[uint64(pk.EntityUniqueID)]++
	case *packet.Respawn:
		switch pk.State {
		case packet.RespawnStateSearchingForSpawn:
			t.screen = true
			_ = b.conn.WritePacket(&packet.Respawn{Position: pk.Position, State: packet.RespawnStateClientReadyToSpawn, EntityRuntimeID: b.me()})
		case packet.RespawnStateReadyToSpawn:
			t.spawnOK = true
		}
	}
}

func (b *bot) attack(slot int, target uint64) {
	b.hold(slot)
	_ = b.conn.WritePacket(&packet.InventoryTransaction{TransactionData: &protocol.UseItemOnEntityTransactionData{TargetEntityRuntimeID: target,
		ActionType: protocol.UseItemOnEntityActionAttack, HotBarSlot: int32(slot), HeldItem: b.items.slots[slot], Position: b.at}})
}

func (b *bot) use(slot int) {
	b.hold(slot)
	_ = b.conn.WritePacket(&packet.InventoryTransaction{TransactionData: &protocol.UseItemTransactionData{ActionType: protocol.UseItemActionClickAir,
		BlockFace: -1, HotBarSlot: int32(slot), HeldItem: b.items.slots[slot], Position: b.at}})
}

// actFight does what is due in this tick and returns the packet that says how the bot moves.
func (b *bot) actFight(tick uint64) packet.Packet {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := &b.fight
	if t.foe == nil {
		return b.input(b.at, 0, tick)
	}
	f := &t.foe.fight
	wrong := func(format string, a ...any) {
		if t.problem == nil {
			t.problem = fmt.Errorf(format, a...)
		}
	}
	is := func(b *fightTest, name string, want float64) {
		if got := b.attributes["minecraft:"+name]; math.Abs(float64(got)-want) > 0.001 {
			wrong("%s is %v instead of %v", name, got, want)
		}
	}
	// theirID is the foe as this bot sees it. Behind a proxy that isn't the number the foe has for itself.
	theirID := func() uint64 {
		if ids := t.added[t.foe.name]; len(ids) > 0 {
			return ids[0]
		}
		return 0
	}
	theirs := func(check func()) {
		t.foe.mu.Lock()
		defer t.foe.mu.Unlock()
		check()
	}
	at := mgl32.Vec3{float32(t.x) + 0.5, 4 + 1.62, float32(t.z) + 0.5}
	if t.begin == 0 {
		switch {
		case tick >= 20 && tick%20 == 0 && len(t.added[t.foe.name]) > 0:
			t.begin = tick
			for _, c := range []string{"/gamemode s", "/gamemode s " + t.foe.name, "/clear", "/clear " + t.foe.name, fmt.Sprintf("/tp %d.5 4 %d.5", t.x, t.z),
				fmt.Sprintf("/tp %s %d.5 4 %d.5", t.foe.name, t.x, t.z+2)} {
				b.command(c)
			}
		}
		return b.input(b.at, 0, tick)
	}
	n := tick - t.begin
	if n < 25 {
		return b.input(b.at, 0, tick)
	}
	const falls, eats = 150, 210
	switch n {
	case 25:
		b.command("/give " + b.name + " diamond_sword 1")
		b.command("/give " + b.name + " bread 2")
		b.command("/xp 5L")
		b.command("/effect " + b.name + " speed 5 1")
	case 65, 80:
		ids := t.added[t.foe.name]
		b.attack(0, ids[len(ids)-1])
	case 75:
		theirs(func() {
			if f.attributes["minecraft:health"] == 20 {
				wrong("the hit did nothing: the foe is at %v, seen as %v, slot 0 is %v", t.foe.at, t.added[t.foe.name], b.itemOf(b.items.slots[0].Stack))
			}
			is(f, "health", 12)
			if f.pushed == 0 {
				wrong("the hit doesn't push")
			}
			if f.events[t.foe.me()][packet.ActorEventHurt] == 0 || t.events[theirID()][packet.ActorEventHurt] == 0 {
				wrong("the hit can't be seen")
			}
		})
		is(t, "player.level", 5)
		is(t, "movement", 0.14)
		if a, ok := t.effects[packet.EffectSpeed]; !ok || a != 1 {
			wrong("no speed effect")
		}
	case 95: // the third hit kills
		ids := t.added[t.foe.name]
		b.attack(0, ids[len(ids)-1])
	case 105:
		theirs(func() {
			is(f, "health", 0)
			if !f.screen || !f.spawnOK || t.events[theirID()][packet.ActorEventDeath] == 0 {
				wrong("death: screen %v, answer %v, seen %v", f.screen, f.spawnOK, t.events[theirID()])
			}
		})
	case 125:
		if t.removed[theirID()] == 0 {
			wrong("the body stays")
		}
		_ = t.foe.conn.WritePacket(&packet.PlayerAction{EntityRuntimeID: t.foe.me(), ActionType: protocol.PlayerActionRespawn})
	case 140:
		theirs(func() { is(f, "health", 20) })
		b.command(fmt.Sprintf("/tp %s %d.5 4 %d.5", t.foe.name, t.x, t.z+2))
	case falls:
		if len(t.added[t.foe.name]) < 2 {
			wrong("the foe didn't come back")
		}
		if len(t.effects) != 0 {
			wrong("the effects %v don't end", t.effects)
		}
		is(t, "movement", 0.1)
		b.command(fmt.Sprintf("/tp %d.5 14 %d.5", t.x, t.z))
	case falls + 40:
		if got := t.attributes["minecraft:health"]; got != 14 { // who isn't hungry heals by 1 every 80 ticks, which may be now
			is(t, "health", 13)
		}
		b.command("/effect " + b.name + " hunger 1 63")
	case eats + 20:
		if t.food = t.attributes["minecraft:player.hunger"]; t.food >= 15 || t.food <= 0 {
			wrong("hunger is %v", t.food)
		}
		b.use(1)
	case eats + 20 + 36:
		b.use(1)
	case eats + 20 + 50:
		is(t, "player.hunger", float64(t.food)+5)
		if c := b.items.slots[1].Stack.Count; c != 1 {
			wrong("%d bread left", c)
		}
		t.finished = true
	}
	if n >= falls && n < falls+40 {
		at[1] += max(0, 10-0.8*max(0, float32(n)-falls-12))
	}
	return b.input(at, 0, tick)
}

func (b *bot) checkFight() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.fight.foe == nil:
		return nil
	case b.fight.problem != nil:
		return b.fight.problem
	case !b.fight.finished:
		return errors.New("the fight test needs more time, or the foe didn't come")
	}
	return nil
}
