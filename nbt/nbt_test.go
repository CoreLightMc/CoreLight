package nbt

import (
	"bytes"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	c := NewCompound().SetByte("b", -3).SetShort("s", -300).SetInt("i", -70000).SetLong("l", -1<<40).SetFloat("f", 1.5).
		SetDouble("d", -2.25).SetString("str", "سلام").SetTag("ba", ByteArray{1, 2, 255}).SetTag("ia", IntArray{-1, 5}).
		SetTag("list", NewList(NewCompound().SetInt("x", 1), NewCompound())).SetTag("empty", NewList())
	for _, e := range []Encoding{LittleEndian, Network, BigEndian} {
		b := Write(c, e)
		got, n, err := ReadCompound(append(bytes.Clone(b), 9, 9), e)
		if err != nil || n != len(b) || !Equal(c, got) {
			t.Fatalf("encoding %d: n=%d of %d, err=%v", e, n, len(b), err)
		}
		if !bytes.Equal(Write(got, e), b) {
			t.Fatalf("encoding %d: written differently the second time", e)
		}
		for i := range b { // broken data gives an error, not a panic
			if _, _, err := Read(b[:i], e); err == nil && i > 0 {
				t.Fatalf("encoding %d: no error for %d of %d bytes", e, i, len(b))
			}
		}
	}
}

func TestRemove(t *testing.T) {
	c := NewCompound().SetInt("a", 1).SetInt("b", 2).SetInt("c", 3)
	c.Remove("b", "nope")
	if c.Len() != 2 || c.Keys()[1] != "c" || c.Has("b") {
		t.Fatal(c.Keys())
	}
}
