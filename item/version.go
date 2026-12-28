package item

import (
	"encoding/base64"
	"fmt"
	"path"
	"strconv"
	"sync"

	"corelight/block"
	"corelight/gamedata"
	"corelight/nbt"
)

type upgradeSchema struct {
	id            int
	RenamedIDs    map[string]string         `json:"renamedIds"`
	RemappedMetas map[string]map[int]string `json:"remappedMetas"`
}

var upgradeSchemas = sync.OnceValue(func() []*upgradeSchema {
	var out []*upgradeSchema
	for _, f := range gamedata.List("item_upgrade/id_meta_upgrade_schema") { // sorted by number
		s := &upgradeSchema{}
		gamedata.JSON(f, s)
		s.id, _ = strconv.Atoi(path.Base(f)[:4])
		out = append(out, s)
	}
	return out
})

// Upgrade brings an item's name and meta from any older version to the newest one.
func Upgrade(name string, meta int) (string, int) {
	for _, s := range upgradeSchemas() {
		if n, ok := s.RemappedMetas[name][meta]; ok {
			name, meta = n, 0
		} else if n, ok := s.RenamedIDs[name]; ok {
			name = n
		}
	}
	return name, meta
}

var legacyNames = sync.OnceValue(func() map[int]string {
	var ids map[string]int
	gamedata.JSON("item_upgrade/item_legacy_id_map.json", &ids)
	out := make(map[int]string, len(ids))
	for n, id := range ids {
		out[id] = n
	}
	return out
})

var r12Blocks = sync.OnceValue(func() map[string]string {
	var m map[string]string
	gamedata.JSON("item_upgrade/1.12.0_item_id_to_block_id_map.json", &m)
	return m
})

// Entry is an item type in the list the client gets on joining.
type Entry struct {
	Name           string
	ID             int
	ComponentBased bool
	Version        int
	Components     *nbt.Compound
}

// Version translates items for one version of the client.
type Version struct {
	Entries []Entry
	// Shield is the ID of the shield, whose network data has an extra field.
	Shield int

	ids        map[string]int
	names      map[int]string
	blockItems *blockMap
	blocks     *block.Palette
	downgrade  map[string]nameMeta
	protocol   int32 // the first one with this item list
}

type nameMeta struct {
	name   string
	meta   int
	remaps bool
}

func latest() *Version { return ForProtocol(block.LatestProtocol) }

// versions says which files are used from which protocol on, newest first, and which upgrade schemas that
// version already includes.
var versions = []struct {
	protocol      int32
	items, blocks string
	schema        int
}{
	{2259, "", "", 301}, {2225, "-1.26.60", "-1.26.60", 291}, {2193, "-1.26.50", "-1.26.50", 281},
	{2167, "-1.26.40", "-1.26.40", 271}, {1001, "-1.26.30", "-1.26.30", 261}, {975, "-1.26.20", "-1.26.20", 261},
	{944, "-1.26.10", "-1.26.10", 251}, {924, "-1.26.0", "-1.26.0", 251}, {898, "-1.21.130", "-1.26.0", 251},
	{859, "-1.21.120", "-1.26.0", 251}, {844, "-1.21.111", "-1.26.0", 251}, {827, "-1.21.100", "-1.21.100", 241},
	{819, "-1.21.93", "-1.21.93", 231}, {818, "-1.21.90", "-1.21.93", 231}, {800, "-1.21.80", "-1.21.93", 231},
	{786, "-1.21.70", "-1.21.70", 231}, {776, "-1.21.60", "-1.21.60", 231}, {766, "-1.21.50", "-1.21.60", 231},
	{748, "-1.21.40", "-1.21.40", 221}, {729, "-1.21.30", "-1.21.30", 211}, {712, "-1.21.20", "-1.21.20", 201},
	{685, "-1.21.2", "-1.21.2", 191}, {671, "-1.20.80", "-1.20.80", 181}, {662, "-1.20.70", "-1.20.70", 171},
	{649, "-1.20.60", "-1.20.60", 161}, {630, "-1.20.50", "-1.20.50", 151}, {618, "-1.20.40", "-1.20.40", 141},
	{594, "-1.20.10", "-1.20.10", 121}, {589, "-1.20.0", "-1.20.0", 111},
}

var loaded sync.Map // items suffix -> func() *Version

// ForProtocol returns the item translation of a client version. It's built once, when first needed.
func ForProtocol(protocol int32) *Version {
	for _, v := range versions {
		if protocol >= v.protocol {
			f, ok := loaded.Load(v.items)
			if !ok {
				f, _ = loaded.LoadOrStore(v.items, sync.OnceValue(func() *Version {
					return newVersion(v.items, v.blocks, v.schema, v.protocol)
				}))
			}
			return f.(func() *Version)()
		}
	}
	panic(fmt.Sprintf("no item list for protocol %d", protocol))
}

