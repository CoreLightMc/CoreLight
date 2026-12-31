package item

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"corelight/block"
	"corelight/gamedata"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// kinds says how many of an item fit in one slot, as in NetherGames. All others: 64.
var kinds = sync.OnceValue(func() map[string]int {
	var tags map[string][]string
	gamedata.JSON("item_tags.json", &tags)
	out := map[string]int{}
	for _, t := range []string{"is_armor", "is_tool", "is_spear", "boats", "music_disc", "is_minecart", "horse_armor", "nautilus_armor", "harness"} {
		for _, n := range tags["minecraft:"+t] {
			out[n] = 1
		}
	}
	for _, t := range []string{"sign", "banner", "egg"} {
		for _, n := range tags["minecraft:"+t] {
			out[n] = 16
		}
	}
	for _, n := range strings.Fields(`bed straw_bed cake shield bow crossbow trident fishing_rod flint_and_steel shears brush carrot_on_a_stick
		warped_fungus_on_a_stick spyglass goat_horn totem_of_undying saddle mushroom_stew beetroot_soup rabbit_stew suspicious_stew potion
		splash_potion lingering_potion medicine enchanted_book writable_book lava_bucket water_bucket milk_bucket powder_snow_bucket boat chest_boat`) {
		out["minecraft:"+n] = 1
	}
	for _, n := range strings.Fields("bucket snowball ender_pearl honey_bottle ice_bomb ice_ball written_book armor_stand") {
		out["minecraft:"+n] = 16
	}
	for _, e := range latest().Entries {
		_, set := out[e.Name]
		switch {
		case set:
		case strings.HasSuffix(e.Name, "_bucket"), strings.HasSuffix(e.Name, "shulker_box"), strings.HasSuffix(e.Name, "bundle"), e.Name == "minecraft:mace":
			out[e.Name] = 1
		}
	}
	return out
})

// MaxCount is how many of the item fit in one slot.
func (s Stack) MaxCount() int {
	if c := s.Custom(); c != nil {
		return c.Max
	}
	if n, ok := kinds()[s.Name]; ok {
		return n
	}
	return 64
}

// ArmorSlot tells where the item can be worn: 0 head, 1 chest, 2 legs, 3 feet. ok is false for everything else.
func (s Stack) ArmorSlot() (slot int, ok bool) {
	if c := s.Custom(); c != nil && c.Armor != nil {
		return c.Armor.Slot, true
	}
	n := s.Vanilla()
	switch n {
	case "elytra":
		return 1, true
	case "carved_pumpkin", "skeleton_skull", "wither_skeleton_skull":
		return 0, true
	}
	for suffix, slot := range map[string]int{"_helmet": 0, "_chestplate": 1, "_leggings": 2, "_boots": 3, "_head": 0} {
		if strings.HasSuffix(n, suffix) {
			return slot, true
		}
	}
	return 0, false
}

// Wearable tells whether using the item puts it on. Heads and pumpkins are placed instead.
func (s Stack) Wearable() bool {
	_, ok := s.ArmorSlot()
	return ok && !s.IsBlock
}

// Damage is how worn a tool or a piece of armour is.
func (s Stack) Damage() int { return int(s.NBT.GetInt("Damage")) }

// WithDamage sets how worn the item is.
func (s Stack) WithDamage(n int) Stack {
	if n <= 0 {
		return s.WithTag("Damage", nil)
	}
	return s.WithTag("Damage", nbt.Int(n))
}

