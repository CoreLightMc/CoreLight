// Package block knows every block state of the game.
//
// A block in the server is an ID: the position of its state in the newest vanilla palette. Worlds are
// upgraded to those states when they load, and each client gets the IDs of its own version through a Palette.
package block

import (
	"strings"
	"sync"

	"corelight/gamedata"

	bedrockdata "github.com/CoreLightMc/BedrockData"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// ID is a block state of the server.
type ID uint32

// Type is a kind of block, such as minecraft:oak_stairs, with all its states.
type Type struct {
	Name            string
	Hardness        float64 `json:"hardness"` // -1 can't be broken
	BlastResistance float64 `json:"blastResistance"`
	Friction        float64 `json:"friction"`
	Brightness      float64 `json:"brightness"` // light it gives, 0 to 15
	Opacity         float64 `json:"opacity"`    // light it stops, 0 to 1
	// How fast fire comes over to the block, and how fast it burns away. 0 for blocks that don't burn.
	FlameEncouragement int `json:"flameEncouragement"`
	Flammability       int `json:"flammability"`
	States             []ID

	custom *Custom // nil for the game's own blocks
	traits traits  // of custom blocks
}

type stateInfo struct {
	data StateData
	typ  *Type
}

type registry struct {
	states []stateInfo
	byKey  map[string]ID
	types  map[string]*Type
	own    int // how many states the game itself has; custom ones come after them
	air    ID
	info   ID // minecraft:info_update, shown for unknown blocks
}

var blocks = sync.OnceValue(func() *registry {
	r := &registry{byKey: map[string]ID{}, types: map[string]*Type{}}
	var props map[string]*Type
	gamedata.JSON("block_properties_table.json", &props)
	for i, s := range readPalette(bedrockdata.Latest().BlockStates()) { // already current, so not upgraded
		id := ID(i)
		t := r.types[s.Name]
		if t == nil {
			if t = props[s.Name]; t == nil {
				t = &Type{Friction: 0.6, Opacity: 1}
			}
			t.Name = s.Name
			r.types[s.Name] = t
		}
		t.States = append(t.States, id)
		r.states = append(r.states, stateInfo{s, t})
		r.byKey[s.key()] = id
	}
	r.own = len(r.states)
	r.air = r.types["minecraft:air"].States[0]
	r.info = r.types["minecraft:info_update"].States[0]
	return r
})

func readPalette(file string) []StateData {
	tags, err := nbt.ReadAll(gamedata.Read(file), nbt.Network)
	if err != nil {
		panic(err)
	}
	out := make([]StateData, len(tags))
	for i, t := range tags {
		if out[i], err = StateDataFromNBT(t); err != nil {
			panic(err)
		}
	}
	return out
}

// Air is the empty block.
func Air() ID { return blocks().air }

// Unknown is the block shown where the real one isn't known (minecraft:info_update).
func Unknown() ID { return blocks().info }

// Count is the number of block states, custom ones included.
func Count() int { return len(blocks().states) }

func fullName(name string) string {
	if !strings.Contains(name, ":") {
		return "minecraft:" + name
	}
	return name
}

// Lookup finds the kind of block with a name; "minecraft:" may be left out.
func Lookup(name string) (*Type, bool) {
	t, ok := blocks().types[fullName(name)]
	return t, ok
}

// Of returns the first (default) state of a block, or Unknown if there's no such block.
func Of(name string) ID {
	if t, ok := Lookup(name); ok {
		return t.States[0]
	}
	return Unknown()
}

// FromData finds the ID of a state in the current version.
func FromData(s StateData) (ID, bool) {
	r := blocks()
	if id, ok := r.byKey[s.key()]; ok {
		return id, true
	}
	// A block with one state has nothing to choose from, whatever properties came with it.
	if t := r.types[s.Name]; t != nil && len(t.States) == 1 {
		return t.States[0], true
	}
	return r.info, false
}

// FromNBT finds the ID of a state saved by any version of the game.
func FromNBT(c *nbt.Compound) (ID, error) {
	s, err := UpgradeNBT(c)
	if err != nil {
		return Unknown(), err
	}
	if id, ok := FromData(s); ok {
		return id, nil
	}
	return Unknown(), &UnknownStateError{s}
}

// UnknownStateError is returned for a state the game doesn't have (any more).
type UnknownStateError struct{ State StateData }

func (e *UnknownStateError) Error() string { return "unknown block state " + e.State.String() }

func (id ID) info() *stateInfo {
	r := blocks()
	if int(id) < len(r.states) {
		return &r.states[id]
	}
	if s := stranger(id); s != nil {
		return s
	}
	return &r.states[r.info]
}

// Name is the block's name, such as minecraft:stone.
func (id ID) Name() string { return id.info().data.Name }

// Type is the block's kind.
func (id ID) Type() *Type { return id.info().typ }

// Data is the block's name and properties. It must not be changed.
func (id ID) Data() StateData { return id.info().data }

func (id ID) String() string { return id.info().data.String() }

// Property returns a property of the state, or nil if the block doesn't have it.
func (id ID) Property(name string) nbt.Tag { return id.info().data.States[name] }

// With returns the same block with one property changed. The block stays as it is if there's no such state.
func (id ID) With(name string, v nbt.Tag) ID {
	d := id.info().data
	if _, ok := d.States[name]; !ok {
		return id
	}
	st := make(map[string]nbt.Tag, len(d.States))
	for k, t := range d.States {
		st[k] = t
	}
	st[name] = v
	if n, ok := blocks().byKey[(StateData{Name: d.Name, States: st}).key()]; ok {
		return n
	}
	return id
}
