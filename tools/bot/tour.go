package main

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The test of many worlds: every bot goes to another world every two seconds and walks around there.

type trip struct {
	asked, arrived int
	at             mgl32.Vec3
	actors         map[uint64]bool // the players the client shows now
	doubled        int
	dim            int32
	changing       bool                       // between a change of dimension and the server's word that it's done
	shown          map[protocol.ChunkPos]bool // the chunks of this dimension
	over           int                        // chunks that came in place of others, which the real client may not draw
	bare           int                        // times without the ground at the place where the bot was put
	wrong          string
}

// handleTravel does what the real client does when its dimension changes. All bots need it.
func (b *bot) handleTravel(pk packet.Packet) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := &b.trip
	if t.shown == nil {
		t.actors, t.shown = map[uint64]bool{}, map[protocol.ChunkPos]bool{}
	}
	ground := func(at mgl32.Vec3) bool {
		for x := int32(-1); x <= 1; x++ {
			for z := int32(-1); z <= 1; z++ {
				if !t.shown[protocol.ChunkPos{int32(math.Floor(float64(at.X())/16)) + x, int32(math.Floor(float64(at.Z())/16)) + z}] {
					return false
				}
			}
		}
		return true
	}
	switch pk := pk.(type) {
	case *packet.ChangeDimension:
		if pk.Dimension == t.dim || t.changing {
			t.wrong = fmt.Sprintf("sent from dimension %d to %d, still changing: %v", t.dim, pk.Dimension, t.changing)
		}
		t.dim, t.changing, t.at = pk.Dimension, true, pk.Position
		clear(t.shown)
		clear(t.actors)
	case *packet.PlayerAction:
		if pk.ActionType == protocol.PlayerActionDimensionChangeDone && t.changing {
			if !ground(t.at) {
				t.wrong = fmt.Sprintf("no chunks at %v in dimension %d, the loading screen would stay", t.at, t.dim)
			}
			t.changing = false
			_ = b.conn.WritePacket(&packet.PlayerAction{EntityRuntimeID: b.me(), ActionType: protocol.PlayerActionDimensionChangeDone})
		}
	case *packet.MovePlayer:
		if pk.EntityRuntimeID == b.me() && pk.Mode == packet.MoveModeTeleport {
			if t.arrived++; !ground(pk.Position) {
				t.bare++
			}
			if t.dim != 0 || t.changing {
				t.wrong = fmt.Sprintf("put at %v in dimension %d, still changing: %v", pk.Position, t.dim, t.changing)
			}
			t.at = pk.Position
		}
	case *packet.NetworkChunkPublisherUpdate: // the client drops all that is farther away
		x, z, r := pk.Position.X()>>4, pk.Position.Z()>>4, int32(pk.Radius>>4)
		maps.DeleteFunc(t.shown, func(pos protocol.ChunkPos, _ bool) bool {
			dx, dz := pos[0]-x, pos[1]-z
			return dx*dx+dz*dz >= r*r
		})
	case *packet.LevelChunk:
		if pk.Dimension != t.dim {
			t.wrong = fmt.Sprintf("a chunk of dimension %d in %d", pk.Dimension, t.dim)
		}
		if t.shown[pk.Position] {
			t.over++
		}
		t.shown[pk.Position] = true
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
	if t.changing || t.dim != 0 {
		return // behind the loading screen, and at is where it leads
	}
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
	if t.wrong != "" || t.over > 0 || t.bare > 0 {
		return fmt.Errorf("%d arrivals, %d without ground, %d chunks over others; %s", t.arrived, t.bare, t.over, t.wrong)
	}
	if t.doubled > 0 {
		return fmt.Errorf("%d players were shown twice", t.doubled)
	}
	return nil
}
