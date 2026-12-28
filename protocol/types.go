package protocol

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strconv"
	"sync"
	"unicode/utf8"

	"corelight/nbt"
	"github.com/google/uuid"
)

// Vector3 is a position or direction.
type Vector3 struct{ X, Y, Z float64 }

func (v Vector3) GetX() float64      { return v.X }
func (v Vector3) GetY() float64      { return v.Y }
func (v Vector3) GetZ() float64      { return v.Z }
func (v Vector3) GetFloorX() int64   { return int64(math.Floor(v.X)) }
func (v Vector3) GetFloorY() int64   { return int64(math.Floor(v.Y)) }
func (v Vector3) GetFloorZ() int64   { return int64(math.Floor(v.Z)) }
func (v Vector3) AsVector3() Vector3 { return v }

// Vector2 is a direction or a position on the ground.
type Vector2 struct{ X, Y float64 }

func (v Vector2) GetX() float64 { return v.X }
func (v Vector2) GetY() float64 { return v.Y }

// Color is a colour with transparency.
type Color struct{ R, G, B, A uint8 }

// Color_New creates a colour. The transparency is optional.
func Color_New(r, g, b int64, a ...int64) Color {
	c := Color{uint8(r), uint8(g), uint8(b), 255}
	if len(a) > 0 {
		c.A = uint8(a[0])
	}
	return c
}
func Color_FromARGB(v int64) Color {
	return Color{uint8(v >> 16), uint8(v >> 8), uint8(v), uint8(v >> 24)}
}
func Color_FromRGBA(v int64) Color {
	return Color{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}
}
func (c Color) ToARGB() int64 { return int64(c.A)<<24 | int64(c.R)<<16 | int64(c.G)<<8 | int64(c.B) }
func (c Color) ToRGBA() int64 { return int64(c.R)<<24 | int64(c.G)<<16 | int64(c.B)<<8 | int64(c.A) }
func (c Color) GetR() int64   { return int64(c.R) }
func (c Color) GetG() int64   { return int64(c.G) }
func (c Color) GetB() int64   { return int64(c.B) }
func (c Color) GetA() int64   { return int64(c.A) }

// CacheableNbt is NBT that is encoded once and then sent many times.
type CacheableNbt struct {
	root nbt.Tag
	once sync.Once
	enc  string
}

// NewCacheableNbt wraps a tag, which must not be changed afterwards.
func NewCacheableNbt(t nbt.Tag) *CacheableNbt { return &CacheableNbt{root: t} }
func (c *CacheableNbt) GetRoot() nbt.Tag      { return c.root }
func (c *CacheableNbt) GetEncodedNbt() string {
	c.once.Do(func() { c.enc = string(nbt.Write(c.root, nbt.Network)) })
	return c.enc
}

// BitSet is a fixed number of bits, seven of which are sent per byte.
type BitSet struct {
	length int64
	parts  []int64
}

// NewBitSet creates a set. parts are 64 bits each and may be left out.
func NewBitSet(length int64, parts ...[]int64) *BitSet {
	b := &BitSet{length: length, parts: make([]int64, (length+63)/64)}
	if len(parts) > 0 {
		copy(b.parts, parts[0])
	}
	return b
}
func (b *BitSet) Get(i int64) bool { return i < b.length && b.parts[i/64]>>(i%64)&1 != 0 }
func (b *BitSet) Set(i int64, v bool) {
	if v {
		b.parts[i/64] |= 1 << (i % 64)
	} else {
		b.parts[i/64] &^= 1 << (i % 64)
	}
}
func (b *BitSet) GetParts() []int64 { return b.parts }
func (b *BitSet) GetLength() int64  { return b.length }
func (b *BitSet) Equals(o *BitSet) bool {
	return b.length == o.length && slices.Equal(b.parts, o.parts)
}

// BitSet_Read reads a set of a known length.
func BitSet_Read(in *Reader, length int64) *BitSet {
	b := NewBitSet(length)
	for i := int64(0); i < length; i += 7 {
		v := in.ByteReadUnsigned()
		for j := int64(0); j < 7 && i+j < length; j++ {
			if v>>j&1 != 0 {
				b.Set(i+j, true)
			}
		}
		if v&0x80 == 0 {
			break
		}
	}
	return b
}

