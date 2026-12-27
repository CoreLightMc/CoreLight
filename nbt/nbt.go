// Package nbt reads and writes Minecraft's NBT format in the three encodings Bedrock servers meet: little endian
// (LevelDB worlds), network little endian (packets) and big endian (PocketMine's player files).
package nbt

import (
	"fmt"
	"math"
	"reflect"
	"slices"
)

// Tag types.
const (
	TagEnd byte = iota
	TagByte
	TagShort
	TagInt
	TagLong
	TagFloat
	TagDouble
	TagByteArray
	TagString
	TagList
	TagCompound
	TagIntArray
)

// Tag is one NBT value.
type Tag interface{ Type() byte }

type (
	Byte      int8
	Short     int16
	Int       int32
	Long      int64
	Float     float32
	Double    float64
	String    string
	ByteArray []byte
	IntArray  []int32
)

func (Byte) Type() byte      { return TagByte }
func (Short) Type() byte     { return TagShort }
func (Int) Type() byte       { return TagInt }
func (Long) Type() byte      { return TagLong }
func (Float) Type() byte     { return TagFloat }
func (Double) Type() byte    { return TagDouble }
func (String) Type() byte    { return TagString }
func (ByteArray) Type() byte { return TagByteArray }
func (IntArray) Type() byte  { return TagIntArray }
func (*List) Type() byte     { return TagList }
func (*Compound) Type() byte { return TagCompound }

// List holds tags of one type.
type List struct {
	Elem   byte
	Values []Tag
}

// NewList creates a list. The type of an empty list is TagEnd.
func NewList(v ...Tag) *List {
	l := &List{Values: v}
	if len(v) > 0 {
		l.Elem = v[0].Type()
	}
	return l
}

// Len returns the number of tags. It works on a nil list.
func (l *List) Len() int {
	if l == nil {
		return 0
	}
	return len(l.Values)
}

// Append adds a tag. It panics when the tag has another type than the list.
func (l *List) Append(t Tag) {
	if len(l.Values) == 0 {
		l.Elem = t.Type()
	} else if l.Elem != t.Type() {
		panic(fmt.Sprintf("nbt: tag of type %d in a list of type %d", t.Type(), l.Elem))
	}
	l.Values = append(l.Values, t)
}

// Compound maps names to tags and remembers their order, so that what was read is written back the same way.
type Compound struct {
	keys []string
	m    map[string]Tag
}

// NewCompound creates an empty compound.
func NewCompound() *Compound { return &Compound{m: map[string]Tag{}} }

// Keys returns the names in order. The slice must not be changed.
func (c *Compound) Keys() []string {
	if c == nil {
		return nil
	}
	return c.keys
}

// Len returns the number of tags.
func (c *Compound) Len() int { return len(c.Keys()) }

// Get returns a tag, or nil.
func (c *Compound) Get(k string) Tag {
	if c == nil {
		return nil
	}
	return c.m[k]
}

// GetTag is the same as Get.
func (c *Compound) GetTag(k string) Tag { return c.Get(k) }

// Has tells whether there is a tag with the name.
func (c *Compound) Has(k string) bool { return c.Get(k) != nil }

// SetTag puts a tag in the compound and returns the compound.
func (c *Compound) SetTag(k string, t Tag) *Compound {
	if c.m == nil {
		c.m = map[string]Tag{}
	}
	if _, ok := c.m[k]; !ok {
		c.keys = append(c.keys, k)
	}
	c.m[k] = t
	return c
}

// Remove takes tags out of the compound.
func (c *Compound) Remove(names ...string) {
	for _, k := range names {
		if _, ok := c.m[k]; !ok {
			continue
		}
		delete(c.m, k)
		for i, x := range c.keys {
			if x == k {
				c.keys = append(c.keys[:i:i], c.keys[i+1:]...)
				break
			}
		}
	}
}

func (c *Compound) SetByte(k string, v int64) *Compound     { return c.SetTag(k, Byte(v)) }
func (c *Compound) SetShort(k string, v int64) *Compound    { return c.SetTag(k, Short(v)) }
func (c *Compound) SetInt(k string, v int64) *Compound      { return c.SetTag(k, Int(v)) }
func (c *Compound) SetLong(k string, v int64) *Compound     { return c.SetTag(k, Long(v)) }
func (c *Compound) SetFloat(k string, v float64) *Compound  { return c.SetTag(k, Float(v)) }
func (c *Compound) SetDouble(k string, v float64) *Compound { return c.SetTag(k, Double(v)) }
func (c *Compound) SetString(k string, v string) *Compound  { return c.SetTag(k, String(v)) }

