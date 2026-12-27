package protocol

import (
	"encoding/binary"
	"fmt"
	"math"
)

// DecodeError is what a broken packet causes. Decoding panics with it and Decode turns it into an error.
type DecodeError struct{ Msg string }

func (e *DecodeError) Error() string { return e.Msg }

func decodeError(msg string) *DecodeError { return &DecodeError{msg} }

// Reader reads the numbers and strings of a packet. It panics with a *DecodeError at the end of the data.
type Reader struct {
	b   []byte
	off int
}

// NewReader creates a reader for data.
func NewReader[T []byte | string](data T) *Reader { return &Reader{b: []byte(data)} }

func (r *Reader) take(n int) []byte {
	if n < 0 || n > len(r.b)-r.off {
		panic(decodeError(fmt.Sprintf("need %d bytes at %d, but there are only %d", n, r.off, len(r.b)-r.off)))
	}
	r.off += n
	return r.b[r.off-n : r.off]
}

func (r *Reader) ReadByteArray(n int64) string { return string(r.take(int(n))) }
func (r *Reader) GetUnreadLength() int64       { return int64(len(r.b) - r.off) }
func (r *Reader) GetOffset() int64             { return int64(r.off) }
func (r *Reader) SetOffset(o int64)            { r.off = int(o) }
func (r *Reader) ByteReadUnsigned() int64      { return int64(r.take(1)[0]) }
func (r *Reader) ByteReadSigned() int64        { return int64(int8(r.take(1)[0])) }
func (r *Reader) LEReadUnsignedShort() int64   { return int64(binary.LittleEndian.Uint16(r.take(2))) }
func (r *Reader) LEReadSignedShort() int64 {
	return int64(int16(binary.LittleEndian.Uint16(r.take(2))))
}
func (r *Reader) LEReadUnsignedInt() int64  { return int64(binary.LittleEndian.Uint32(r.take(4))) }
func (r *Reader) LEReadSignedInt() int64    { return int64(int32(binary.LittleEndian.Uint32(r.take(4)))) }
func (r *Reader) LEReadUnsignedLong() int64 { return int64(binary.LittleEndian.Uint64(r.take(8))) }
func (r *Reader) LEReadSignedLong() int64   { return int64(binary.LittleEndian.Uint64(r.take(8))) }
func (r *Reader) LEReadFloat() float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(r.take(4))))
}
func (r *Reader) LEReadDouble() float64 {
	return math.Float64frombits(binary.LittleEndian.Uint64(r.take(8)))
}
func (r *Reader) BEReadUnsignedShort() int64 { return int64(binary.BigEndian.Uint16(r.take(2))) }
func (r *Reader) BEReadSignedShort() int64   { return int64(int16(binary.BigEndian.Uint16(r.take(2)))) }
func (r *Reader) BEReadUnsignedInt() int64   { return int64(binary.BigEndian.Uint32(r.take(4))) }
func (r *Reader) BEReadSignedInt() int64     { return int64(int32(binary.BigEndian.Uint32(r.take(4)))) }

func (r *Reader) uvar(max int) uint64 {
	var v uint64
	for i := 0; i < max; i++ {
		b := r.take(1)[0]
		v |= uint64(b&0x7f) << (7 * i)
		if b < 0x80 {
			return v
		}
	}
	panic(decodeError("varint is too long"))
}
func (r *Reader) VarIntReadUnsignedInt() int64 { return int64(uint32(r.uvar(5))) }
func (r *Reader) VarIntReadSignedInt() int64 {
	v := uint32(r.uvar(5))
	return int64(int32(v>>1) ^ -int32(v&1))
}
func (r *Reader) VarIntReadUnsignedLong() int64 { return int64(r.uvar(10)) }
func (r *Reader) VarIntReadSignedLong() int64 {
	v := r.uvar(10)
	return int64(v>>1) ^ -int64(v&1)
}

// Writer collects the bytes of a packet.
type Writer struct{ b []byte }

// NewWriter creates an empty writer.
func NewWriter() *Writer { return &Writer{} }

// Bytes returns what was written. The slice is only valid until the next write.
func (w *Writer) Bytes() []byte { return w.b }

// Reset empties the writer and keeps its memory.
func (w *Writer) Reset() { w.b = w.b[:0] }

func (w *Writer) GetData() string           { return string(w.b) }
func (w *Writer) WriteByteArray(s string)   { w.b = append(w.b, s...) }
func (w *Writer) ByteWriteUnsigned(v int64) { w.b = append(w.b, byte(v)) }
func (w *Writer) ByteWriteSigned(v int64)   { w.b = append(w.b, byte(v)) }
func (w *Writer) LEWriteUnsignedShort(v int64) {
	w.b = binary.LittleEndian.AppendUint16(w.b, uint16(v))
}
func (w *Writer) LEWriteSignedShort(v int64)  { w.b = binary.LittleEndian.AppendUint16(w.b, uint16(v)) }
func (w *Writer) LEWriteUnsignedInt(v int64)  { w.b = binary.LittleEndian.AppendUint32(w.b, uint32(v)) }
func (w *Writer) LEWriteSignedInt(v int64)    { w.b = binary.LittleEndian.AppendUint32(w.b, uint32(v)) }
func (w *Writer) LEWriteUnsignedLong(v int64) { w.b = binary.LittleEndian.AppendUint64(w.b, uint64(v)) }
func (w *Writer) LEWriteSignedLong(v int64)   { w.b = binary.LittleEndian.AppendUint64(w.b, uint64(v)) }
func (w *Writer) LEWriteFloat(v float64) {
	w.b = binary.LittleEndian.AppendUint32(w.b, math.Float32bits(float32(v)))
}
func (w *Writer) LEWriteDouble(v float64) {
	w.b = binary.LittleEndian.AppendUint64(w.b, math.Float64bits(v))
}
func (w *Writer) BEWriteUnsignedShort(v int64)   { w.b = binary.BigEndian.AppendUint16(w.b, uint16(v)) }
func (w *Writer) BEWriteSignedShort(v int64)     { w.b = binary.BigEndian.AppendUint16(w.b, uint16(v)) }
func (w *Writer) BEWriteUnsignedInt(v int64)     { w.b = binary.BigEndian.AppendUint32(w.b, uint32(v)) }
func (w *Writer) BEWriteSignedInt(v int64)       { w.b = binary.BigEndian.AppendUint32(w.b, uint32(v)) }
func (w *Writer) VarIntWriteUnsignedInt(v int64) { w.b = binary.AppendUvarint(w.b, uint64(uint32(v))) }
func (w *Writer) VarIntWriteSignedInt(v int64) {
	x := int32(v)
	w.b = binary.AppendUvarint(w.b, uint64(uint32(x<<1)^uint32(x>>31)))
}
func (w *Writer) VarIntWriteUnsignedLong(v int64) { w.b = binary.AppendUvarint(w.b, uint64(v)) }
func (w *Writer) VarIntWriteSignedLong(v int64) {
	w.b = binary.AppendUvarint(w.b, uint64(v<<1)^uint64(v>>63))
}
