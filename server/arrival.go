package server

import (
	"corelight/network"
	"corelight/protocol"
	"corelight/world"
)

// The client doesn't know that there are several worlds. It keeps showing the chunks of the last one until others are sent in
// their place. So a player who comes to a world first gets the chunks around the place where they will stand. When those are sent, all
// that is left of the last world is emptied and the player goes to their place; the other chunks follow.

const arrivalTicks = 60 // how long to wait for the nearest chunks at most

// arrival is a player's way into a world.
type arrival struct {
	need  map[world.ChunkPos]struct{} // the nearest chunks that aren't sent yet
	until int64
}

// appear shows the new world to a player who comes from another one.
func (p *Player) appear() {
	if p.viewDistance == 0 {
		return
	}
	if !p.joined.Load() {
		p.blank()
		p.sendPosition(protocol.MovePlayerPacket_MODE_TELEPORT)
		p.orderChunks()
		return
	}
	p.startArriving()
	p.orderChunks()
	p.sendTime()
	w := p.loc.World
	p.Send(protocol.SetDifficultyPacket_Create(int64(w.Difficulty())), protocol.SetSpawnPositionPacket_WorldSpawn(netPos(w.Spawn()), protocol.DimensionIds_OVERWORLD))
	p.updateSeen()
}

func (p *Player) startArriving() {
	a := &arrival{need: map[world.ChunkPos]struct{}{}, until: p.now + arrivalTicks}
	at := p.loc.Block().Chunk()
	for _, o := range chunkOffsets(2) {
		pos := world.ChunkPos{X: at.X + o.X, Z: at.Z + o.Z}
		if _, ok := p.known[pos]; !ok {
			a.need[pos] = struct{}{}
		}
	}
	p.arriving, p.hurry = a, true
}

// checkArrival lets the player go to their place when the chunks around it are there.
func (p *Player) checkArrival() {
	a := p.arriving
	if a == nil || len(a.need) > 0 && p.now < a.until {
		return
	}
	p.arriving = nil
	p.blank()
	p.sendPosition(protocol.MovePlayerPacket_MODE_TELEPORT)
	p.updateSeen()
	p.broadcastMove(true)
}

// blank empties chunks of the last world that the client still shows.
func (p *Player) blank() {
	if len(p.stale) == 0 {
		return
	}
	proto := p.Protocol()
	empty := world.NewChunk(world.Ocean)
	var list []protocol.Packet
	send := func() {
		b, err := network.Batch(proto, p.s.compression(), list...)
		if err != nil {
			p.s.Log.Error("empty chunks couldn't be sent", "player", p.Name(), "err", err)
		}
		p.conn.SendBatch(b, nil)
		list = list[:0]
	}
	for pos := range p.stale {
		if list = append(list, chunkPacket(pos, empty, proto)); len(list) == 100 {
			send()
		}
	}
	if len(list) > 0 {
		send()
	}
	clear(p.stale)
}
