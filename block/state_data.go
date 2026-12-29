package block

import (
	"encoding/binary"
	"errors"
	"slices"
	"strings"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// StateData is a block state the way it's written in worlds and palettes: a name and its properties.
type StateData struct {
	Name    string
	States  map[string]nbt.Tag
	Version int32
}

// ErrBadState is returned for NBT that isn't a block state.
var ErrBadState = errors.New("invalid block state NBT")

// StateDataFromNBT reads a {name, states, version} compound.
func StateDataFromNBT(c *nbt.Compound) (StateData, error) {
	name, ok := c.Get("name").(nbt.String)
	if !ok {
		return StateData{}, ErrBadState
	}
	s := StateData{Name: string(name), States: map[string]nbt.Tag{}, Version: int32(c.GetInt("version", 0))}
	st := c.GetCompoundTag("states")
	if st == nil {
		return s, ErrBadState
	}
	for _, k := range st.Keys() {
		s.States[k] = st.Get(k)
	}
	return s, nil
}

// NBT writes the state as a {name, states, version} compound with its properties sorted by name.
func (s StateData) NBT() *nbt.Compound {
	st := nbt.NewCompound()
	for _, k := range s.sortedKeys() {
		st.SetTag(k, s.States[k])
	}
	return nbt.NewCompound().SetString("name", s.Name).SetTag("states", st).SetInt("version", int64(s.Version))
}

func (s StateData) sortedKeys() []string {
	keys := make([]string, 0, len(s.States))
	for k := range s.States {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// key identifies the state's name, properties and property types.
func (s StateData) key() string {
	b := make([]byte, 0, 64)
	b = append(b, s.Name...)
	for _, k := range s.sortedKeys() {
		b = append(append(b, 0), k...)
		switch v := s.States[k].(type) {
		case nbt.Byte:
			b = append(b, 1, byte(v))
		case nbt.Int:
			b = binary.LittleEndian.AppendUint32(append(b, 3), uint32(v))
		case nbt.String:
			b = append(append(b, 8), v...)
		default:
			b = nbt.Append(append(b, 0xff), v, nbt.LittleEndian)
		}
	}
	return string(b)
}

// String shows the state as in commands: name["key"=value].
func (s StateData) String() string {
	if len(s.States) == 0 {
		return s.Name
	}
	var b strings.Builder
	b.WriteString(s.Name + "[")
	for i, k := range s.sortedKeys() {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`"` + k + `"=` + tagText(s.States[k]))
	}
	return b.String() + "]"
}

func (s StateData) same(o StateData) bool {
	if s.Name != o.Name || len(s.States) != len(o.States) {
		return false
	}
	for k, v := range s.States {
		if w, ok := o.States[k]; !ok || !nbt.Equal(v, w) {
			return false
		}
	}
	return true
}
