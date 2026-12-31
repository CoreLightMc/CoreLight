package pluginhost

import (
	"encoding/binary"
	"errors"
	"math"
)

// Numbers have 8 bytes, the lowest first; texts and lists begin with their length in 4 bytes. docs/api/abi.md has the details.

type writer struct{ b []byte }

func (w *writer) int(v int)       { w.b = binary.LittleEndian.AppendUint64(w.b, uint64(v)) }
func (w *writer) float(v float64) { w.b = binary.LittleEndian.AppendUint64(w.b, math.Float64bits(v)) }
func (w *writer) length(n int)    { w.b = binary.LittleEndian.AppendUint32(w.b, uint32(n)) }
func (w *writer) str(v string)    { w.length(len(v)); w.b = append(w.b, v...) }
func (w *writer) bytes(v []byte)  { w.length(len(v)); w.b = append(w.b, v...) }
func (w *writer) bool(v bool) {
	if v {
		w.b = append(w.b, 1)
	} else {
		w.b = append(w.b, 0)
	}
}

// begin leaves room for the length of a record.
func (w *writer) begin() int { w.length(0); return len(w.b) }
func (w *writer) end(at int) { binary.LittleEndian.PutUint32(w.b[at-4:], uint32(len(w.b)-at)) }

// reader reads what a plugin has sent, so nothing in it can be relied upon. After a mistake it only gives zero values.
type reader struct {
	b   []byte
	err error
}

var errShort = errors.New("the message is too short; was the plugin made with the right SDK?")

func (r *reader) take(n int) []byte {
	if n < 0 || n > len(r.b) {
		if r.err == nil {
			r.err = errShort
		}
		r.b = nil
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) int() int {
	if b := r.take(8); b != nil {
		return int(binary.LittleEndian.Uint64(b))
	}
	return 0
}

// float never gives NaN or an infinite number, which would spread through a world.
func (r *reader) float() float64 {
	b := r.take(8)
	if b == nil {
		return 0
	}
	v := math.Float64frombits(binary.LittleEndian.Uint64(b))
	if math.IsNaN(v) || math.IsInf(v, 0) {
		if r.err == nil {
			r.err = errors.New("a number isn't finite")
		}
		return 0
	}
	return v
}

func (r *reader) length() int {
	if b := r.take(4); b != nil {
		return int(binary.LittleEndian.Uint32(b))
	}
	return 0
}

func (r *reader) bool() bool    { b := r.take(1); return b != nil && b[0] != 0 }
func (r *reader) str() string   { return string(r.take(r.length())) }
func (r *reader) bytes() []byte { return append([]byte(nil), r.take(r.length())...) }

// begin returns how much is left after the record that comes now. The plugin may be newer and send more than the server knows.
func (r *reader) begin() int {
	n := r.length()
	if n > len(r.b) {
		r.take(n)
		return 0
	}
	return len(r.b) - n
}
func (r *reader) more(end int) bool { return len(r.b) > end }
func (r *reader) end(end int) {
	if r.err == nil {
		r.take(len(r.b) - end)
	}
}

func readList[T any](c *call, f func() T) []T {
	n := c.r.length()
	if n == 0 || c.failed() {
		return nil
	}
	if n > len(c.r.b) { // everything has at least one byte
		c.r.take(n)
		return nil
	}
	out := make([]T, 0, min(n, 1024))
	for range n {
		v := f()
		if c.failed() {
			return nil
		}
		out = append(out, v)
	}
	return out
}

func writeList[T any](c *call, list []T, f func(T)) {
	c.w.length(len(list))
	for _, v := range list {
		f(v)
	}
}

func readOptional[T any](c *call, f func() T) *T {
	if !c.r.bool() {
		return nil
	}
	v := f()
	return &v
}

func writeOptional[T any](c *call, v *T, f func(T)) {
	c.w.bool(v != nil)
	if v != nil {
		f(*v)
	}
}
