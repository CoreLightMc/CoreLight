package protocol

import (
	"bytes"
	"errors"
	"math/rand"
	"testing"
)

// Random data in packets must give errors, never a crash or an endless loop.
func TestDecodeGarbage(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	buf := make([]byte, 200)
	n, ok := 0, 0
	for id := range packets {
		for _, v := range append([]int64{CURRENT_PROTOCOL}, ACCEPTED_PROTOCOL...) {
			r.Read(buf)
			for i := range buf { // mostly small numbers, to get past lengths and types
				if r.Intn(3) > 0 {
					buf[i] &= 3
				}
			}
			w := NewWriter()
			w.VarIntWriteUnsignedInt(id)
			pk, err := Decode(append(w.Bytes(), buf...), v, false)
			n++
			var unread *UnreadError
			if err != nil && !errors.As(err, &unread) {
				continue
			}
			ok++
			// What was read and written again must be read the same way.
			a, b := NewWriter(), NewWriter()
			var refused *DecodeError // a value the version does not have
			if err := Encode(a, pk, v); errors.As(err, &refused) {
				continue
			} else if err != nil {
				t.Errorf("protocol %d: %v", v, err)
				continue
			}
			pk2, err := Decode(a.Bytes(), v, false)
			if err != nil {
				t.Errorf("protocol %d: reading %s again: %v", v, pk.PacketName(), err)
				continue
			}
			if err := Encode(b, pk2, v); err != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
				t.Errorf("protocol %d: %s changed when read again (%v)", v, pk.PacketName(), err)
			}
		}
	}
	t.Logf("%d packets, %d of them valid", n, ok)
	if ok < n/20 {
		t.Error("too few valid packets for a useful test")
	}
}