// Write writes the first length bits, or all of them.
func (b *BitSet) Write(out *Writer, length ...int64) {
	n := b.length
	if len(length) > 0 {
		n = length[0]
	}
	for i := int64(0); i < n; i += 7 {
		var v int64
		for j := int64(0); j < 7 && i+j < b.length; j++ {
			if b.Get(i + j) {
				v |= 1 << j
			}
		}
		if i+7 < n {
			v |= 0x80
		}
		out.ByteWriteUnsigned(v)
	}
}

// ItemStackExtraData is the part of an item with its NBT.
type ItemStackExtraData struct {
	Nbt                    *nbt.Compound
	CanPlaceOn, CanDestroy []string
	// BlockingTick is only sent for shields.
	BlockingTick *int64
}

// ItemStackExtraData_Read reads the extra data of an item. Shields have one field more.
func ItemStackExtraData_Read(in *Reader, shield bool) *ItemStackExtraData {
	d := &ItemStackExtraData{}
	if n := in.LEReadSignedShort(); n == -1 {
		if v := in.ByteReadUnsigned(); v != 1 {
			panic(decodeError(fmt.Sprintf("unexpected NBT version %d", v)))
		}
		c, n, err := nbt.ReadCompound(in.b[in.off:], nbt.LittleEndian)
		if err != nil {
			panic(decodeError(err.Error()))
		}
		in.off += n
		d.Nbt = c
	} else if n != 0 {
		panic(decodeError(fmt.Sprintf("unexpected NBT length %d", n)))
	}
	list := func() (l []string) {
		for n := in.LEReadUnsignedInt(); n > 0; n-- {
			l = append(l, in.ReadByteArray(in.LEReadUnsignedShort()))
		}
		return
	}
	d.CanPlaceOn, d.CanDestroy = list(), list()
	if shield {
		d.BlockingTick = ptr(in.LEReadSignedLong())
	}
	return d
}

// Write writes the extra data.
func (d *ItemStackExtraData) Write(out *Writer) {
	if d.Nbt != nil {
		out.LEWriteSignedShort(-1)
		out.ByteWriteUnsigned(1)
		out.b = nbt.Append(out.b, d.Nbt, nbt.LittleEndian)
	} else {
		out.LEWriteSignedShort(0)
	}
	for _, l := range [][]string{d.CanPlaceOn, d.CanDestroy} {
		out.LEWriteUnsignedInt(int64(len(l)))
		for _, s := range l {
			out.LEWriteUnsignedShort(int64(len(s)))
			out.WriteByteArray(s)
		}
	}
	if d.BlockingTick != nil {
		out.LEWriteSignedLong(*d.BlockingTick)
	}
}

// -- helpers of the generated code

const uuidNil = "00000000-0000-0000-0000-000000000000"

func uuidFromString(s string) uuid.UUID {
	u, err := uuid.Parse(s)
	if err != nil {
		panic(decodeError(err.Error()))
	}
	return u
}
func uuidIsValid(s string) bool { return uuid.Validate(s) == nil }

func ptr[T any](v T) *T { return &v }
func orZero[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return
}
func assign[T any](p *T, v T) T { *p = v; return v }
func clone[T any](v *T) *T {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}
func is[T any](x any) bool { _, ok := x.(T); return ok }

func concat(a, b any) string { return fmt.Sprintf("%v%v", a, b) }

