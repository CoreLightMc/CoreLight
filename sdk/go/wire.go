package corelight

import (
	"encoding/binary"
	"math"
	"unsafe"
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

func (w *writer) error(err error) {
	w.bool(err != nil)
	if err != nil {
		w.str(err.Error())
	}
}

// begin leaves room for the length of a record.
func (w *writer) begin() int { w.length(0); return len(w.b) }
func (w *writer) end(at int) { binary.LittleEndian.PutUint32(w.b[at-4:], uint32(len(w.b)-at)) }

func writeList[T any](w *writer, list []T, f func(T)) {
	w.length(len(list))
	for _, v := range list {
		f(v)
	}
}

func writeOptional[T any](w *writer, v *T, f func(T)) {
	w.bool(v != nil)
	if v != nil {
		f(*v)
	}
}

type reader struct{ b []byte }

func (r *reader) take(n int) []byte {
	if n < 0 || n > len(r.b) {
		panic(&Error{"the server's message is too short; is the SDK the right one?"})
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) int() int       { return int(binary.LittleEndian.Uint64(r.take(8))) }
func (r *reader) float() float64 { return math.Float64frombits(binary.LittleEndian.Uint64(r.take(8))) }
func (r *reader) length() int    { return int(binary.LittleEndian.Uint32(r.take(4))) }
func (r *reader) bool() bool     { return r.take(1)[0] != 0 }
func (r *reader) str() string    { return string(r.take(r.length())) }
func (r *reader) bytes() []byte  { return append([]byte(nil), r.take(r.length())...) }

// begin returns how much is left after the record that comes now. The server may be newer and send more than the SDK knows.
func (r *reader) begin() int {
	n := r.length()
	if n > len(r.b) {
		r.take(n)
	}
	return len(r.b) - n
}
func (r *reader) more(end int) bool { return len(r.b) > end }
func (r *reader) end(end int)       { r.take(len(r.b) - end) }

func readList[T any](r *reader, f func() T) []T {
	n := r.length()
	if n == 0 {
		return nil
	}
	out := make([]T, 0, min(n, len(r.b)+1))
	for range n {
		out = append(out, f())
	}
	return out
}

func readOptional[T any](r *reader, f func() T) *T {
	if !r.bool() {
		return nil
	}
	v := f()
	return &v
}

type hostFunction = func(args unsafe.Pointer, length uint32, result unsafe.Pointer, room uint32) int32

var (
	args    writer
	results = make([]byte, 4096)
)

// arguments starts the arguments of a call. They are all written before the server is called, so one buffer is enough.
func arguments() *writer {
	if args.b = args.b[:0]; cap(args.b) > 1<<20 || args.b == nil {
		args.b = make([]byte, 0, 1024)
	}
	return &args
}

func call(f hostFunction, w *writer) *reader {
	r, err := try(f, w)
	if err != nil {
		panic(err)
	}
	return r
}

func try(f hostFunction, w *writer) (*reader, error) {
	var at unsafe.Pointer
	if len(w.b) > 0 {
		at = unsafe.Pointer(&w.b[0])
	}
	n := f(at, uint32(len(w.b)), unsafe.Pointer(&results[0]), uint32(len(results)))
	failed := n < 0
	if failed {
		n = -n - 1
	}
	b := results
	if int(n) > len(b) {
		b = make([]byte, n)
		hostResult(unsafe.Pointer(&b[0]), uint32(n))
	}
	if b = b[:n]; failed {
		return nil, &Error{string(b)}
	}
	return &reader{b}, nil
}
