package server

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"math/rand/v2"
	"testing"
	"time"

	"corelight/protocol"

	"github.com/sandertv/go-raknet"
)

// Nobody may be able to stop the server with nonsense, whatever stage of the login they are at.
func TestGarbage(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	addr := s.listener.Addr().String()
	hello := protocol.NewWriter()
	if err := protocol.Encode(hello, protocol.RequestNetworkSettingsPacket_Create(766), 766); err != nil {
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
	for i := range 40 {
		c, err := raknet.DialTimeout(addr, 5*time.Second)
		if err != nil {
			t.Fatalf("connection %d: the server doesn't answer any more: %v", i, err)
		}
		junk := make([]byte, rand.IntN(3000))
		for j := range junk {
			junk[j] = byte(rand.Uint32())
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
			c.Write(batch(make([]byte, 40<<20), true))
		}
		time.Sleep(20 * time.Millisecond)
		c.Close()
	}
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