func sortedKeys[K cmp.Ordered, V any](m map[K]V) []K {
	k := make([]K, 0, len(m))
	for x := range m {
		k = append(k, x)
	}
	slices.Sort(k)
	return k
}
func mapValues[K cmp.Ordered, V any](m map[K]V) []V {
	v := make([]V, 0, len(m))
	for _, k := range sortedKeys(m) {
		v = append(v, m[k])
	}
	return v
}
func listToMap[V any](l []V) map[int64]V {
	m := make(map[int64]V, len(l))
	for i, v := range l {
		m[int64(i)] = v
	}
	return m
}
func mapGet[K comparable, V any](m map[K]V, k K) *V {
	if v, ok := m[k]; ok {
		return &v
	}
	return nil
}
func listGet[V any](l []V, i int64) *V {
	if i >= 0 && i < int64(len(l)) {
		return &l[i]
	}
	return nil
}
func has[K comparable, V any](m map[K]V, k K) bool { _, ok := m[k]; return ok }
func setMap[K comparable, V any](m *map[K]V, k K, v V) {
	if *m == nil {
		*m = map[K]V{}
	}
	(*m)[k] = v
}
func setIndex[V any](l *[]V, i int64, v V) {
	if i < 0 || i > int64(len(*l)) {
		panic(decodeError("list index out of range"))
	}
	if i == int64(len(*l)) {
		*l = append(*l, v)
	} else {
		(*l)[i] = v
	}
}
func mapFilter[K comparable, V any](m map[K]V, f func(V) bool) map[K]V {
	o := map[K]V{}
	for k, v := range m {
		if f(v) {
			o[k] = v
		}
	}
	return o
}
func mapSearch[K cmp.Ordered, V comparable](v V, m map[K]V) *K {
	for _, k := range sortedKeys(m) {
		if m[k] == v {
			return &k
		}
	}
	return nil
}
func arraySearch[V comparable](v V, l []V) *int64 {
	if i := slices.Index(l, v); i >= 0 {
		return ptr(int64(i))
	}
	return nil
}
func arrayMap[A, B any](f func(A) B, l []A) []B {
	o := make([]B, len(l))
	for i, v := range l {
		o[i] = f(v)
	}
	return o
}
func arrayFill[V any](n int64, v V) []V {
	o := make([]V, n)
	for i := range o {
		o[i] = v
	}
	return o
}
func convList[T, S any](l []S) []T {
	o := make([]T, len(l))
	for i, v := range l {
		o[i] = any(v).(T)
	}
	return o
}
func intsToFloats(l []int64) []float64 {
	o := make([]float64, len(l))
	for i, v := range l {
		o[i] = float64(v)
	}
	return o
}
func substr(s string, off int64, n ...int64) string {
	if off < 0 {
		off = max(0, int64(len(s))+off)
	}
	s = s[min(off, int64(len(s))):]
	if len(n) > 0 && n[0] < int64(len(s)) {
		if n[0] < 0 {
			return s[:max(0, int64(len(s))+n[0])]
		}
		s = s[:n[0]]
	}
	return s
}
func runeCount(s string) int64  { return int64(utf8.RuneCountInString(s)) }
func signInt(v int64) int64     { return int64(int32(v)) }
func unsignInt(v int64) int64   { return int64(uint32(v)) }
func signShort(v int64) int64   { return int64(int16(v)) }
func unsignShort(v int64) int64 { return int64(uint16(v)) }
func signByte(v int64) int64    { return int64(int8(v)) }
func unsignByte(v int64) int64  { return int64(uint8(v)) }
func flipIntEndianness(v int64) int64 {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(v))
	return int64(int32(binary.BigEndian.Uint32(b[:])))
}
func enumOrdinal[T comparable](cases []T, v T) int64 { return int64(slices.Index(cases, v)) }
func enumFromOrdinal[T any](cases []T, i int64, name string) T {
	if i < 0 || i >= int64(len(cases)) {
		panic(decodeError(fmt.Sprintf("invalid ordinal %d for %s", i, name)))
	}
	return cases[i]
}

// -- parts of CommonTypes that Go's types need to be different

func CommonTypes_GetUUID(in *Reader) (u uuid.UUID) {
	b := in.take(16)
	for i := 0; i < 8; i++ {
		u[7-i], u[15-i] = b[i], b[8+i]
	}
	return
}
func CommonTypes_PutUUID(out *Writer, u uuid.UUID) {
	for i := 7; i >= 0; i-- {
		out.b = append(out.b, u[i])
	}
	for i := 15; i >= 8; i-- {
		out.b = append(out.b, u[i])
	}
}
func CommonTypes_GetNbtRoot(in *Reader) nbt.Tag {
	t, n, err := nbt.Read(in.b[in.off:], nbt.Network)
	if err != nil {
		panic(decodeError(err.Error()))
	}
	in.off += n
	return t
}
func CommonTypes_GetNbtCompoundRoot(in *Reader) *nbt.Compound {
	c, ok := CommonTypes_GetNbtRoot(in).(*nbt.Compound)
	if !ok {
		panic(decodeError("the NBT root is not a compound"))
	}
	return c
}

// The Ref variants are for types that can be nil themselves.

