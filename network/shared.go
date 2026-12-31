package network

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"sync"
	"sync/atomic"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// Shared holds packets for many players. They are encoded only once for each version, and compressed only once if there is
// much of them. The first connection that needs them does that, outside the loops of the worlds.
type Shared struct {
	packets []packet.Packet
	of      []int64 // whom each packet is about, or nil
	mu      sync.Mutex
	forms   atomic.Pointer[[]*form] // for each version; the list is replaced, never changed
}

// form is what a Shared looks like in one version.
type form struct {
	proto int64
	raw   []byte
	ends  []int  // where each packet ends in raw, if of is set
	small []byte // raw as a part of a compressed batch, or nil if that isn't worth it
	err   error
}

// Share prepares packets that are sent to several players. They must not be changed after this.
func Share(packets ...packet.Packet) *Shared { return &Shared{packets: packets} }

// Packets returns what is shared. It must not be changed.
func (s *Shared) Packets() []packet.Packet { return s.packets }

// ShareAbout is Share for packets that are about players, such as where they are. Who gets them with SendExcept doesn't get
// their own. There's one packet for each number, and no number is there twice.
func ShareAbout(of []int64, packets []packet.Packet) *Shared {
	return &Shared{packets: packets, of: of}
}

// worthSharing is the size from which packets are compressed for all together. Smaller ones become part of a batch as they are.
const worthSharing = 512

func (s *Shared) form(proto int64, level int) *form {
	find := func() *form {
		if l := s.forms.Load(); l != nil {
			for _, f := range *l {
				if f.proto == proto {
					return f
				}
			}
		}
		return nil
	}
	if f := find(); f != nil {
		return f
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := find(); f != nil {
		return f
	}
	f := &form{proto: proto}
	if s.of == nil {
		f.raw, f.err = encode(proto, s.packets)
	} else {
		f.ends = make([]int, len(s.packets))
		f.err = encodeEach(proto, s.packets, &f.raw, func(i int) { f.ends[i] = len(f.raw) })
	}
	if len(f.raw) >= worthSharing {
		var b bytes.Buffer
		deflatePart(&b, f.raw, level)
		if b.Len() < len(f.raw)*9/10 {
			f.small = b.Bytes()
		}
	}
	var l []*form
	if old := s.forms.Load(); old != nil {
		l = append(l, *old...)
	}
	l = append(l, f)
	s.forms.Store(&l)
	return f
}

// without returns the packets that aren't about a player, in one or two pieces.
func (f *form) without(of []int64, id int64) (a, b []byte) {
	for i, o := range of {
		if o == id {
			from := 0
			if i > 0 {
				from = f.ends[i-1]
			}
			return f.raw[:from], f.raw[f.ends[i]:]
		}
	}
	return f.raw, nil
}

func encodeEach(proto int64, packets []packet.Packet, out *[]byte, done func(int)) (failed error) {
	w := protocol.NewWriter()
	for i, pk := range packets {
		w.Reset()
		if err := packet.Encode(w, pk, proto); err != nil {
			failed = errors.Join(failed, err) // leave it out; the other packets are still fine
		} else {
			*out = binary.AppendUvarint(*out, uint64(len(w.Bytes())))
			*out = append(*out, w.Bytes()...)
		}
		if done != nil {
			done(i)
		}
	}
	return failed
}

// ---- batches out of pieces

// assembler puts a batch together out of what is there already. A compressed batch is a deflate stream, which consists of blocks,
// and blocks that were made apart from each other can simply follow one another.
//
// Its buffers become as big as what a player gets when joining, so connections only have one while they write.
type assembler struct {
	pieces []piece
	size   int // of all pieces
	loose  int // of those that could still be compressed
	ready  int // how many are compressed already
	out    bytes.Buffer
	plain  []byte
}

var assemblers = sync.Pool{New: func() any { return new(assembler) }}

type piece struct {
	raw, small []byte
	dense      bool // compressing it would be a waste of time
}

func (a *assembler) add(p piece) {
	if len(p.raw) == 0 {
		return
	}
	a.pieces = append(a.pieces, p)
	a.size += len(p.raw)
	if p.small != nil {
		a.ready++
	} else if !p.dense {
		a.loose += len(p.raw)
	}
}

// addShared adds what a player gets of a Shared. Positions are nearly random numbers: a few of them don't get any smaller.
func (a *assembler) addShared(s *Shared, f *form, except int64) {
	if s.of == nil || !slices.Contains(s.of, except) {
		a.add(piece{f.raw, f.small, s.of != nil})
		return
	}
	before, after := f.without(s.of, except)
	a.add(piece{raw: before, dense: true})
	a.add(piece{raw: after, dense: true})
}

// batch returns the pieces as one batch, and forgets them. It's valid until the next one.
func (a *assembler) batch(proto int64, c Compression) []byte {
	a.out.Reset()
	defer func() {
		clear(a.pieces)
		a.pieces, a.size, a.loose, a.ready = a.pieces[:0], 0, 0, 0
		if cap(a.plain) > 1<<20 {
			a.plain = nil
		}
		if a.out.Cap() > 1<<20 {
			a.out = bytes.Buffer{}
		}
	}()
	header := proto >= protocol.PROTOCOL_1_20_60
	if a.size < c.Threshold || a.loose < c.Threshold && a.ready == 0 {
		if header {
			a.out.WriteByte(byte(int64(types.CompressionAlgorithm_NONE)))
			for _, p := range a.pieces {
				a.out.Write(p.raw)
			}
			return a.out.Bytes()
		}
		for _, p := range a.pieces {
			storePart(&a.out, p.raw)
		}
		endParts(&a.out)
		return a.out.Bytes()
	}
	if header {
		a.out.WriteByte(byte(types.CompressionAlgorithm_ZLIB))
	}
	level := max(1, min(9, c.Level))
	flush := func() {
		if len(a.plain) == 0 {
			return
		}
		if len(a.plain) < 64 {
			storePart(&a.out, a.plain)
		} else {
			deflatePart(&a.out, a.plain, level)
		}
		a.plain = a.plain[:0]
	}
	for _, p := range a.pieces {
		switch {
		case p.small != nil:
			flush()
			a.out.Write(p.small)
		case p.dense:
			flush()
			storePart(&a.out, p.raw)
		default:
			a.plain = append(a.plain, p.raw...)
		}
	}
	flush()
	endParts(&a.out)
	return a.out.Bytes()
}

// deflatePart writes blocks that end at a full byte, and that don't refer to what was before.
func deflatePart(dst *bytes.Buffer, b []byte, level int) {
	w := deflater(dst, level)
	w.Write(b) // a buffer never fails
	w.Flush()
	deflaters[level].Put(w)
}

// storePart writes blocks that aren't compressed.
func storePart(dst *bytes.Buffer, b []byte) {
	for len(b) > 0 {
		n := min(len(b), 0xffff)
		dst.Write([]byte{0, byte(n), byte(n >> 8), byte(^n), byte(^n >> 8)})
		dst.Write(b[:n])
		b = b[n:]
	}
}

// endParts writes the last block, which is empty.
func endParts(dst *bytes.Buffer) { dst.Write([]byte{1, 0, 0, 0xff, 0xff}) }