func newVersion(items, blocks string, schema int, protocol int32) *Version {
	v := &Version{ids: map[string]int{}, names: map[int]string{}, blocks: block.ForProtocol(protocol), downgrade: map[string]nameMeta{}, protocol: protocol}
	var list map[string]struct {
		ID        int    `json:"runtime_id"`
		Component bool   `json:"component_based"`
		Version   *int   `json:"version"`
		NBT       string `json:"component_nbt"`
	}
	gamedata.JSON("required_item_list"+items+".json", &list)
	for name, e := range list {
		en := Entry{Name: name, ID: e.ID, ComponentBased: e.Component, Version: 2, Components: nbt.NewCompound()}
		if e.Version != nil {
			en.Version = *e.Version
		}
		if e.NBT != "" {
			raw, err := base64.StdEncoding.DecodeString(e.NBT)
			if err == nil {
				en.Components, _, err = nbt.ReadCompound(raw, nbt.LittleEndian)
			}
			if err != nil {
				panic(fmt.Errorf("components of %s: %w", name, err))
			}
		}
		v.Entries = append(v.Entries, en)
		v.ids[name], v.names[e.ID] = e.ID, name
	}
	v.addCustoms()
	v.Shield = v.ids["minecraft:shield"]
	v.blockItems = blockItems()
	if blocks != "" {
		v.blockItems = loadBlockMap(blocks)
	}

	// Walk through the upgrades this version doesn't have yet, to know what each newer name was called before.
	for _, s := range upgradeSchemas() {
		if s.id <= schema {
			continue
		}
		for old, name := range s.RenamedIDs {
			if d, ok := v.downgrade[old]; ok {
				v.downgrade[name] = d
			} else if _, ok := v.ids[old]; ok {
				v.downgrade[name] = nameMeta{name: old}
			}
		}
		for old, metas := range s.RemappedMetas {
			if splitUp[old] {
				continue
			}
			base := old
			if d, ok := v.downgrade[old]; ok {
				base = d.name
			} else if _, ok := v.ids[old]; !ok {
				continue
			}
			for meta, name := range metas {
				v.downgrade[name] = nameMeta{base, meta, true}
			}
		}
	}
	return v
}

// ID returns the client's number of an item name, after renaming it to what this version calls it.
func (v *Version) ID(name string) (int, bool) {
	if d, ok := v.downgrade[name]; ok {
		name = d.name
	}
	id, ok := v.ids[name]
	return id, ok
}

// NetworkItem is a stack's type in the client's numbers. Block is 0 for items that aren't blocks.
type NetworkItem struct {
	ID, Meta int
	Block    uint32
}

// ToNetwork translates a stack's type. ok is false if this version doesn't have the item; the result is then
// the "update!" block.
func (v *Version) ToNetwork(s Stack) (n NetworkItem, ok bool) {
	name, meta := s.Name, s.Meta
	d, renamed := v.downgrade[name]
	if renamed {
		name = d.name
		if d.remaps {
			meta = d.meta
		}
	}
	id, ok := v.ids[name]
	if steps := lastMeta[name]; steps != nil && (meta < 0 || meta > lastKnown(steps, v.protocol)) {
		ok = false
	}
	isBlock := s.IsBlock
	if renamed && v.blockItems.toBlock[name] == "" {
		isBlock = false
	}
	if ok && isBlock {
		n.Block = v.blocks.Network(s.Block)
		ok = n.Block != v.blocks.Network(block.Unknown()) || s.Block == block.Unknown()
	}
	if !ok {
		return NetworkItem{ID: v.ids["minecraft:info_update"], Block: v.blocks.Network(block.Unknown())}, false
	}
	n.ID, n.Meta = id, meta
	return n, true
}

// Save is the NBT of a stack as this version of the client knows it, or nil if it doesn't have the item.
func (v *Version) Save(s Stack) *nbt.Compound {
	n, ok := v.ToNetwork(s)
	if !ok || s.Empty() {
		return nil
	}
	c := nbt.NewCompound().SetString("Name", v.names[n.ID]).SetShort("Damage", int64(n.Meta)).SetByte("Count", int64(int8(s.Count))).SetByte("WasPickedUp", 0)
	if s.IsBlock {
		if b, ok := v.blocks.State(s.Block); ok {
			c.SetTag("Block", b.NBT())
		}
	}
	if s.NBT.Len() > 0 {
		c.SetTag("tag", s.NBT.Clone())
	}
	return c
}

// FromNetwork reads a stack type sent by the client. The count and NBT are left for the caller.
func (v *Version) FromNetwork(n NetworkItem) (Stack, error) {
	name, ok := v.names[n.ID]
	if !ok {
		return Stack{}, fmt.Errorf("%w: unknown item number %d", ErrBadItem, n.ID)
	}
	var s Stack
	if v.blockItems.toBlock[name] != "" {
		if s.Block, ok = v.blocks.Server(n.Block); !ok {
			return Stack{}, fmt.Errorf("%w: unknown block number %d", ErrBadItem, n.Block)
		}
		s.IsBlock = true
	}
	s.Name, s.Meta = Upgrade(name, n.Meta)
	if s.IsBlock {
		s.standard()
	} else {
		s.addBlock()
	}
	return s, nil
}
