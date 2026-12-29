package server

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"net"
	"testing"
	"time"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/sandertv/go-raknet"
)

// Nobody may be able to stop the server with nonsense, whatever stage of the login they are at.
func TestGarbage(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	addr := s.listener.Addr().String()
	hello := protocol.NewWriter()
	if err := packet.Encode(hello, packet.RequestNetworkSettingsPacket_Create(766), 766); err != nil {
		t.Fatal(err)
	}
	batch := func(raw []byte, compressed bool) []byte {
		b := append(binary.AppendUvarint(nil, uint64(len(raw))), raw...)
		if !compressed {
			return append([]byte{0xfe}, b...)
		}
		var buf bytes.Buffer
		w, _ := flate.NewWriter(&buf, 1)
		w.Write(b)
		w.Close()
		return append([]byte{0xfe, 0}, buf.Bytes()...)
	}
	// Every abusive client has its own loopback IP. RakNet intentionally
	// blocks malformed transport packets by source IP for ten seconds;
	// a block on one client must not stop other clients from connecting.
	rng := rand.New(rand.NewPCG(1, 2))
	bomb := batch(make([]byte, 40<<20), true)
	for i := range 40 {
		ip := net.IPv4(127, 0, 0, byte(i+2))
		dialer := raknet.Dialer{UpstreamDialer: &net.Dialer{
			LocalAddr: &net.UDPAddr{IP: ip},
		}}
		c, err := dialer.DialTimeout(addr, 5*time.Second)
		if err != nil {
			t.Fatalf("connection %d from %s: the server doesn't answer: %v", i, ip, err)
		}
		junk := make([]byte, rng.IntN(3000))
		for j := range junk {
			junk[j] = byte(rng.Uint32())
		}
		switch i % 5 {
		case 0:
			c.Write(junk)
		case 1:
			c.Write(append([]byte{0xfe}, junk...))
		case 2:
			c.Write(batch(hello.Bytes(), false))
			c.Write(append([]byte{0xfe, 0}, junk...))
		case 3: // a login packet full of nonsense
			c.Write(batch(hello.Bytes(), false))
			c.Write(batch(append([]byte{1, 0, 0, 2, 254}, junk...), true))
		case 4: // a small message that becomes huge
			c.Write(batch(hello.Bytes(), false))
			c.Write(bomb)
		}
		time.Sleep(20 * time.Millisecond)
		c.Close()
	}
	// An innocent client from a different address must still complete the
	// network-settings handshake after all forty malformed inputs.
	c, err := raknet.DialTimeout(addr, 5*time.Second)
	if err != nil {
		t.Fatalf("clean connection after malformed clients: %v", err)
	}
	defer c.Close()
	if _, err := c.Write(batch(hello.Bytes(), false)); err != nil {
		t.Fatalf("clean network-settings request: %v", err)
	}
	result := make(chan error, 1)
	go func() {
		raw, err := c.ReadPacket()
		if err == nil {
			if len(raw) < 2 || raw[0] != 0xfe {
				err = fmt.Errorf("invalid batch header: %x", raw)
			} else {
				n, used := binary.Uvarint(raw[1:])
				if used <= 0 || n != uint64(len(raw)-1-used) {
					err = fmt.Errorf("invalid network-settings batch size")
				} else {
					pk, decodeErr := packet.Decode(raw[1+used:], 766, false)
					if _, ok := pk.(*packet.NetworkSettingsPacket); !ok || decodeErr != nil {
						err = fmt.Errorf("expected network settings, got %T: %v", pk, decodeErr)
					}
				}
			}
		}
		result <- err
	}()
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("clean client received no network-settings response")
	}
	c.Close()
	before := int64(0)
	s.Wait(func() { before = s.Tick(); s.Execute(s.Console(), "list") })
	time.Sleep(200 * time.Millisecond)
	s.Wait(func() {
		s.mu.RLock()
		defer s.mu.RUnlock()
		if s.Tick() == before || len(s.players) != 0 {
			t.Errorf("tick %d -> %d, %d players", before, s.Tick(), len(s.players))
		}
	})
}
