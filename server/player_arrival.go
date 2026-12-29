package server

import (
	"slices"
	"sync"

	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// The client doesn't know that there are several worlds. If it only got other chunks in place of the old ones, it would go on showing
// pictures of the last world: it draws a chunk that it already has again only when something in it changes. What it does throw away
// with everything is a dimension. So a player who goes to another world is sent to an empty nether far away, and from there back to
// the overworld, this time with the chunks of the new world. The client shows a loading screen meanwhile.

type arrivalStage int

const (
	leaving  arrivalStage = iota // the client goes to the empty nether
	coming                       // it comes back, and the nearest chunks are being sent
	entering                     // it has them and finishes the loading screen
)

const (
	arrivalTicks = 60  // how long to wait for the nearest chunks at most
	answerTicks  = 200 // and for the client
	farAway      = 2000
)

// arrival is a player's way into a world.
type arrival struct {
	stage    arrivalStage
	until    int64
	answered bool                        // the client has finished the last change of dimension
	need     map[world.ChunkPos]struct{} // the nearest chunks that aren't sent yet
	at       Vec3                        // where the client was told to come back
	again    bool                        // the player went on to another world meanwhile
}

// open tells whether the client can take chunks.
func (a *arrival) open() bool { return a == nil || a.stage != leaving && !a.again }

// appear shows the new world to a player who comes from another one.
func (p *Player) appear() {
	if p.viewDistance == 0 {
		return
	}
	if !p.joined.Load() { // the first loading screen is still there
		p.sendPosition(packet.MovePlayerPacket_MODE_TELEPORT)
		p.orderChunks()
		return
	}
	switch a := p.arriving; {
	case a == nil:
		p.arriving = &arrival{}
		p.travelling.Store(true)
		p.leaveDimension()
	case a.stage == coming: // it must finish that first, but the chunks won't come any more
		a.again = true
		p.Send(emptyChunks(a.at, types.DimensionIds_OVERWORLD, p.Protocol())...)
		p.finishDimension()
	case a.stage == entering:
		a.again = true
	}
	p.orderChunks()
}

func (p *Player) leaveDimension() {
	a := p.arriving
	*a = arrival{stage: leaving, until: p.now + answerTicks}
	far := p.loc.Pos
	far.X += farAway
	far.Z += farAway
	p.changeDimension(types.DimensionIds_NETHER, far, far)
	p.Send(packet.NetworkChunkPublisherUpdatePacket_Create(netPos(blockAt(far)), 3*16, nil))
	p.Send(emptyChunks(far, types.DimensionIds_NETHER, p.Protocol())...)
	p.dimensionDone()
}

func (p *Player) enterDimension() {
	a := p.arriving
	a.stage, a.until, a.answered, a.at = coming, p.now+arrivalTicks, false, p.loc.Pos
	p.hurry = true
	from := a.at
	from.X -= farAway
	from.Z -= farAway
	p.changeDimension(types.DimensionIds_OVERWORLD, from, a.at)
	p.needNearest()
	p.orderChunks()
	w := p.loc.World
	p.sendTime()
	p.Send(packet.SetDifficultyPacket_Create(int64(w.Difficulty())), packet.SetSpawnPositionPacket_WorldSpawn(netPos(w.Spawn()), types.DimensionIds_OVERWORLD))
}

// finishDimension lets the client end the loading screen.
func (p *Player) finishDimension() {
	a := p.arriving
	a.stage, a.until, a.answered = entering, p.now+answerTicks, false
	p.Send(packet.PlayStatusPacket_Create(packet.PlayStatusPacket_PLAYER_SPAWN))
	p.dimensionDone()
}

func (p *Player) changeDimension(id int64, from, to Vec3) {
	p.Send(packet.MovePlayerPacket_Simple(p.id, offset(from), p.loc.Pitch, p.loc.Yaw, p.headYaw, packet.MovePlayerPacket_MODE_RESET, false, 0, 0),
		packet.ChangeDimensionPacket_Create(id, offset(to), true, nil),
		packet.StopSoundPacket_Create("", true, true)) // or else it plays the sound of a portal
}

// dimensionDone is something that the client says, but it also waits to hear it from the server.
func (p *Player) dimensionDone() {
	p.Send(packet.PlayerActionPacket_Create(p.id, types.PlayerAction_DIMENSION_CHANGE_ACK, types.NewBlockPosition(0, 0, 0), types.NewBlockPosition(0, 0, 0), 0))
}

// dimensionAnswer is called when the client has changed its dimension.
func (p *Player) dimensionAnswer() {
	if a := p.arriving; a != nil && a.stage != coming {
		a.answered = true
	}
}

func (p *Player) needNearest() {
	a := p.arriving
	a.need = map[world.ChunkPos]struct{}{}
	at := p.loc.Block().Chunk()
	for _, o := range chunkOffsets(2) {
		pos := world.ChunkPos{X: at.X + o.X, Z: at.Z + o.Z}
		if _, ok := p.known[pos]; !ok {
			a.need[pos] = struct{}{}
		}
	}
}

// checkArrival brings the player a step further on the way into a world.
func (p *Player) checkArrival() {
	a := p.arriving
	if a == nil {
		return
	}
	p.safeTicks = max(p.safeTicks, 2) // nobody can defend themselves behind a loading screen
	late := p.now >= a.until
	switch a.stage {
	case leaving:
		if a.answered || late {
			p.enterDimension()
		}
	case coming:
		if len(a.need) == 0 || late {
			p.finishDimension()
		}
	case entering:
		switch {
		case !a.answered && !late:
		case a.again:
			p.leaveDimension()
		case len(a.need) == 0 || late:
			p.settleIn()
		}
	}
}

// settleIn puts the player at their place, and sends what the client forgets with the dimension.
func (p *Player) settleIn() {
	p.arriving = nil
	p.travelling.Store(false)
	p.sendPosition(packet.MovePlayerPacket_MODE_TELEPORT)
	for _, e := range p.Effects() {
		p.sendEffect(e, false)
	}
	p.dirtyAttributes, p.dirtyMetadata = true, true
	p.sendAbilities()
	p.view.sendAll = true
	p.renewBossBar()
	p.updateSeen()
	p.broadcastMove(true)
	list := p.whenThere
	p.whenThere = nil
	for _, f := range list {
		f()
	}
}

// onceThere calls f now, or behind the loading screen of another world. It may be called from anywhere.
func (p *Player) onceThere(f func()) {
	if !p.travelling.Load() {
		f()
		return
	}
	p.Do(func() {
		if p.arriving == nil {
			f()
		} else {
			p.whenThere = append(p.whenThere, f)
		}
	})
}

// emptyChunks are chunks around a place without anything in them. The client doesn't finish a loading screen without chunks.
func emptyChunks(around Vec3, dimension, proto int64) []packet.Packet {
	at := blockAt(around).Chunk()
	var out []packet.Packet
	for x := int32(-3); x <= 3; x++ {
		for z := int32(-3); z <= 3; z++ {
			pos := world.ChunkPos{X: at.X + x, Z: at.Z + z}
			if dimension == types.DimensionIds_OVERWORLD {
				out = append(out, chunkPacket(pos, emptyChunk(), proto))
				continue
			}
			out = append(out, packet.LevelChunkPacket_Create(types.NewChunkPosition(int64(pos.X), int64(pos.Z)), dimension, 1, nil, false, nil, emptyNether(), false))
		}
	}
	return out
}

var emptyChunk = sync.OnceValue(func() *world.Chunk { return world.NewChunk(world.Ocean) })

// emptyNether is the content of a chunk in the nether, which is 8 cubes high: one cube without layers, the biomes and no border.
var emptyNether = sync.OnceValue(func() string {
	const hell = 8
	b := []byte{8, 0}
	biomes := world.NewPaletted(hell)
	for range 8 {
		b = appendLayer(b, biomes, func(v uint32) int64 { return int64(v) })
	}
	return string(slices.Concat(b, []byte{0}))
})
