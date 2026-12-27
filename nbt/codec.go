package nbt

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Encoding is how numbers and lengths are written.
type Encoding byte

const (
	LittleEndian Encoding = iota // worlds
	Network                      // packets: like LittleEndian, with varints for ints, longs and lengths
	BigEndian                    // PocketMine's player files, Java Edition
)

const maxDepth = 512

var errShort = errors.New("nbt: unexpected end of data")

type reader struct {
	b   []byte
	off int
	e   Encoding
}

// Read reads one named root tag and returns it with the number of bytes it took.
func Read(b []byte, e Encoding) (t Tag, n int, err error) {
	r := &reader{b: b, e: e}
	defer func() {
		if x := recover(); x != nil {
			er, ok := x.(error)
			if !ok {
				panic(x)
			}
			t, n, err = nil, 0, er
		}
	}()
	id := r.u8()
	if id == TagEnd {
		return nil, r.off, nil
	}
	r.str()
	return r.tag(id, 0), r.off, nil
}

// ReadCompound reads a root tag that must be a compound.
func ReadCompound(b []byte, e Encoding) (*Compound, int, error) {
	t, n, err := Read(b, e)
	if err != nil {
		return nil, 0, err
	}
	c, ok := t.(*Compound)
	if !ok {
		return nil, 0, errors.New("nbt: the root is not a compound")
	}
	return c, n, nil
}

// ReadAll reads root compounds until the end of the data.
func ReadAll(b []byte, e Encoding) ([]*Compound, error) {
	var out []*Compound
	for len(b) > 0 {
		c, n, err := ReadCompound(b, e)
		if err != nil {
			return out, err
		}
		out = append(out, c)
		b = b[n:]
	}
	return out, nil
}

func (r *reader) take(n int) []byte {
	if n < 0 || n > len(r.b)-r.off {
		panic(errShort)
	}
	r.off += n
	return r.b[r.off-n : r.off]
}
func (r *reader) u8() byte { return r.take(1)[0] }
func (r *reader) i16() int16 {
	if r.e == BigEndian {
		return int16(binary.BigEndian.Uint16(r.take(2)))
	}
	return int16(binary.LittleEndian.Uint16(r.take(2)))
}
func (r *reader) uvar(max int) uint64 {
	var v uint64
	for i := 0; i < max; i++ {
		b := r.u8()
		v |= uint64(b&0x7f) << (7 * i)
		if b < 0x80 {
			return v
		}
	}
	panic(errors.New("nbt: varint is too long"))
}
func (r *reader) i32() int32 {
	switch r.e {
	case Network:
		v := uint32(r.uvar(5))
		return int32(v>>1) ^ -int32(v&1)
	case BigEndian:
		return int32(binary.BigEndian.Uint32(r.take(4)))
	}
	return int32(binary.LittleEndian.Uint32(r.take(4)))
}
func (r *reader) i64() int64 {
	switch r.e {
	case Network:
		v := r.uvar(10)
		return int64(v>>1) ^ -int64(v&1)
	case BigEndian:
		return int64(binary.BigEndian.Uint64(r.take(8)))
	}
	return int64(binary.LittleEndian.Uint64(r.take(8)))
}
func (r *reader) f32() float32 {
	if r.e == BigEndian {
		return math.Float32frombits(binary.BigEndian.Uint32(r.take(4)))
	}
	return math.Float32frombits(binary.LittleEndian.Uint32(r.take(4)))
}
func (r *reader) f64() float64 {
	if r.e == BigEndian {
		return math.Float64frombits(binary.BigEndian.Uint64(r.take(8)))
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(r.take(8)))
}
func (r *reader) str() string {
	if r.e == Network {
		return string(r.take(int(uint32(r.uvar(5)))))
	}
	return string(r.take(int(uint16(r.i16()))))
}