// Parse reads an item the way players and configs write it: "diamond", "minecraft:diamond", or the old "wool:14" and "35:14".
func Parse(text string, count int) (Stack, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	if s, ok := New(text, count); ok {
		return s, nil
	}
	name, meta := strings.TrimPrefix(text, "minecraft:"), 0
	if n, m, ok := strings.Cut(name, ":"); ok {
		v, err := strconv.ParseUint(m, 10, 15)
		if err != nil {
			return Stack{}, fmt.Errorf("there is no item %q", text)
		}
		name, meta = n, int(v)
	}
	var s Stack
	var err error
	if id, e := strconv.Atoi(name); e == nil {
		s, err = FromLegacyID(id, meta, count)
	} else {
		s, err = FromLegacy(name, meta, count)
	}
	if _, known := latest().ids[s.Name]; err != nil || !known {
		return Stack{}, fmt.Errorf("there is no item %q", text)
	}
	return s, nil
}

// ---- the creative menu

// CreativeEntry is an item of the creative menu.
type CreativeEntry struct {
	Item     Stack
	Category string // construction, nature, equipment or items
	Group    *CreativeGroup
}

// CreativeGroup is a part of the menu that folds up. Group is nil for items outside of any.
type CreativeGroup struct {
	Name string // a key of the game's language files
	Icon Stack
}

// creativeItem is an item in the data files: a name, or an object if there's more to say.
type creativeItem struct {
	Name        string `json:"name"`
	BlockStates string `json:"block_states"`
	Meta        int    `json:"meta"`
	NBT         string `json:"nbt"`
}

func (c *creativeItem) UnmarshalJSON(b []byte) error {
	if b[0] == '"' {
		return json.Unmarshal(b, &c.Name)
	}
	type plain creativeItem
	return json.Unmarshal(b, (*plain)(c))
}

func decodeNBT(text string) *nbt.Compound {
	raw, err := base64.StdEncoding.DecodeString(text)
	if err == nil {
		var c *nbt.Compound
		if c, _, err = nbt.ReadCompound(raw, nbt.LittleEndian); err == nil {
			return c
		}
	}
	panic(fmt.Errorf("creative menu: %w", err))
}

type creativeFile struct {
	category string
	groups   []struct {
		Icon  *creativeItem  `json:"group_icon"`
		Name  string         `json:"group_name"`
		Items []creativeItem `json:"items"`
	}
}

var creativeFiles = sync.OnceValue(func() []creativeFile {
	var out []creativeFile
	for _, c := range []string{"construction", "nature", "equipment", "items"} {
		f := creativeFile{category: c}
		gamedata.JSON("creative/"+c+".json", &f.groups)
		out = append(out, f)
	}
	return out
})

// itemStates is the block state each block item stands for, as the game itself has it in the creative menu.
var itemStates = sync.OnceValue(func() map[string]block.ID {
	out := map[string]block.ID{}
	for _, f := range creativeFiles() {
		for _, g := range f.groups {
			for _, i := range g.Items {
				if b, ok := blockItems().toBlock[i.Name]; ok && i.BlockStates != "" {
					st := map[string]nbt.Tag{}
					c := decodeNBT(i.BlockStates)
					for _, k := range c.Keys() {
						st[k] = c.Get(k)
					}
					if id, ok := block.FromData(block.StateData{Name: b, States: st}); ok {
						out[i.Name] = id
					}
				}
			}
		}
	}
	return out
})

func (c creativeItem) stack() (Stack, bool) {
	s, ok := New(c.Name, 1)
	s.Meta = c.Meta
	if c.NBT != "" {
		s.NBT = decodeNBT(c.NBT)
	}
	return s, ok
}

// Creative returns the game's creative menu. It must not be changed.
var Creative = again(func() []CreativeEntry {
	var out []CreativeEntry
	for _, f := range creativeFiles() {
		for _, g := range f.groups {
			var group *CreativeGroup
			if g.Icon != nil && g.Icon.Name != "" {
				if icon, ok := g.Icon.stack(); ok {
					group = &CreativeGroup{g.Name, icon}
				}
			}
			for _, i := range g.Items {
				if s, ok := i.stack(); ok {
					out = append(out, CreativeEntry{s, f.category, group})
				}
			}
		}
	}
	return withCustoms(out)
})
