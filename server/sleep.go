package server

import (
	"slices"
	"strings"

	"corelight/block"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

const (
	nightStarts = 12542 // from here on players can sleep
	nightEnds   = 23460
	sleepTicks  = 100 // how long all must sleep until it's morning
)

// PlayerBedEnterEvent is called before a player lies down in a bed.
type PlayerBedEnterEvent struct {
	Cancellable
	Player *Player
	World  *World
	Pos    world.BlockPos // where the head lies
}

// PlayerBedLeaveEvent is called when a player gets up.
type PlayerBedLeaveEvent struct {
	Player *Player
	World  *World
	Pos    world.BlockPos
}

// NightSkipEvent is called when everyone in a world sleeps and the night would end.
type NightSkipEvent struct {
	Cancellable
	World *World
}

// PlayerRespawnAnchorUseEvent is called when a player clicks on a charged respawn anchor. In a Nether world it becomes the player's
// spawn, elsewhere it explodes.
type PlayerRespawnAnchorUseEvent struct {
	Cancellable
	Player   *Player
	World    *World
	Pos      world.BlockPos
	Explodes bool // plugins may change it
}

type sleep struct {
	at    world.BlockPos // the head of the bed
	from  Vec3           // where the player stood before
	since int64
}

// Nether tells whether the world is one of the Nether.
func (w *World) Nether() bool {
	kind, _ := w.storage.Level.Generator()
	return strings.EqualFold(kind, "nether") || strings.EqualFold(kind, "hell")
}

// Night tells whether players can sleep now.
func (w *World) Night() bool {
	t := (w.time%dayTicks + dayTicks) % dayTicks
	return t >= nightStarts && t < nightEnds
}

// translated shows a text of the game itself, in the language of the player.
func (p *Player) translated(key string, params ...string) {
	p.Send(packet.TextPacket_Translation("%"+key, params))
}

// bedParts finds the head and the foot of a bed.
func (w *World) bedParts(pos world.BlockPos, id block.ID) (head, foot world.BlockPos, ok bool) {
	f, ok := id.OtherHalf()
	other := side(pos, f)
	if o := w.loaded(other); !ok || o == block.Missing || !o.Is(id) {
		return pos, pos, false
	}
	if id.Bit("head_piece_bit") {
		return pos, other, true
	}
	return other, pos, true
}

func (p *Player) useBed(pos world.BlockPos, id block.ID) {
	w := p.loc.World
	head, foot, ok := w.bedParts(pos, id)
	switch {
	case !ok:
		p.translated("tile.bed.notValid")
		return
	case Distance(p.loc.Pos, middle(head)) > 4 && Distance(p.loc.Pos, middle(foot)) > 4:
		p.translated("tile.bed.tooFar")
		return
	case w.Nether():
		if !Call(p.s, &PlayerBedEnterEvent{Player: p, World: w, Pos: head}).Cancelled() && w.Block(pos) == id {
			w.SetBlock(head, block.Air())
			w.SetBlock(foot, block.Air())
			w.Update(head, foot)
			w.explode(middle(head), 5, true, false, nil)
		}
		return
	case id.Bit("occupied_bit") && slices.ContainsFunc(w.players, func(o *Player) bool { return o.asleep != nil && o.asleep.at == head }):
		p.translated("tile.bed.occupied")
		return
	}
	at := Location{World: w, Pos: middle(head), rest: true}
	if old := p.respawnAt; old == nil || !old.rest || old.World != w || old.Block() != head {
		p.SetSpawn(&at)
		p.translated("tile.bed.respawnSet")
	}
	if !w.Night() {
		p.translated("tile.bed.noSleep")
		return
	}
	p.sleepIn(head)
}

// sleepIn lays the player down in a bed.
func (p *Player) sleepIn(head world.BlockPos) bool {
	w := p.loc.World
	if p.asleep != nil || p.dead || Call(p.s, &PlayerBedEnterEvent{Player: p, World: w, Pos: head}).Cancelled() || w.Block(head).Vanilla() != "bed" ||
		p.closed.Load() || p.dead || p.loc.World != w {
		return false
	}
	p.stopUsing()
	p.stopBreaking()
	w.occupy(head, true)
	p.asleep = &sleep{at: head, from: p.loc.Pos, since: p.now}
	p.relocate(Vec3{X: float64(head.X) + 0.5, Y: float64(head.Y) + 0.6875, Z: float64(head.Z) + 0.5})
	p.broadcastMove(true) // the client of the player goes there by itself, and would get up if it was told
	p.sendMetadata()
	return true
}

func (w *World) occupy(head world.BlockPos, on bool) {
	id := w.loaded(head)
	if id == block.Missing || id.Vanilla() != "bed" {
		return
	}
	a, b, _ := w.bedParts(head, id)
	for _, q := range []world.BlockPos{a, b} {
		if o := w.loaded(q); o != block.Missing && o.Is(id) {
			w.change(q, o.WithBit("occupied_bit", on))
		}
	}
}

// Sleeping tells whether the player lies in a bed.
func (p *Player) Sleeping() bool { return p.asleep != nil }

// WakeUp gets the player out of bed, to a free place next to it.
func (p *Player) WakeUp() { p.wake(true) }

// wake is WakeUp. tell is false if the player leaves the world.
func (p *Player) wake(tell bool) {
	s := p.asleep
	if s == nil {
		return
	}
	p.asleep = nil
	w := p.home.Load()
	if w == nil {
		return
	}
	w.occupy(s.at, false)
	to := s.from
	if w.Block(s.at).Vanilla() == "bed" {
		if l, ok := w.restingPlace(s.at); ok && !solid(w.Block(l.Block())) {
			to = l.Pos // there may be no free place at all
		}
	}
	if !tell || p.closed.Load() {
		w.places, p.loc.Pos = nil, to
	} else {
		p.relocate(to)
		p.s.send(append(p.Viewers(), p), packet.AnimatePacket_Create(p.id, packet.AnimatePacket_ACTION_STOP_SLEEP, 0, nil, types.HandSlot_MAINHAND))
		p.sendMetadata()
		p.sendPosition(packet.MovePlayerPacket_MODE_TELEPORT)
		p.broadcastMove(true)
	}
	Call(p.s, &PlayerBedLeaveEvent{Player: p, World: w, Pos: s.at})
}

// tickSleep wakes those whose bed is gone, and ends the night when all sleep.
func (w *World) tickSleep() {
	if w.now%10 != 0 {
		return
	}
	some, all := false, true
	for _, p := range w.here() {
		switch s := p.asleep; {
		case s != nil && w.loaded(s.at).Vanilla() != "bed":
			p.WakeUp()
			all = false
		case s != nil:
			some = true
			all = all && p.now-s.since >= sleepTicks
		case p.mode != Spectator:
			all = false
		}
	}
	if !some || !all && w.Night() {
		return
	}
	if all && w.Night() {
		if Call(w.s, &NightSkipEvent{World: w}).Cancelled() {
			return
		}
		if !w.TimeStopped {
			w.SetTime(w.time - w.time%dayTicks + dayTicks)
		}
	}
	for _, p := range w.here() {
		p.WakeUp()
	}
}

// ---- coming back to a bed or an anchor

// restingPlace is where a player comes back who has slept in a bed or used an anchor. ok is false if it's gone.
func (w *World) restingPlace(at world.BlockPos) (to Location, ok bool) {
	id := w.Block(at)
	around := []world.BlockPos{at}
	switch id.Vanilla() {
	case "bed":
		if _, foot, ok := w.bedParts(at, id); ok {
			around = append(around, foot)
		}
	case "respawn_anchor":
		charge := id.Int("respawn_anchor_charge")
		if charge == 0 {
			return to, false
		}
		w.change(at, id.WithInt("respawn_anchor_charge", charge-1))
		w.Sound(at, types.LevelSoundEvent_RESPAWN_ANCHOR_DEPLETE)
	default:
		return to, false
	}
	free := func(p world.BlockPos) bool {
		id := w.Block(p)
		return !solid(id) && !id.Liquid() && !id.Fire()
	}
	for _, y := range []int32{0, -1, 1} {
		for _, p := range around {
			for x := int32(-1); x <= 1; x++ {
				for z := int32(-1); z <= 1; z++ {
					q := p.Add(x, y, z)
					if below := w.Block(side(q, block.Down)); free(q) && free(side(q, block.Up)) && solid(below) && below.Vanilla() != "bed" {
						return Location{World: w, Pos: Vec3{X: float64(q.X) + 0.5, Y: float64(q.Y), Z: float64(q.Z) + 0.5}}, true
					}
				}
			}
		}
	}
	return Location{World: w, Pos: Vec3{X: float64(at.X) + 0.5, Y: float64(at.Y) + 1, Z: float64(at.Z) + 0.5}}, true
}

// landing finds the exact place for someone who comes to a world.
func (p *Player) landing(to Location) Location {
	if to.rest {
		l, ok := to.World.restingPlace(to.Block())
		if ok {
			return l
		}
		p.respawnAt = nil
		p.translated("tile.bed.notValid")
		to = Location{World: to.World, spawn: true}
	}
	if to.spawn {
		return to.World.SafeSpawn()
	}
	return to
}

func (p *Player) useAnchor(pos world.BlockPos, id block.ID) bool {
	w, held := p.loc.World, p.HeldItem()
	charge := id.Int("respawn_anchor_charge")
	if held.Name == "minecraft:glowstone" && charge < 4 {
		if p.useUp(held) {
			w.change(pos, id.WithInt("respawn_anchor_charge", charge+1))
			w.Sound(pos, types.LevelSoundEvent_RESPAWN_ANCHOR_CHARGE)
		}
		return true
	}
	if charge == 0 {
		return false
	}
	e := Call(p.s, &PlayerRespawnAnchorUseEvent{Player: p, World: w, Pos: pos, Explodes: !w.Nether()})
	if e.Cancelled() || w.Block(pos) != id {
		return true
	}
	if e.Explodes {
		w.SetBlock(pos, block.Air())
		w.Update(pos)
		w.explode(middle(pos), 5, true, false, nil)
		return true
	}
	if old := p.respawnAt; old == nil || !old.rest || old.World != w || old.Block() != pos {
		p.SetSpawn(&Location{World: w, Pos: middle(pos), rest: true})
		p.translated("tile.respawn_anchor.respawnSet")
		w.Sound(pos, types.LevelSoundEvent_RESPAWN_ANCHOR_SET_SPAWN)
	}
	return true
}