func (r *reader) tag(id byte, depth int) Tag {
	if depth > maxDepth {
		panic(errors.New("nbt: nested too deeply"))
	}
	switch id {
	case TagByte:
		return Byte(r.u8())
	case TagShort:
		return Short(r.i16())
	case TagInt:
		return Int(r.i32())
	case TagLong:
		return Long(r.i64())
	case TagFloat:
		return Float(r.f32())
	case TagDouble:
		return Double(r.f64())
	case TagByteArray:
		return append(ByteArray{}, r.take(int(r.i32()))...)
	case TagString:
		return String(r.str())
	case TagList:
		l := &List{Elem: r.u8()}
		n := int(r.i32())
		if n <= 0 {
			return l
		}
		if l.Elem == TagEnd || n > len(r.b)-r.off {
			panic(errors.New("nbt: bad list"))
		}
		l.Values = make([]Tag, n)
		for i := range l.Values {
			l.Values[i] = r.tag(l.Elem, depth+1)
		}
		return l
	case TagCompound:
		c := NewCompound()
		for {
			t := r.u8()
			if t == TagEnd {
				return c
			}
			k := r.str()
			c.SetTag(k, r.tag(t, depth+1))
		}
	case TagIntArray:
		n := int(r.i32())
		if n < 0 || n > len(r.b)-r.off {
			panic(errShort)
		}
		a := make(IntArray, n)
		for i := range a {
			a[i] = r.i32()
		}
		return a
	}
	panic(fmt.Errorf("nbt: unknown tag type %d", id))
}

type writer struct {
	b []byte
	e Encoding
}

// Write writes a root tag without a name.
func Write(t Tag, e Encoding) []byte { return Append(nil, t, e) }

// Append writes a root tag without a name after b.
func Append(b []byte, t Tag, e Encoding) []byte {
	w := &writer{b: b, e: e}
	w.b = append(w.b, t.Type())
	w.str("")
	w.tag(t)
	return w.b
}

func (w *writer) i16(v int16) {
	if w.e == BigEndian {
		w.b = binary.BigEndian.AppendUint16(w.b, uint16(v))
	} else {
		w.b = binary.LittleEndian.AppendUint16(w.b, uint16(v))
	}
}
func (w *writer) i32(v int32) {
	switch w.e {
	case Network:
		w.b = binary.AppendUvarint(w.b, uint64(uint32(v<<1)^uint32(v>>31)))
	case BigEndian:
		w.b = binary.BigEndian.AppendUint32(w.b, uint32(v))
	default:
		w.b = binary.LittleEndian.AppendUint32(w.b, uint32(v))
	}
}
func (w *writer) i64(v int64) {
	switch w.e {
	case Network:
		w.b = binary.AppendUvarint(w.b, uint64(v<<1)^uint64(v>>63))
	case BigEndian:
		w.b = binary.BigEndian.AppendUint64(w.b, uint64(v))
	default:
		w.b = binary.LittleEndian.AppendUint64(w.b, uint64(v))
	}
}
func (w *writer) str(s string) {
	if w.e == Network {
		w.b = binary.AppendUvarint(w.b, uint64(len(s)))
	} else {
		if len(s) > math.MaxUint16 {
			s = s[:math.MaxUint16]
		}
		w.i16(int16(uint16(len(s))))
	}
	w.b = append(w.b, s...)
}

func (w *writer) tag(t Tag) {
	switch t := t.(type) {
	case Byte:
		w.b = append(w.b, byte(t))
	case Short:
		w.i16(int16(t))
	case Int:
		w.i32(int32(t))
	case Long:
		w.i64(int64(t))
	case Float:
		if w.e == BigEndian {
			w.b = binary.BigEndian.AppendUint32(w.b, math.Float32bits(float32(t)))
		} else {
			w.b = binary.LittleEndian.AppendUint32(w.b, math.Float32bits(float32(t)))
		}
	case Double:
		if w.e == BigEndian {
			w.b = binary.BigEndian.AppendUint64(w.b, math.Float64bits(float64(t)))
		} else {
			w.b = binary.LittleEndian.AppendUint64(w.b, math.Float64bits(float64(t)))
		}
	case ByteArray:
		w.i32(int32(len(t)))
		w.b = append(w.b, t...)
	case String:
		w.str(string(t))
	case *List:
		w.b = append(w.b, t.Elem)
		w.i32(int32(len(t.Values)))
		for _, v := range t.Values {
			w.tag(v)
		}
	case *Compound:
		for _, k := range t.keys {
			v := t.m[k]
			w.b = append(w.b, v.Type())
			w.str(k)
			w.tag(v)
		}
		w.b = append(w.b, TagEnd)
	case IntArray:
		w.i32(int32(len(t)))
		for _, v := range t {
			w.i32(v)
		}
	default:
		panic(fmt.Sprintf("nbt: cannot write %T", t))
	}
}
