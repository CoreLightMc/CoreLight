package server

import (
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"corelight/network"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// simulate joins with a client that answers like the game does.
func simulate(t *testing.T, s *Server, name string, proto int64, messages ...chan<- string) (c *SimulatedClient, refused chan string) {
	t.Helper()
	skin, err := NewSkin("test", 64, 64, make([]byte, 64*64*4), "", "")
	if err != nil {
		t.Fatal(err)
	}
	refused = make(chan string, 1)
	var id int64
	var mu sync.Mutex
	c = &SimulatedClient{Name: name, Skin: skin, Protocol: proto, Ping: 10 * time.Millisecond}
	c.Receive = func(pk packet.Packet) {
		mu.Lock()
		defer mu.Unlock()
		var err error
		switch pk := pk.(type) {
		case *packet.TextPacket:
			for _, ch := range messages {
				select {
				case ch <- pk.Message:
				default:
					t.Errorf("unexpected message flood")
				}
			}
		case *packet.ResourcePacksInfoPacket:
			err = c.Send(packet.ResourcePackClientResponsePacket_Create(types.ResourcePackClientResponseStatus_HAVE_ALL_PACKS, nil))
		case *packet.ResourcePackStackPacket:
			err = c.Send(packet.ResourcePackClientResponsePacket_Create(types.ResourcePackClientResponseStatus_COMPLETED, nil))
		case *packet.StartGamePacket:
			id = pk.ActorRuntimeId
			err = c.Send(packet.RequestChunkRadiusPacket_Create(4, 4))
		case *packet.PlayStatusPacket:
			if pk.Status == packet.PlayStatusPacket_PLAYER_SPAWN {
				err = c.Send(packet.SetLocalPlayerAsInitializedPacket_Create(id))
			}
		case *packet.PlayerActionPacket:
			err = c.Send(packet.PlayerActionPacket_Create(id, types.PlayerAction_DIMENSION_CHANGE_ACK, types.NewBlockPosition(0, 0, 0), types.NewBlockPosition(0, 0, 0), 0))
		case *packet.DisconnectPacket:
			select {
			case refused <- *pk.Message:
			default:
			}
		}
		if err != nil {
			t.Errorf("%s: %v", pk.PacketName(), err)
		}
	}
	if err := s.Simulate(c); err != nil {
		t.Fatal(err)
	}
	return c, refused
}

// Simulated players of every version must get in, walk, go to another world and leave, and nothing about them may be saved.
func TestSimulated(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ops.txt"), []byte("boss\n"), 0o644)
	s := start(t, dir)
	defer stop(t, s)
	var other *World
	s.Wait(func() { other, _ = s.CreateWorld("other", "flat", "", 1) })
	var wg sync.WaitGroup
	for _, proto := range protocol.ACCEPTED_PROTOCOL {
		wg.Go(func() {
			name := "sim" + string(rune('a'+proto%26)) + string(rune('a'+proto/26%26)) + string(rune('a'+proto/676%26))
			c, _ := simulate(t, s, name, proto)
			eventually(t, "joining", func() bool { return s.Player(name) != nil })
			p := s.Player(name)
			var at Vec3
			walk := func(x float64) {
				p.Do(func() { at = p.Location().Pos })
				eventually(t, "being where the server says", func() bool {
					done := make(chan bool, 1)
					p.Do(func() {
						at = p.Location().Pos
						done <- p.awaiting == nil && p.arriving == nil
					})
					in := packet.NewPlayerAuthInputPacket()
					in.InputFlags = types.NewBitSet(types.PlayerAuthInputFlags_NUMBER_OF_FLAGS)
					ok := <-done
					in.Position = Vec3{X: at.X, Y: at.Y + eyeHeight, Z: at.Z}
					if err := c.Send(in); err != nil {
						t.Error(err)
					}
					time.Sleep(20 * time.Millisecond)
					return ok
				})
				to := at.X + x
				in := packet.NewPlayerAuthInputPacket()
				in.InputFlags = types.NewBitSet(types.PlayerAuthInputFlags_NUMBER_OF_FLAGS)
				in.Position = Vec3{X: to, Y: at.Y + eyeHeight, Z: at.Z}
				if err := c.Send(in); err != nil {
					t.Error(err)
				}
				eventually(t, "walking", func() bool {
					done := make(chan bool, 1)
					return p.Do(func() { done <- math.Abs(p.Location().Pos.X-to) < 0.01 }) && <-done
				})
			}
			walk(0.2)
			p.Do(func() { p.Teleport(other.SpawnLocation()) })
			eventually(t, "going to another world", func() bool { return p.World() == other })
			walk(-0.3)
			if !p.Simulated() {
				t.Error("the player doesn't say that it's simulated")
			}
			if down, up := c.Traffic(); down < 10000 || up == 0 {
				t.Errorf("protocol %d: only %d bytes sent and %d received", proto, down, up)
			}
			c.Leave()
			eventually(t, "leaving", func() bool { return s.Player(name) == nil })
			<-c.Done()
		})
	}
	wg.Wait()

	real := fake(s, "Real")
	s.mu.Lock()
	s.players["real"] = real
	s.mu.Unlock()
	if _, refused := simulate(t, s, "real", 0); <-refused != "Someone with this name is already playing" {
		t.Error("a simulated player took the name of a real one")
	}
	s.mu.Lock()
	delete(s.players, "real")
	s.mu.Unlock()
	for _, name := range []string{"Boss", "../evil", ""} {
		if err := s.Simulate(&SimulatedClient{Name: name, Skin: real.Skin()}); err == nil {
			t.Errorf("the name %q was taken", name)
		}
	}
	if files, _ := os.ReadDir(filepath.Join(dir, "players")); len(files) > 0 {
		t.Errorf("%d players were saved", len(files))
	}
}

// Someone who doesn't take what is sent must not fill the memory.
func TestSimulatedFlood(t *testing.T) {
	_, c, err := network.Simulate(&network.Login{Name: "x"}, protocol.CURRENT_PROTOCOL, 0, network.Compression{}, network.Limits{}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 10000 {
		if err = c.Send(packet.NetworkStackLatencyPacket_Response(1)); err != nil {
			break
		}
	}
	if err == nil {
		t.Error("the queue has no end")
	}
	c.Close()
	if _, err := c.ReadPacket(); err == nil {
		if err := c.Send(packet.NetworkStackLatencyPacket_Response(1)); err == nil {
			t.Error("a closed client can send")
		}
	}
}
