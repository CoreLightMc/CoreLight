package main

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The test of many worlds: every bot goes to another world every two seconds and walks around there.

type trip struct {
	asked, arrived int
	chunks         int // since the last arrival
	empty          int // arrivals after which no chunk came
	at             mgl32.Vec3
	actors         map[uint64]bool // the players the client shows now
	doubled        int
	last, fresh    map[protocol.ChunkPos]bool // chunks of the last world that the client still shows, and those of this one
	why            string
	left           int // arrivals with chunks of the last world, or without the nearest ones of this one
}

func (b *bot) handleTour(pk packet.Packet) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := &b.trip
	if t.actors == nil {
		t.actors, t.last, t.fresh = map[uint64]bool{}, map[protocol.ChunkPos]bool{}, map[protocol.ChunkPos]bool{}
	}
	switch pk := pk.(type) {
	case *packet.MovePlayer:
		if pk.EntityRuntimeID == b.me() && pk.Mode == packet.MoveModeTeleport {
			if t.arrived > 0 && t.chunks == 0 {
				t.empty++
			}
			t.arrived++
			ok := len(t.last) == 0
			for x := int32(-1); x <= 1; x++ {
				for z := int32(-1); z <= 1; z++ {
					ok = ok && t.fresh[protocol.ChunkPos{int32(math.Floor(float64(pk.Position.X())/16)) + x, int32(math.Floor(float64(pk.Position.Z())/16)) + z}]
				}
			}
			if !ok {
				t.left++
				if t.why == "" {
					near := 0
					for pos := range t.fresh {
						if d := (mgl32.Vec2{float32(pos[0])*16 + 8 - pk.Position.X(), float32(pos[1])*16 + 8 - pk.Position.Z()}); d.Len() < 40 {
							near++
						}
					}
					t.why = fmt.Sprintf("at %.0f: %d new chunks, %d of them near, and still the old ones %v", pk.Position, len(t.fresh), near, slices.Collect(maps.Keys(t.last)))
				}
			}
			t.chunks, t.at = 0, pk.Position
		}
	case *packet.SetSpawnPosition: // comes with every other world, before its chunks
		for pos := range t.fresh {
			t.last[pos] = true
		}
		clear(t.fresh)
	case *packet.NetworkChunkPublisherUpdate: // the client drops all that is farther away
		x, z, r := pk.Position.X()>>4, pk.Position.Z()>>4, int32(pk.Radius>>4)
		far := func(pos protocol.ChunkPos, _ bool) bool { dx, dz := pos[0]-x, pos[1]-z; return dx*dx+dz*dz >= r*r }
		maps.DeleteFunc(t.last, far)
		maps.DeleteFunc(t.fresh, far)
	case *packet.LevelChunk:
		t.chunks++
		delete(t.last, pk.Position)
		if pk.SubChunkCount > 0 {
			t.fresh[pk.Position] = true
		}
	case *packet.AddPlayer:
		if t.actors[pk.EntityRuntimeID] {
			t.doubled++
		}
		t.actors[pk.EntityRuntimeID] = true
	case *packet.RemoveActor:
		delete(t.actors, uint64(pk.EntityUniqueID))
	}
}

func (b *bot) actTour(i uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := &b.trip
	if t.arrived == 0 {
		t.at = b.conn.GameData().PlayerPosition
	}
	d := mgl32.Rotate2D(float32(i) * 0.1).Mul2x1(mgl32.Vec2{0.2, 0})
	t.at = t.at.Add(mgl32.Vec3{d.X(), 0, d.Y()})
	_ = b.conn.WritePacket(b.input(t.at, float32(i%360), i))
	if i >= 60 && i%40 == 0 {
		worlds := strings.Split(*tour, ",")
		t.asked++
		_ = b.conn.WritePacket(&packet.CommandRequest{CommandLine: "/world tp " + worlds[rand.IntN(len(worlds))], CommandOrigin: protocol.CommandOrigin{Origin: protocol.CommandOriginPlayer}})
	}
}

func (b *bot) checkTour() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := &b.trip
	last := ""
	if n := len(b.texts); n > 0 {
		last = b.texts[n-1]
	}
	if t.asked == 0 || t.arrived < t.asked-1 {
		return fmt.Errorf("%s arrived %d times of %d; the last message was %q", b.name, t.arrived, t.asked, last)
	}
	if t.left > 0 {
		return fmt.Errorf("%d of %d arrivals weren't clean; the first %s", t.left, t.arrived, t.why)
	}
	if t.doubled > 0 {
		return fmt.Errorf("%d players were shown twice", t.doubled)
	}
	return nil
}
