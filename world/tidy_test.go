package world

import (
	"math/rand/v2"
	"testing"
)

// Cubes keep their blocks however they are packed, and values that are gone don't stay in the palette.
func TestCollect(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, kinds := range []uint32{1, 2, 3, 15, 16, 17, 63, 64, 65, 200, 3000} {
		p, want := NewPaletted(0), [4096]uint32{}
		for range 20000 {
			i, v := r.IntN(4096), r.Uint32N(kinds)
			want[i] = v
			p.Set(uint8(i>>8), uint8(i&15), uint8(i>>4&15), v)
		}
		for i := range want {
			if want[i] == kinds-1 { // the last value vanishes
				want[i] = 0
				p.Set(uint8(i>>8), uint8(i&15), uint8(i>>4&15), 0)
			}
		}
		_, only := p.Only()
		if left := len(p.palette); left != max(1, int(kinds)-1) && kinds < 3000 || only != (left == 1) {
			t.Errorf("%d kinds: %d left, only one: %v", kinds, left, only)
		}
		var got [4096]uint32
		if Unpack(p, &got); got != want {
			t.Errorf("%d kinds: Unpack is wrong", kinds)
		}
		if Unpack(PalettedFrom(&want), &got); got != want {
			t.Errorf("%d kinds: PalettedFrom is wrong", kinds)
		}
	}
	twice := &Paletted{bits: 1, words: make([]uint32, wordCount(1)), palette: []uint32{7, 7}} // as in some old worlds
	twice.words[0] = 2
	if v, only := twice.Only(); v != 7 || !only {
		t.Error("the same value twice in the palette counts as two")
	}
}
