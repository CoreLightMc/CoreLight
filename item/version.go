package item

import (
	"encoding/base64"
	"fmt"
	"path"
	"strconv"
	"sync"

	"corelight/block"
	"corelight/gamedata"

	bedrockdata "github.com/CoreLightMc/BedrockData"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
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
	protocol   int32 // the first one with these files
}

type nameMeta struct {
	name   string
	meta   int
	remaps bool
}

func latest() *Version { return ForProtocol(block.LatestProtocol) }

// dataFiles is what a Version is made of. Versions of the game that have the same files share one.
type dataFiles struct {
	blocks, blockItems, items string
	schema                    int // the last upgrade that is already in them
}

func filesOf(p bedrockdata.Profile) dataFiles {
	return dataFiles{p.BlockStates(), p.BlockItems(), p.Items(), p.ItemSchema}
}

var loaded sync.Map // dataFiles -> func() *Version

// ForProtocol returns the item translation of a client version. It's built once, when first needed.
func ForProtocol(protocol int32) *Version {
	files := filesOf(gamedata.ForProtocol(protocol))
	f, ok := loaded.Load(files)
	if !ok {
		f, _ = loaded.LoadOrStore(files, sync.OnceValue(func() *Version { return newVersion(files) }))
	}
	return f.(func() *Version)()
}

func newVersion(files dataFiles) *Version {
	v := &Version{ids: map[string]int{}, names: map[int]string{}, downgrade: map[string]nameMeta{}}
	for _, p := range bedrockdata.Profiles() { // newest first
		if filesOf(p) == files {
			v.protocol = p.Protocol
		}
	}
	v.blocks = block.ForProtocol(v.protocol)
	var list map[string]struct {
		ID        int    `json:"runtime_id"`
		Component bool   `json:"component_based"`
		Version   *int   `json:"version"`
		NBT       string `json:"component_nbt"`
	}
	gamedata.JSON(files.items, &list)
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
	if files.blockItems != bedrockdata.Latest().BlockItems() {
		v.blockItems = loadBlockMap(files.blockItems)
	}

	// Walk through the upgrades this version doesn't have yet, to know what each newer name was called before.
	for _, s := range upgradeSchemas() {
		if s.id <= files.schema {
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
				// Some items had several numbers, such as one for each direction. The lowest is the item itself.
				if d, ok := v.downgrade[name]; !ok || !d.remaps || d.name != base || meta < d.meta {
					v.downgrade[name] = nameMeta{base, meta, true}
				}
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