func CommonTypes_ReadOptional[T any](in *Reader, f func(*Reader) T) *T {
	if CommonTypes_GetBool(in) {
		return ptr(f(in))
	}
	return nil
}
func CommonTypes_ReadOptionalRef[T any](in *Reader, f func(*Reader) T) (v T) {
	if CommonTypes_GetBool(in) {
		v = f(in)
	}
	return
}
func CommonTypes_WriteOptional[T any](out *Writer, v *T, f func(*Writer, T)) {
	CommonTypes_PutBool(out, v != nil)
	if v != nil {
		f(out, *v)
	}
}
func CommonTypes_WriteOptionalRef[T comparable](out *Writer, v T, f func(*Writer, T)) {
	var zero T
	CommonTypes_PutBool(out, v != zero)
	if v != zero {
		f(out, v)
	}
}
func CommonTypes_ReadDoubleOptional[T any](in *Reader, f func(*Reader) T) *T {
	CommonTypes_ReadDummyOptional(in)
	return CommonTypes_ReadOptional(in, f)
}
func CommonTypes_ReadDoubleOptionalRef[T any](in *Reader, f func(*Reader) T) T {
	CommonTypes_ReadDummyOptional(in)
	return CommonTypes_ReadOptionalRef(in, f)
}
func CommonTypes_WriteDoubleOptional[T any](out *Writer, v *T, f func(*Writer, T)) {
	CommonTypes_WriteDummyOptional(out)
	CommonTypes_WriteOptional(out, v, f)
}
func CommonTypes_WriteDoubleOptionalRef[T comparable](out *Writer, v T, f func(*Writer, T)) {
	CommonTypes_WriteDummyOptional(out)
	CommonTypes_WriteOptionalRef(out, v, f)
}

func readN[T any](in *Reader, n int64, f func(*Reader) T) []T {
	l := make([]T, 0, min(n, in.GetUnreadLength(), 4096)) // the count comes from the client: do not trust it with memory
	for ; n > 0; n-- {
		l = append(l, f(in))
	}
	return l
}

// CommonTypes_ReadList reads a list with its length. A negative maxCount means no limit.
func CommonTypes_ReadList[T any](in *Reader, f func(*Reader) T, maxCount int64) []T {
	n := in.VarIntReadUnsignedInt()
	if maxCount >= 0 && n > maxCount {
		panic(decodeError(fmt.Sprintf("list of %d is longer than %d", n, maxCount)))
	}
	return readN(in, n, f)
}
func CommonTypes_WriteList[T any](out *Writer, l []T, f func(*Writer, T)) {
	out.VarIntWriteUnsignedInt(int64(len(l)))
	for _, v := range l {
		f(out, v)
	}
}
func CommonTypes_LegacyReadList[T any](in *Reader, protocolId int64, f func(*Reader) T) []T {
	if protocolId >= PROTOCOL_1_26_40 {
		return CommonTypes_ReadList(in, f, -1)
	}
	return readN(in, in.LEReadUnsignedInt(), f)
}
func CommonTypes_LegacyColorFromString(s string) Color {
	if len(s) >= 2 && len(s) <= 9 && s[0] == '#' {
		if v, err := strconv.ParseUint(s[1:], 16, 32); err == nil {
			return Color_FromARGB(int64(v))
		}
	}
	return Color{}
}
func CommonTypes_ReadMetadataProperty(in *Reader, t int64) MetadataProperty {
	switch t {
	case ByteMetadataProperty_ID:
		return ByteMetadataProperty_Read(in)
	case ShortMetadataProperty_ID:
		return ShortMetadataProperty_Read(in)
	case IntMetadataProperty_ID:
		return IntMetadataProperty_Read(in)
	case FloatMetadataProperty_ID:
		return FloatMetadataProperty_Read(in)
	case StringMetadataProperty_ID:
		return StringMetadataProperty_Read(in)
	case CompoundTagMetadataProperty_ID:
		return CompoundTagMetadataProperty_Read(in)
	case BlockPosMetadataProperty_ID:
		return BlockPosMetadataProperty_Read(in)
	case LongMetadataProperty_ID:
		return LongMetadataProperty_Read(in)
	case Vec3MetadataProperty_ID:
		return Vec3MetadataProperty_Read(in)
	}
	panic(decodeError(fmt.Sprintf("unknown entity metadata type %d", t)))
}

func postInc(p *int64) int64 { *p++; return *p - 1 }
func postDec(p *int64) int64 { *p--; return *p + 1 }
func preInc(p *int64) int64  { *p++; return *p }
func preDec(p *int64) int64  { *p--; return *p }

func boolToInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
func arrayPad[V any](l []V, n int64, v V) []V {
	for int64(len(l)) < n {
		l = append(l, v)
	}
	return l
}
func arraySlice[V any](l []V, off, n int64) []V { return l[off:min(int64(len(l)), off+n)] }
func ptrIs[T comparable](p *T, v T) bool        { return p != nil && *p == v }
