package network

import (
	"bytes"
	"io"
	"math"
	"slices"
	"testing"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"github.com/klauspost/compress/flate"
)

func moves(n int) (of []int64, out []packet.Packet) {
	for i := range n {
		a := float64(i) * 1.7
		of = append(of, int64(1000+i))
		out = append(out, packet.MoveActorAbsolutePacket_Create(int64(1000+i), types.Vector3{X: 100 + 16*math.Sin(a), Y: 65.62, Z: 200 + 16*math.Cos(a)}, 10, math.Mod(a*57, 360), math.Mod(a*57, 360), 1))
	}
	return of, out
}

// unpack reads a batch the way the game does and returns whom its movements are about.
func unpack(t *testing.T, proto int64, b []byte) (out []int64) {
	t.Helper()
	r := bytes.NewReader(b)
	kind := byte(0)
	if proto >= protocol.PROTOCOL_1_20_60 {
		kind, _ = r.ReadByte()
	}
	if kind == 0 { // compressed: nothing may be left after the last block
		if _, err := io.Copy(io.Discard, flate.NewReader(r)); err != nil || r.Len() != 0 {
			t.Fatal("the game couldn't read the batch:", err, r.Len(), "bytes are left")
		}
	}
	b, err := (&Conn{protocol: proto}).decompress(b)
	if err != nil {
		t.Fatal(err)
	}
	for len(b) > 0 {
		n := int(b[0])
		if b[0] > 127 {
			t.Fatal("a movement is long")
		}
		pk, err := packet.Decode(b[1:1+n], proto, false)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, pk.(*packet.MoveActorAbsolutePacket).ActorRuntimeId)
		b = b[1+n:]
	}
	return out
}

// A batch that is put together out of ready parts must be the same for the game as one that is made at once.
func TestAssembler(t *testing.T) {
	big, bigPackets := moves(200)
	small, smallPackets := moves(5)
	one, onePacket := moves(1)
	for _, proto := range []int64{protocol.PROTOCOL_1_20_50, protocol.PROTOCOL_1_21_50, protocol.CURRENT_PROTOCOL} {
		if !protocol.Supported(proto) {
			t.Fatal(proto)
		}
		for _, except := range []int64{0, 1000, 1003, 1199} {
			for _, threshold := range []int{0, 256, 1 << 20} {
				var a assembler
				var want []int64
				comp := Compression{Level: 1, Threshold: threshold}
				for range 2 { // it's used again and again
					want = want[:0]
					for _, part := range []*Shared{ShareAbout(one, onePacket), ShareAbout(big, bigPackets), ShareAbout(small, smallPackets), ShareAbout(big, bigPackets), Share(onePacket...)} {
						f := part.form(proto, 1)
						if f.err != nil {
							t.Fatal(f.err)
						}
						for _, pk := range part.packets {
							if id := pk.(*packet.MoveActorAbsolutePacket).ActorRuntimeId; id != except || part.of == nil {
								want = append(want, id)
							}
						}
						a.addShared(part, f, except)
					}
					if got := unpack(t, proto, a.batch(proto, comp)); !slices.Equal(got, want) {
						t.Fatalf("version %d, without %d, threshold %d: %d movements, not %d", proto, except, threshold, len(got), len(want))
					}
				}
			}
		}
	}
	for _, n := range []int{1, 3, 10, 30, 100, 500} {
		of, pks := moves(n)
		f := ShareAbout(of, pks).form(protocol.CURRENT_PROTOCOL, 1)
		var b bytes.Buffer
		deflatePart(&b, f.raw, 1)
		t.Logf("%d movements: %d bytes, compressed %d", n, len(f.raw), b.Len())
	}
	var long assembler
	long.add(piece{raw: make([]byte, 200_000)})
	if b, err := (&Conn{protocol: protocol.PROTOCOL_1_20_50}).decompress(long.batch(protocol.PROTOCOL_1_20_50, Compression{Level: 1, Threshold: 1 << 20})); err != nil || len(b) != 200_000 {
		t.Error(len(b), err)
	}
}

// What is sent while the connection is held goes out as one batch.
func TestHold(t *testing.T) {
	c, traffic := Drain(protocol.CURRENT_PROTOCOL, Compression{Level: 1, Threshold: 256})
	defer c.finish()
	c.Hold()
	sent := make(chan struct{})
	for range 50 {
		_, pks := moves(3)
		c.Send(pks...)
	}
	if n := traffic.Batches.Load(); n != 0 {
		t.Error(n, "batches were sent too early")
	}
	c.SendBatch([]byte{0xff, 0}, func() { close(sent) })
	c.Release()
	<-sent
	if n := traffic.Batches.Load(); n != 2 {
		t.Error(n, "batches, not 2")
	}
}
