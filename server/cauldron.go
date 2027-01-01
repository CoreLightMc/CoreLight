package server

import (
	"strings"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// CauldronUseEvent is called before a player changes what is in a cauldron, or uses it on the held item.
type CauldronUseEvent struct {
	Cancellable
	Player *Player
	World  *World
	Pos    world.BlockPos
	Item   item.Stack // in the hand
	Result item.Stack // what the player gets for it; plugins may change it
	Level  int        // how full it will be, from 0 to 6
}

// dyeColors are the colours of the dyes for leather, water and fireworks, in the order of the names in dyes.
var dyeColors = [16]uint32{0x1d1d21, 0xb02e26, 0x5e7c16, 0x835432, 0x3c44aa, 0x8932b8, 0x169c9c, 0x9d9d97, 0x474f52, 0xf38baa, 0x80c71f, 0xfed83d, 0x3ab3da, 0xc74ebd, 0xf9801d, 0xf0f0f0}

// dyeOf is the number of a dye's colour, or -1. Some other items colour as well.
func dyeOf(s item.Stack) int {
	n := strings.TrimPrefix(s.Name, "minecraft:")
	switch n {
	case "ink_sac":
		n = "black_dye"
	case "lapis_lazuli":
		n = "blue_dye"
	case "cocoa_beans":
		n = "brown_dye"
	case "bone_meal":
		n = "white_dye"
	}
	n, ok := strings.CutSuffix(n, "_dye")
	if !ok || s.Empty() {
		return -1
	}
	for i, d := range dyes {
		if d == n {
			return i
		}
	}
	return -1
}

// mixColors is the average of colours.
func mixColors(colors ...uint32) uint32 {
	var r, g, b, n uint32
	for _, c := range colors {
		r, g, b, n = r+c>>16&255, g+c>>8&255, b+c&255, n+1
	}
	if n == 0 {
		return 0
	}
	return r/n<<16 | g/n<<8 | b/n
}

const leatherColor = "customColor"

func colorable(s item.Stack) bool {
	n := s.Name
	return strings.HasPrefix(n, "minecraft:leather_") || n == "minecraft:wolf_armor"
}

// fillCauldron changes how much of a plain liquid is in a cauldron.
func (w *World) fillCauldron(p world.BlockPos, id block.ID, liquid string, level int) {
	w.setCauldron(p, id, liquid, level, nil)
}

// setCauldron also changes the potion or the colour in it; other is called with its data and may be nil.
func (w *World) setCauldron(p world.BlockPos, id block.ID, liquid string, level int, other func(t *nbt.Compound)) {
	level = max(0, min(6, level))
	if level == 0 {
		liquid = "water"
	}
	w.change(p, id.WithText("cauldron_liquid", liquid).WithInt("fill_level", level))
	t := w.tileOf(p, id)
	if level == 0 || other == nil && id.Text("cauldron_liquid") != liquid || !t.Has("PotionId") {
		t.Remove("CustomColor")
		t.SetShort("PotionId", -1).SetShort("PotionType", -1)
	}
	if other != nil {
		other(t)
	}
	w.SetTile(p, t)
	w.refresh(p)
}

var potionKinds = [3]string{"minecraft:potion", "minecraft:splash_potion", "minecraft:lingering_potion"}

func (p *Player) useCauldron(pos world.BlockPos, id block.ID) bool {
	w, held := p.loc.World, p.HeldItem()
	level, liquid := id.Int("fill_level"), id.Text("cauldron_liquid")
	t := w.tileOf(pos, id)
	potion, kind := -1, 0
	if t.Has("PotionId") {
		potion, kind = int(t.GetShort("PotionId")), int(t.GetShort("PotionType"))
	}
	if level == 0 || liquid != "water" {
		potion = -1
	}
	water := level > 0 && liquid == "water" && potion < 0
	color, colored := uint32(t.GetInt("CustomColor"))&0xffffff, water && t.Has("CustomColor")

	// do gives the player something for the held item and changes the cauldron.
	do := func(result item.Stack, what string, to int, event int64, other func(*nbt.Compound)) bool {
		e := emit(p, &CauldronUseEvent{Player: p, World: w, Pos: pos, Item: held, Result: result, Level: max(0, min(6, to))})
		if e.Cancelled() || w.Block(pos) != id || !p.HeldItem().Equal(held) {
			p.view.correctHand()
			return true
		}
		if p.mode == Creative && held.MaxCount() == 1 && held.Vanilla() == e.Result.Vanilla() { // washed or dyed
			p.SetHeldItem(e.Result)
		} else {
			p.swap(held, e.Result)
		}
		w.setCauldron(pos, id, what, e.Level, other)
		w.levelEvent(pos, event, 0)
		return true
	}
	empty := func(result item.Stack) bool {
		return do(result, "water", 0, types.LevelEvent_CAULDRON_EXPLODE, nil)
	}
	plain := func(t *nbt.Compound) { t.SetShort("PotionId", -1).SetShort("PotionType", -1).Remove("CustomColor") }
	bucket, bottle := item.Must("bucket", 1), item.Must("glass_bottle", 1)

	switch held.Name {
	case "minecraft:water_bucket", "minecraft:lava_bucket", "minecraft:powder_snow_bucket":
		what := strings.TrimSuffix(strings.TrimPrefix(held.Name, "minecraft:"), "_bucket")
		event := map[string]int64{"water": types.LevelEvent_CAULDRON_FILL_WATER, "lava": types.LevelEvent_SOUND_CAULDRON_FILL_LAVA,
			"powder_snow": types.LevelEvent_SOUND_CAULDRON_FILL_POWDER_SNOW}[what]
		if level > 0 && (potion >= 0 || liquid != what) {
			return empty(bucket)
		}
		return do(bucket, what, 6, event, plain)
	case "minecraft:bucket":
		if level == 6 && potion < 0 {
			event := map[string]int64{"water": types.LevelEvent_CAULDRON_TAKE_WATER, "lava": types.LevelEvent_SOUND_CAULDRON_TAKE_LAVA,
				"powder_snow": types.LevelEvent_SOUND_CAULDRON_TAKE_POWDER_SNOW}[liquid]
			return do(item.Must(liquid+"_bucket", 1), "water", 0, event, nil)
		}
		return true
	case "minecraft:glass_bottle":
		if liquid != "water" || level < 2 {
			return true
		}
		s, event := item.Must("potion", 1), int64(types.LevelEvent_CAULDRON_TAKE_WATER)
		if potion >= 0 {
			s, event = item.Must(potionKinds[max(0, min(2, kind))], 1), types.LevelEvent_CAULDRON_TAKE_POTION
			s.Meta = potion
		}
		return do(s, liquid, level-2, event, func(*nbt.Compound) {})
	case potionKinds[0], potionKinds[1], potionKinds[2]:
		what := 0
		for i, n := range potionKinds {
			if n == held.Name {
				what = i
			}
		}
		switch {
		case held.Meta == 0 && what == 0 && (level == 0 || water):
			if level < 6 {
				return do(bottle, "water", level+2, types.LevelEvent_CAULDRON_FILL_WATER, func(*nbt.Compound) {})
			}
		case level == 0 || potion == held.Meta && kind == what:
			if level < 6 {
				return do(bottle, "water", level+2, types.LevelEvent_CAULDRON_FILL_POTION, func(t *nbt.Compound) {
					t.SetShort("PotionId", int64(held.Meta)).SetShort("PotionType", int64(what)).Remove("CustomColor")
				})
			}
		default:
			return empty(bottle)
		}
		return true
	}
	if !water {
		return false
	}
	if d := dyeOf(held); d >= 0 {
		now := dyeColors[d]
		if colored {
			now = mixColors(color, now)
		}
		return do(item.Stack{}, liquid, level, types.LevelEvent_CAULDRON_ADD_DYE, func(t *nbt.Compound) { t.SetInt("CustomColor", int64(int32(0xff000000|now))) })
	}
	keep := func(*nbt.Compound) {}
	switch {
	case colorable(held) && colored:
		return do(held.WithCount(1).WithTag(leatherColor, nbt.Int(int32(0xff000000|color))), liquid, level-1, types.LevelEvent_CAULDRON_DYE_ARMOR, keep)
	case colorable(held) && held.NBT.Has(leatherColor):
		return do(held.WithCount(1).WithTag(leatherColor, nil), liquid, level-1, types.LevelEvent_CAULDRON_CLEAN_ARMOR, keep)
	case held.Name == "minecraft:banner" && !colored:
		if l := held.NBT.GetListTag("Patterns"); l.Len() > 0 {
			var left nbt.Tag
			if l.Len() > 1 {
				left = nbt.NewList(l.Values[:l.Len()-1]...)
			}
			return do(held.WithCount(1).WithTag("Patterns", left), liquid, level-1, types.LevelEvent_CAULDRON_CLEAN_BANNER, keep)
		}
	case isShulker(held.Name) && held.Name != "minecraft:undyed_shulker_box" && !colored:
		clean := item.Must("undyed_shulker_box", 1)
		clean.NBT = held.NBT.Clone()
		return do(clean, liquid, level-1, types.LevelEvent_CAULDRON_CLEAN_ARMOR, keep)
	}
	return false
}
