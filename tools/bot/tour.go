package main

import (
	"fmt"
	"math/rand/v2"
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
}

func (b *bot) handleTour(pk packet.Packet) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := &b.trip
	if t.actors == nil {
		t.actors = map[uint64]bool{}
	}
	switch pk := pk.(type) {
	case *packet.MovePlayer:
		if pk.EntityRuntimeID == b.me() && pk.Mode == packet.MoveModeTeleport {
			if t.arrived > 0 && t.chunks == 0 {
				t.empty++
			}
			t.arrived++
			t.chunks, t.at = 0, pk.Position
		}
	case *packet.LevelChunk:
		t.chunks++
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
	if t.doubled > 0 {
		return fmt.Errorf("%d players were shown twice", t.doubled)
	}
	return nil
}
