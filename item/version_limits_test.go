package item

import (
	"testing"

	bedrockdata "github.com/CoreLightMc/BedrockData"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

func book(id int) Stack {
	l := nbt.NewList()
	l.Append(nbt.NewCompound().SetShort("id", int64(id)).SetShort("lvl", 1))
	s := Must("enchanted_book", 1)
	s.NBT = nbt.NewCompound().SetTag("ench", l)
	return s
}

// An item of a newer version crashes the client as soon as it shows the item.
func TestOldVersionsGetNothingNew(t *testing.T) {
	kind := func(name string, meta int) Stack { s := Must(name, 1); s.Meta = meta; return s }
	for _, c := range []struct {
		item  Stack
		since int32
	}{
		{kind("potion", 42), 589}, {kind("potion", 46), 685}, {kind("splash_potion", 47), 2259}, {kind("lingering_potion", 48), 2259},
		{kind("arrow", 43), 589}, {kind("arrow", 47), 685}, {kind("arrow", 48), 2259},
		{kind("potion", 49), 9999}, {kind("potion", -1), 9999}, {kind("goat_horn", 8), 9999},
		{Must("pale_oak_boat", 1), 766}, {Must("pale_oak_chest_boat", 1), 766}, {Must("happy_ghast_spawn_egg", 1), 0}, {Must("zombie_spawn_egg", 1), 589},
		{Must("sulfur_cube_bucket", 1), 975}, {Must("water_bucket", 1), 589}, {Must("oak_boat", 1), 589},
		{book(37), 589}, {book(40), 685}, {book(41), 898},
	} {
		for _, v := range bedrockdata.Profiles() {
			if c.since == 0 { // came with a version between two lists: only the ends are certain
				if v.Protocol != 589 && v.Protocol != 2259 {
					continue
				}
				if got := ForProtocol(v.Protocol).InMenu(c.item); got != (v.Protocol == 2259) {
					t.Errorf("%v in %d: %v", c.item, v.Protocol, got)
				}
			} else if got, want := ForProtocol(v.Protocol).InMenu(c.item), v.Protocol >= c.since; got != want {
				t.Errorf("%v (%v) in %d: %v, not %v", c.item, c.item.NBT, v.Protocol, got, want)
			}
		}
	}
	old := ForProtocol(748)
	if n := old.KnownEnchantments(book(41).NBT); n.GetListTag("ench").Len() != 0 {
		t.Error("an unknown enchantment is sent")
	}
	if b := book(9); old.KnownEnchantments(b.NBT) != b.NBT {
		t.Error("a known enchantment is changed")
	}
	if _, ok := old.ToNetwork(kind("potion", 47)); ok {
		t.Error("an unknown potion is sent")
	}
}
