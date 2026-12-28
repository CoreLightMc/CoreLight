package world

import "testing"

func TestPalettedOf(t *testing.T) {
	for _, kinds := range []uint32{1, 2, 5, 17, 100, 300, 4096} {
		f := func(x, y, z uint8) uint32 { return (uint32(x)*256 + uint32(z)*16 + uint32(y)) * 7 % kinds }
		p := PalettedOf(f)
		for i := range 4096 {
			if x, y, z := uint8(i>>8), uint8(i&15), uint8(i>>4&15); p.At(x, y, z) != f(x, y, z) {
				t.Fatalf("%d kinds: wrong at %d %d %d", kinds, x, y, z)
			}
		}
	}
}
