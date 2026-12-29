package item

import "github.com/CoreLightMc/BedrockProtocol/nbt"

// What each version of the game knows beyond the names of its items. An old client crashes when it has to show,
// for example, a potion of a newer version, so these numbers must never reach it.
// They come from the creative menus of the versions themselves.

type step struct {
	protocol int32 // the first version
	last     int   // the highest number it knows
}

func lastKnown(steps []step, protocol int32) int {
	last := -1
	for _, s := range steps {
		if protocol >= s.protocol {
			last = s.last
		}
	}
	return last
}

var (
	potions      = []step{{0, 42}, {685, 46}, {2259, 48}}
	enchantments = []step{{0, 37}, {685, 40}, {898, 41}}

	// lastMeta has the items whose meta is a kind the client looks up.
	lastMeta = map[string][]step{
		"minecraft:potion":           potions,
		"minecraft:splash_potion":    potions,
		"minecraft:lingering_potion": potions,
		"minecraft:arrow":            {{0, 43}, {685, 47}, {2259, 49}}, // the potion's number plus one
		"minecraft:suspicious_stew":  {{0, 12}},
		"minecraft:goat_horn":        {{0, 7}},
		"minecraft:ominous_bottle":   {{0, 4}},
	}

	// splitUp are old items that had become one item for each kind before the oldest version we support. The
	// upgrade files still give newer kinds a number of the old item, but no client has ever known those numbers.
	splitUp = map[string]bool{"minecraft:spawn_egg": true, "minecraft:boat": true, "minecraft:chest_boat": true, "minecraft:bucket": true}

	// menuSince says from which version on an item is in the creative menu, if the item itself is older.
	menuSince = map[string]int32{
		"minecraft:suspicious_stew": 859, "minecraft:bundle": 748,
		"minecraft:armadillo_spawn_egg": 671, "minecraft:armadillo_scute": 671, "minecraft:wolf_armor": 671,
		// chemistry
		"minecraft:compound": 685, "minecraft:rapid_fertilizer": 685, "minecraft:ice_bomb": 685, "minecraft:bleach": 685,
		"minecraft:underwater_torch": 685, "minecraft:chemical_heat": 685, "minecraft:medicine": 685, "minecraft:balloon": 685,
		"minecraft:glow_stick": 685, "minecraft:sparkler": 685, "minecraft:hard_glass": 685, "minecraft:hard_glass_pane": 685,
		"minecraft:colored_torch_blue": 685, "minecraft:colored_torch_red": 685, "minecraft:colored_torch_purple": 685, "minecraft:colored_torch_green": 685,
	}
)

func init() {
	for _, c := range []string{"white", "orange", "magenta", "light_blue", "yellow", "lime", "pink", "gray", "light_gray", "cyan",
		"purple", "blue", "brown", "green", "red", "black"} {
		menuSince["minecraft:hard_"+c+"_stained_glass"] = 685
		menuSince["minecraft:hard_"+c+"_stained_glass_pane"] = 685
	}
}

// InMenu reports whether the version has the item in its creative menu.
func (v *Version) InMenu(s Stack) bool {
	if v.protocol < menuSince[s.Name] {
		return false
	}
	_, ok := v.ToNetwork(s)
	return ok && v.KnownEnchantments(s.NBT) == s.NBT
}

// KnownEnchantments returns the NBT without the enchantments the version doesn't know: t itself if it knows all.
func (v *Version) KnownEnchantments(t *nbt.Compound) *nbt.Compound {
	if t == nil {
		return t
	}
	l := t.GetListTag("ench")
	if l.Len() == 0 {
		return t
	}
	last := int64(lastKnown(enchantments, v.protocol))
	keep := nbt.NewList()
	for _, e := range l.Values {
		if c, ok := e.(*nbt.Compound); ok {
			if id := c.GetShort("id", -1); id >= 0 && id <= last {
				keep.Append(c)
			}
		}
	}
	if keep.Len() == l.Len() {
		return t
	}
	return t.Clone().SetTag("ench", keep)
}

// LastEnchantment is the highest number of an enchantment that the version knows.
func (v *Version) LastEnchantment() int { return lastKnown(enchantments, v.protocol) }
