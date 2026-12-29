package block

import (
	"cmp"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"sync"

	"corelight/gamedata"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// jsonTag is a property value in the upgrade schemas: {"byte":1}, {"int":2} or {"string":"x"}.
type jsonTag struct{ nbt.Tag }

func (t *jsonTag) UnmarshalJSON(b []byte) error {
	var v struct {
		Byte   *int8   `json:"byte"`
		Int    *int32  `json:"int"`
		String *string `json:"string"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch {
	case v.Byte != nil:
		t.Tag = nbt.Byte(*v.Byte)
	case v.Int != nil:
		t.Tag = nbt.Int(*v.Int)
	case v.String != nil:
		t.Tag = nbt.String(*v.String)
	default:
		return fmt.Errorf("unknown tag %s", b)
	}
	return nil
}

type valueRemap struct {
	Old jsonTag `json:"old"`
	New jsonTag `json:"new"`
}

type flattenInfo struct {
	Prefix   string            `json:"prefix"`
	Property string            `json:"flattenedProperty"`
	Type     string            `json:"flattenedPropertyType"`
	Suffix   string            `json:"suffix"`
	Remaps   map[string]string `json:"flattenedValueRemaps"`
}

type stateRemap struct {
	OldState         map[string]jsonTag `json:"oldState"`
	NewName          *string            `json:"newName"`
	NewFlattenedName *flattenInfo       `json:"newFlattenedName"`
	NewState         map[string]jsonTag `json:"newState"`
	CopiedState      []string           `json:"copiedState"`
}

type schema struct {
	Major    int32 `json:"maxVersionMajor"`
	Minor    int32 `json:"maxVersionMinor"`
	Patch    int32 `json:"maxVersionPatch"`
	Revision int32 `json:"maxVersionRevision"`

	RenamedIDs          map[string]string             `json:"renamedIds"`
	AddedProperties     map[string]map[string]jsonTag `json:"addedProperties"`
	RemovedProperties   map[string][]string           `json:"removedProperties"`
	RenamedProperties   map[string]map[string]string  `json:"renamedProperties"`
	ValueRemaps         map[string]map[string]string  `json:"remappedPropertyValues"`
	ValueRemapIndex     map[string][]valueRemap       `json:"remappedPropertyValuesIndex"`
	FlattenedProperties map[string]*flattenInfo       `json:"flattenedProperties"`
	RemappedStates      map[string][]stateRemap       `json:"remappedStates"`

	id      int
	version int32
	shared  bool // another schema has the same version
}

// Upgrader brings block states of older worlds and palettes to the current version.
type Upgrader struct {
	schemas []*schema
	Version int32
}

// Upgrades returns the upgrader with all vanilla schemas.
var Upgrades = sync.OnceValue(func() *Upgrader {
	u := &Upgrader{}
	for _, name := range gamedata.List("block_upgrade/nbt_upgrade_schema") {
		s := &schema{}
		gamedata.JSON(name, s)
		s.id, _ = strconv.Atoi(path.Base(name)[:4])
		s.version = s.Major<<24 | s.Minor<<16 | s.Patch<<8 | s.Revision
		u.Version = max(u.Version, s.version)
		u.schemas = append(u.schemas, s)
	}
	slices.SortFunc(u.schemas, func(a, b *schema) int {
		return cmp.Or(cmp.Compare(a.version, b.version), cmp.Compare(a.id, b.id))
	})
	for i := 1; i < len(u.schemas); i++ {
		if a, b := u.schemas[i-1], u.schemas[i]; a.version == b.version {
			a.shared, b.shared = true, true
		}
	}
	return u
})

// Upgrade returns the state in the current version. It never changes s.
func (u *Upgrader) Upgrade(s StateData) StateData {
	states := make(map[string]nbt.Tag, len(s.States)+1)
	for k, v := range s.States {
		states[k] = v
	}
	name := s.Name
	for _, sc := range u.schemas {
		// Mojang sometimes changed states without a new version, so when schemas share a version the
		// state's version doesn't tell which of them were applied: apply them all.
		if s.Version > sc.version || (!sc.shared && s.Version == sc.version) {
			continue
		}
		name, states = sc.apply(name, states)
	}
	return StateData{Name: name, States: states, Version: u.Version}
}

func (sc *schema) apply(old string, st map[string]nbt.Tag) (string, map[string]nbt.Tag) {
next:
	for _, r := range sc.RemappedStates[old] {
		for k, v := range r.OldState {
			if have, ok := st[k]; !ok || !nbt.Equal(have, v.Tag) {
				continue next
			}
		}
		name := old
		if r.NewName != nil {
			name = *r.NewName
		} else if r.NewFlattenedName != nil {
			name, _ = r.NewFlattenedName.apply(old, st)
		}
		out := make(map[string]nbt.Tag, len(r.NewState)+len(r.CopiedState))
		for k, v := range r.NewState {
			out[k] = v.Tag
		}
		for _, k := range r.CopiedState {
			if v, ok := st[k]; ok {
				out[k] = v
			}
		}
		return name, out
	}

	name := old
	if n, ok := sc.RenamedIDs[old]; ok {
		name = n
	} else if f, ok := sc.FlattenedProperties[old]; ok {
		var flattened bool
		if name, flattened = f.apply(old, st); flattened {
			delete(st, f.Property)
		}
	}
	for k, v := range sc.AddedProperties[old] {
		if _, ok := st[k]; !ok {
			st[k] = v.Tag
		}
	}
	for _, k := range sc.RemovedProperties[old] {
		delete(st, k)
	}
	if ren := sc.RenamedProperties[old]; len(ren) > 0 {
		moved := make(map[string]nbt.Tag, len(ren))
		for from, to := range ren {
			if v, ok := st[from]; ok {
				delete(st, from)
				moved[to] = sc.newValue(old, from, v)
			}
		}
		for k, v := range moved {
			st[k] = v
		}
	}
	for k := range sc.ValueRemaps[old] {
		if v, ok := st[k]; ok {
			st[k] = sc.newValue(old, k, v)
		}
	}
	return name, st
}

func (sc *schema) newValue(name, property string, v nbt.Tag) nbt.Tag {
	for _, r := range sc.ValueRemapIndex[sc.ValueRemaps[name][property]] {
		if nbt.Equal(r.Old.Tag, v) {
			return r.New.Tag
		}
	}
	return v
}

func (f *flattenInfo) apply(old string, st map[string]nbt.Tag) (string, bool) {
	var key string
	switch v := st[f.Property].(type) {
	case nbt.String:
		if f.Type != "" && f.Type != "string" {
			return old, false
		}
		key = string(v)
	case nbt.Byte:
		if f.Type != "byte" {
			return old, false
		}
		key = strconv.Itoa(int(v))
	case nbt.Int:
		if f.Type != "int" {
			return old, false
		}
		key = strconv.Itoa(int(v))
	default:
		return old, false
	}
	if r, ok := f.Remaps[key]; ok {
		key = r
	}
	return f.Prefix + key + f.Suffix, true
}

func tagText(t nbt.Tag) string {
	if s, ok := t.(nbt.String); ok {
		return strconv.Quote(string(s))
	}
	if b, ok := t.(nbt.Byte); ok {
		return strconv.FormatBool(b != 0)
	}
	return fmt.Sprint(t)
}

// legacyTable maps the blocks of worlds from before 1.13 (name or number, and meta) to states.
type legacyTable struct {
	names map[int]string
	metas map[string]map[int]StateData
}

var legacyBlocks = sync.OnceValue(func() *legacyTable {
	t := &legacyTable{names: map[int]string{}, metas: map[string]map[int]StateData{}}
	var ids map[string]int
	gamedata.JSON("block_upgrade/block_legacy_id_map.json", &ids)
	for name, id := range ids {
		t.names[id] = name
	}
	b := gamedata.Read("block_upgrade/id_meta_to_nbt/1.12.0.bin")
	uvar := func() int {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			panic("id_meta_to_nbt is damaged")
		}
		b = b[n:]
		return int(v)
	}
	for range uvar() {
		n := uvar()
		id := string(b[:n])
		b = b[n:]
		metas := map[int]StateData{}
		for range uvar() {
			meta := uvar()
			c, used, err := nbt.ReadCompound(b, nbt.LittleEndian)
			if err != nil {
				panic(err)
			}
			b = b[used:]
			s, err := StateDataFromNBT(c)
			if err != nil {
				panic(err)
			}
			metas[meta] = Upgrades().Upgrade(s)
		}
		t.metas[id] = metas
	}
	return t
})

// FromLegacyName returns the state of a pre-1.13 block name and meta value.
func FromLegacyName(name string, meta int) (StateData, bool) {
	metas := legacyBlocks().metas[name]
	if s, ok := metas[meta]; ok {
		return s, true
	}
	s, ok := metas[0]
	return s, ok
}

// FromLegacyID returns the state of a numeric block ID and meta value.
func FromLegacyID(id, meta int) (StateData, bool) {
	name, ok := legacyBlocks().names[id]
	if !ok {
		return StateData{}, false
	}
	return FromLegacyName(name, meta)
}

// UpgradeNBT reads a block state from any world version and brings it to the current one.
func UpgradeNBT(c *nbt.Compound) (StateData, error) {
	if c.Has("name") && c.Has("val") {
		s, ok := FromLegacyName(c.GetString("name"), int(c.GetShort("val")))
		if !ok {
			return s, fmt.Errorf("unknown old block %q", c.GetString("name"))
		}
		return s, nil
	}
	s, err := StateDataFromNBT(c)
	if err != nil {
		return s, err
	}
	return Upgrades().Upgrade(s), nil
}