func or[T any](def []T) (v T) {
	if len(def) > 0 {
		v = def[0]
	}
	return
}

// The getters return the default, or zero, when the tag is missing or has another type.

func (c *Compound) GetByte(k string, def ...int64) int64 {
	if v, ok := c.Get(k).(Byte); ok {
		return int64(v)
	}
	return or(def)
}

func (c *Compound) GetShort(k string, def ...int64) int64 {
	if v, ok := c.Get(k).(Short); ok {
		return int64(v)
	}
	return or(def)
}

func (c *Compound) GetInt(k string, def ...int64) int64 {
	if v, ok := c.Get(k).(Int); ok {
		return int64(v)
	}
	return or(def)
}

func (c *Compound) GetLong(k string, def ...int64) int64 {
	if v, ok := c.Get(k).(Long); ok {
		return int64(v)
	}
	return or(def)
}

func (c *Compound) GetFloat(k string, def ...float64) float64 {
	if v, ok := c.Get(k).(Float); ok {
		return float64(v)
	}
	return or(def)
}

func (c *Compound) GetDouble(k string, def ...float64) float64 {
	if v, ok := c.Get(k).(Double); ok {
		return float64(v)
	}
	return or(def)
}

func (c *Compound) GetString(k string, def ...string) string {
	if v, ok := c.Get(k).(String); ok {
		return string(v)
	}
	return or(def)
}

// GetCompoundTag returns a compound, or nil.
func (c *Compound) GetCompoundTag(k string) *Compound {
	v, _ := c.Get(k).(*Compound)
	return v
}

// GetListTag returns a list, or nil.
func (c *Compound) GetListTag(k string) *List {
	v, _ := c.Get(k).(*List)
	return v
}

// Number returns any numeric tag as an integer. ok is false for other tags.
func Number(t Tag) (v int64, ok bool) {
	switch t := t.(type) {
	case Byte:
		return int64(t), true
	case Short:
		return int64(t), true
	case Int:
		return int64(t), true
	case Long:
		return int64(t), true
	case Float:
		return int64(t), true
	case Double:
		return int64(t), true
	}
	return 0, false
}

// Clone copies a compound with everything in it.
func (c *Compound) Clone() *Compound {
	if c == nil {
		return nil
	}
	n := &Compound{keys: append([]string(nil), c.keys...), m: make(map[string]Tag, len(c.m))}
	for k, v := range c.m {
		n.m[k] = CloneTag(v)
	}
	return n
}

// CloneTag copies a tag with everything in it.
func CloneTag(t Tag) Tag {
	switch t := t.(type) {
	case *Compound:
		return t.Clone()
	case *List:
		n := &List{Elem: t.Elem, Values: make([]Tag, len(t.Values))}
		for i, v := range t.Values {
			n.Values[i] = CloneTag(v)
		}
		return n
	case ByteArray:
		return append(ByteArray(nil), t...)
	case IntArray:
		return append(IntArray(nil), t...)
	}
	return t
}

// Equals compares two compounds. The order of the names does not matter.
func (c *Compound) Equals(o *Compound) bool { return Equal(c, o) }

// Equal compares two tags.
func Equal(a, b Tag) bool {
	switch a := a.(type) {
	case *Compound:
		o, ok := b.(*Compound)
		if !ok || a.Len() != o.Len() {
			return false
		}
		for _, k := range a.Keys() {
			if v := o.Get(k); v == nil || !Equal(a.m[k], v) {
				return false
			}
		}
		return true
	case *List:
		o, ok := b.(*List)
		if !ok || len(a.Values) != len(o.Values) {
			return false
		}
		for i := range a.Values {
			if !Equal(a.Values[i], o.Values[i]) {
				return false
			}
		}
		return true
	case ByteArray:
		o, ok := b.(ByteArray)
		return ok && slices.Equal(a, o) // nil or empty is the same
	case IntArray:
		o, ok := b.(IntArray)
		return ok && slices.Equal(a, o)
	case Float:
		o, ok := b.(Float)
		return ok && math.Float32bits(float32(a)) == math.Float32bits(float32(o))
	}
	return reflect.DeepEqual(a, b)
}

// Clone copies the list and all in it.
func (l *List) Clone() *List {
	if l == nil {
		return nil
	}
	return CloneTag(l).(*List)
}
