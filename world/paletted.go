// Package world holds the blocks of a world in memory and reads and writes Bedrock LevelDB worlds.
package world

import (
	"math/bits"
	"slices"
)

// Paletted stores 4096 values of a 16x16x16 cube as indexes into a list of the values that occur.
type Paletted struct {
	bits    uint8 // per block: 0, 1, 2, 3, 4, 5, 6, 8 or 16
	words   []uint32
	palette []uint32
}

// NewPaletted makes a cube filled with one value.
func NewPaletted(v uint32) *Paletted { return &Paletted{palette: []uint32{v}} }

// PalettedOf makes a cube of all its values at once, which is faster than setting them one by one.
func PalettedOf(value func(x, y, z uint8) uint32) *Paletted {
	var values [4096]uint32
	for i := range values {
		values[i] = value(uint8(i>>8), uint8(i&15), uint8(i>>4&15))
	}
	return PalettedFrom(&values)
}

// PalettedFrom makes a cube of values that are ordered by x, then z, then y.
func PalettedFrom[T ~uint32](values *[4096]T) *Paletted {
	p := &Paletted{}
	var slots [4096]uint16
	last, before := 0, uint32(values[0])
	p.palette = append(p.palette, before)
	for i, v := range values {
		if v := uint32(v); v != before {
			before = v
			if last = slices.Index(p.palette, v); last < 0 {
				last = len(p.palette)
				p.palette = append(p.palette, v)
			}
		}
		slots[i] = uint16(last)
	}
	if p.bits = bitsFor(len(p.palette)); p.bits != 0 {
		p.words = make([]uint32, wordCount(p.bits))
		per := 32 / int(p.bits)
		for i := range p.words {
			w := uint32(0)
			for j, s := range slots[i*per : min(4096, (i+1)*per)] {
				w |= uint32(s) << (j * int(p.bits))
			}
			p.words[i] = w
		}
	}
	return p
}

// Unpack writes all values of a cube, ordered by x, then z, then y.
func Unpack[T ~uint32](p *Paletted, to *[4096]T) {
	if p.bits == 0 {
		for i := range to {
			to[i] = T(p.palette[0])
		}
		return
	}
	per, mask := 32/int(p.bits), uint32(1)<<p.bits-1
	for i, w := range p.words {
		part := to[i*per : min(4096, (i+1)*per)]
		for j := range part {
			s := w & mask
			if int(s) >= len(p.palette) { // only in damaged worlds
				s = 0
			}
			part[j] = T(p.palette[s])
			w >>= p.bits
		}
	}
}

func wordCount(b uint8) int {
	if b == 0 {
		return 0
	}
	per := 32 / int(b)
	return (4096 + per - 1) / per
}

func validBits(b uint8) bool { return b <= 6 || b == 8 || b == 16 }

func index(x, y, z uint8) int { return int(x&15)<<8 | int(z&15)<<4 | int(y&15) }

func (p *Paletted) slot(i int) int {
	if p.bits == 0 {
		return 0
	}
	per := 32 / int(p.bits)
	return int(p.words[i/per] >> (i % per * int(p.bits)) & (1<<p.bits - 1))
}

func (p *Paletted) setSlot(i, v int) {
	per := 32 / int(p.bits)
	shift := i % per * int(p.bits)
	w := &p.words[i/per]
	*w = *w&^((1<<p.bits-1)<<shift) | uint32(v)<<shift
}

// At returns the value at a position in the cube.
func (p *Paletted) At(x, y, z uint8) uint32 {
	s := p.slot(index(x, y, z))
	if s >= len(p.palette) { // only in damaged worlds
		s = 0
	}
	return p.palette[s]
}

// Set changes the value at a position in the cube.
func (p *Paletted) Set(x, y, z uint8, v uint32) {
	s := -1
	for i, have := range p.palette {
		if have == v {
			s = i
			break
		}
	}
	if s < 0 {
		if len(p.palette) >= 1<<p.bits {
			p.collect()
		}
		s = len(p.palette)
		p.palette = append(p.palette, v)
		if s >= 1<<p.bits {
			p.resize(bitsFor(s + 1))
		}
	}
	if p.bits != 0 {
		p.setSlot(index(x, y, z), s)
	}
}

func bitsFor(n int) uint8 {
	b := uint8(bits.Len(uint(n - 1)))
	switch {
	case b == 7:
		b = 8
	case b > 8:
		b = 16
	}
	return b
}

func (p *Paletted) resize(b uint8) {
	n := &Paletted{bits: b, words: make([]uint32, wordCount(b)), palette: p.palette}
	if b != 0 {
		for i := range 4096 {
			n.setSlot(i, p.slot(i))
		}
	}
	*p = *n
}

// collect drops values that don't occur any more.
func (p *Paletted) collect() {
	if p.bits == 0 || p.tidy() {
		return
	}
	used := make([]int, 1<<p.bits)
	for i := range 4096 {
		used[p.slot(i)] = 1
	}
	var pal []uint32
	seen := map[uint32]int{}
	for i := range used {
		if used[i] == 0 {
			continue
		}
		v := p.palette[0]
		if i < len(p.palette) {
			v = p.palette[i]
		}
		if s, ok := seen[v]; ok {
			used[i] = s
			continue
		}
		used[i], seen[v] = len(pal), len(pal)
		pal = append(pal, v)
	}
	if len(pal) == len(p.palette) {
		return
	}
	n := &Paletted{bits: bitsFor(len(pal)), palette: pal}
	n.words = make([]uint32, wordCount(n.bits))
	if n.bits != 0 {
		for i := range 4096 {
			n.setSlot(i, used[p.slot(i)])
		}
	}
	*p = *n
}

// tidy tells whether every value of the palette is there once and occurs in the cube. That's so for most cubes, and quick to see.
func (p *Paletted) tidy() bool {
	if len(p.palette) > 64 {
		return false // collect finds out
	}
	for i, v := range p.palette {
		if slices.Contains(p.palette[:i], v) {
			return false
		}
	}
	per, mask := 32/int(p.bits), uint32(1)<<p.bits-1
	all, seen := uint64(1)<<len(p.palette)-1, uint64(0) // a shift by 64 makes 0, so that all is right for 64 as well
	for i, w := range p.words {
		for range min(per, 4096-i*per) {
			if int(w&mask) >= len(p.palette) {
				return false
			}
			seen |= 1 << (w & mask)
			w >>= p.bits
		}
		if seen == all {
			break // damaged indexes further on are left to At
		}
	}
	return seen == all
}

// Only returns the value the whole cube consists of, if there's just one.
func (p *Paletted) Only() (uint32, bool) {
	p.collect()
	return p.palette[0], len(p.palette) == 1
}

// Clone copies the cube.
func (p *Paletted) Clone() *Paletted {
	return &Paletted{p.bits, append([]uint32(nil), p.words...), append([]uint32(nil), p.palette...)}
}

// Data gives access to the parts for writing them out. They must not be changed.
func (p *Paletted) Data() (bits uint8, words, palette []uint32) { return p.bits, p.words, p.palette }
