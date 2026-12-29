package server

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"corelight/item"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// ---- what is made in the crafting grid without a recipe of its own, because it depends on the data of the items

// gridItem is an ingredient, in the number that is needed to make the thing once.
type gridItem struct {
	item.Stack
	slot int64 // in the client's "UI" window, or -1 if it comes from elsewhere
}

// ingredients looks ahead at what the request is going to use up.
func (t *transaction) ingredients(times int) (out []gridItem, err error) {
	for _, a := range t.request.Actions {
		c, ok := a.(*types.CraftingConsumeInputStackRequestAction)
		if !ok {
			continue
		}
		if c.Source == nil || c.Source.ContainerName == nil || c.Count < 1 || c.Count > 255 || c.Count%int64(times) != 0 {
			return nil, errors.New("bad ingredients")
		}
		container := c.Source.ContainerName.ContainerId
		tr, slot, ok := t.p.view.locateUI(container, c.Source.SlotId)
		if !ok || tr.Item(slot).Count < int(c.Count) {
			return nil, errors.New("the ingredients aren't there")
		}
		i := gridItem{tr.Item(slot).WithCount(int(c.Count) / times), -1}
		if container == types.ContainerUIIds_CRAFTING_INPUT {
			i.slot = c.Source.SlotId
		}
		out = append(out, i)
	}
	if len(out) == 0 {
		return nil, errors.New("made of nothing")
	}
	return out, nil
}

// grid is what lies in the crafting grid.
func (t *transaction) grid() []item.Stack {
	if table := t.p.view.table; table != nil {
		return table.Items()
	}
	return t.p.grid.Items()
}

// fireworks tells whether a recipe makes something whose look comes from its ingredients.
func fireworks(r *item.Recipe) bool {
	return len(r.Output) == 1 && r.Output[0].Name == "minecraft:firework_rocket" && slices.ContainsFunc(r.Input, func(i item.Ingredient) bool { return i.Name == "minecraft:firework_star" })
}

func (t *transaction) special(times int) error {
	if s := t.p.station(); s != "" && s != item.CraftingTable || t.p.s.recipeBook().plain {
		return errors.New("not at a crafting table")
	}
	in, err := t.ingredients(times)
	if err != nil {
		return err
	}
	out, back := t.combine(in)
	if out.Empty() {
		return fmt.Errorf("%v don't make anything", in)
	}
	if times > 1 && (out.MaxCount() == 1 || len(back) > 0) {
		return errors.New("one at a time")
	}
	all := append([]item.Stack{out.WithCount(out.Count * times)}, back...) // some clients take the original of a copy as well, the others get it
	used := make([]item.Stack, len(in))
	for i, s := range in {
		used[i] = s.WithCount(s.Count * times)
	}
	return t.make(&making{station: item.CraftingTable, times: times, output: all, first: true, right: exactly(used...)})
}

var starShapes = map[string]int64{"minecraft:fire_charge": 1, "minecraft:gold_nugget": 2, "minecraft:feather": 4}

// combine finds out what the things make. back are those that aren't used up.
func (t *transaction) combine(in []gridItem) (out item.Stack, back []item.Stack) {
	have := map[string]int{}
	var colors []byte
	var stars []item.Stack
	shape, shapes, others := int64(0), 0, 0
	for _, s := range in {
		n := s.Vanilla()
		k, isShape := starShapes[s.Name]
		if strings.HasSuffix(n, "_skull") || strings.HasSuffix(n, "_head") {
			k, isShape = 3, true
		}
		switch c := dyeOf(s.Stack); {
		case c >= 0:
			for range s.Count {
				colors = append(colors, byte(c))
			}
		case isShape:
			shape, shapes = k, shapes+s.Count
		case n == "firework_star":
			for range s.Count {
				stars = append(stars, s.WithCount(1))
			}
		default:
			if n != "gunpowder" && n != "paper" && n != "glowstone_dust" && n != "diamond" {
				others++
			}
			have[n] += s.Count
		}
	}
	a := in[0]
	powder := have["gunpowder"]
	switch {
	case len(in) == 2 && a.Name == in[1].Name && a.Durability() > 0 && a.Count == 1 && in[1].Count == 1: // repairing
		most := a.Durability()
		out = item.Stack{Name: a.Name, Count: 1}
		return out.WithDamage(max(0, most-(most-a.Damage())-(most-in[1].Damage())-most*5/100)), nil
	case others > 0:
		return t.copies(in)
	case len(stars) == 0 && powder == 1 && len(colors) > 0 && shapes <= 1 && have["glowstone_dust"] <= 1 && have["diamond"] <= 1 && have["paper"] == 0: // a star
		list := make([]uint32, len(colors))
		for i, c := range colors {
			list[i] = dyeColors[c]
		}
		e := nbt.NewCompound().SetTag("FireworkColor", nbt.ByteArray(colors)).SetTag("FireworkFade", nbt.ByteArray{}).SetByte("FireworkFlicker", int64(have["glowstone_dust"])).
			SetByte("FireworkTrail", int64(have["diamond"])).SetByte("FireworkType", shape)
		out = item.Must("firework_star", 1)
		out.Meta = int(colors[0])
		return out.WithTag("FireworksItem", e).WithTag("customColor", nbt.Int(int32(mixColors(list...)|0xff000000))), nil
	case len(stars) == 1 && len(colors) > 0 && shapes == 0 && len(have) == 0: // another colour at the end
		e := stars[0].NBT.GetCompoundTag("FireworksItem")
		if e == nil {
			return out, nil
		}
		return stars[0].WithTag("FireworksItem", e.Clone().SetTag("FireworkFade", nbt.ByteArray(colors))), nil
	case have["paper"] == 1 && powder >= 1 && powder <= 3 && len(stars) <= 7 && len(colors) == 0 && shapes == 0 && len(have) == 2: // a rocket
		l := nbt.NewList()
		for _, s := range stars {
			if e := s.NBT.GetCompoundTag("FireworksItem"); e != nil {
				l.Append(e.Clone())
			}
		}
		return item.Must("firework_rocket", 3).WithTag("Fireworks", nbt.NewCompound().SetTag("Explosions", l).SetByte("Flight", int64(powder))), nil
	}
	return out, nil
}

// copies are of books, banners and maps, and pots with pictures.
func (t *transaction) copies(in []gridItem) (out item.Stack, back []item.Stack) {
	count := func(name string) (n int) {
		for _, s := range in {
			if s.Vanilla() == name {
				n += s.Count
			}
		}
		return n
	}
	total := 0
	for _, s := range in {
		total += s.Count
	}
	// original finds what is copied, among the ingredients or beside them.
	original := func(f func(item.Stack) bool) (s item.Stack, used bool) {
		for _, s := range in {
			if f(s.Stack) {
				return s.WithCount(1), true
			}
		}
		for _, s := range t.grid() {
			if !s.Empty() && f(s) {
				return s.WithCount(1), false
			}
		}
		return item.Stack{}, false
	}
	give := func(copy, from item.Stack, used bool) (item.Stack, []item.Stack) {
		if used {
			back = append(back, from)
		}
		return copy, back
	}
	switch {
	case count("writable_book") > 0:
		n := count("writable_book")
		book, used := original(func(s item.Stack) bool { return s.Name == "minecraft:written_book" })
		if book.Empty() || total != n+int(number(used)) || n > 8 || book.NBT.GetInt("generation") >= 2 {
			return out, nil
		}
		return give(book.WithTag("generation", nbt.Int(book.NBT.GetInt("generation")+1)).WithCount(n), book, used)
	case count("banner") > 0:
		plain := in[slices.IndexFunc(in, func(s gridItem) bool { return s.Name == "minecraft:banner" })].Stack
		from, used := original(func(s item.Stack) bool { return s.Name == "minecraft:banner" && s.NBT.GetListTag("Patterns").Len() > 0 })
		for _, s := range in {
			if s.NBT.GetListTag("Patterns").Len() == 0 {
				plain = s.Stack
			}
		}
		if from.Empty() || plain.NBT.GetListTag("Patterns").Len() > 0 || plain.Meta != from.Meta || total != 1+int(number(used)) || plain.NBT.GetInt("Type") != 0 || from.NBT.GetInt("Type") != 0 {
			return out, nil
		}
		return give(from, from, used)
	case count("filled_map") > 0:
		if total == 1+count("empty_map") && count("filled_map") == 1 {
			for _, s := range in {
				if s.Name == "minecraft:filled_map" {
					return s.WithCount(total), nil
				}
			}
		}
		if count("paper") == 8 && total == 9 {
			for _, s := range in {
				if s.Name == "minecraft:filled_map" {
					return t.p.zoomMap(s.Stack), nil
				}
			}
		}
		return out, nil
	}
	// four bricks or sherds around the middle
	places := map[int64]int{33: 0, 35: 1, 39: 2, 37: 3} // back, left, front, right
	names := make([]nbt.Tag, 4)
	for _, s := range in {
		i, ok := places[s.slot]
		if !ok || s.Count != 1 || len(in) != 4 || s.Name != "minecraft:brick" && !item.HasTag(s.Name, "minecraft:decorated_pot_sherds") {
			return out, nil
		}
		names[i] = nbt.String(s.Name)
	}
	if slices.Contains(names, nil) {
		return out, nil
	}
	return item.Must("decorated_pot", 1).WithTag("sherds", nbt.NewList(names...)), nil
}

// ---- experience from furnaces

var smeltXP = map[string]float64{"iron_ingot": 0.7, "copper_ingot": 0.7, "redstone": 0.7, "gold_ingot": 1, "diamond": 1, "emerald": 1, "lapis_lazuli": 0.2, "quartz": 0.2,
	"netherite_scrap": 2, "cooked_beef": 0.35, "cooked_porkchop": 0.35, "cooked_chicken": 0.35, "cooked_mutton": 0.35, "cooked_rabbit": 0.35, "cooked_cod": 0.35,
	"cooked_salmon": 0.35, "baked_potato": 0.35, "brick": 0.3, "hardened_clay": 0.35, "charcoal": 0.15, "sponge": 0.15, "lime_dye": 0.1}

// earn counts the experience for one more thing.
func (f *furnace) earn(s item.Stack) {
	xp, ok := smeltXP[s.Vanilla()]
	if !ok {
		xp = 0.1
	}
	f.xp += int(xp)
	if rand.Float64() < xp-math.Floor(xp) {
		f.xp++
	}
}

// smelted gives the player the experience of a furnace when they take something out of it.
func (p *Player) smelted(changes []SlotChange) {
	if p.view.box == nil {
		return
	}
	b := p.view.box.parts[0]
	f, ok := b.machine.(*furnace)
	if !ok || f.xp == 0 {
		return
	}
	for _, c := range changes {
		if c.Inventory == b.Inventory && c.Slot == slotSmelted && (c.After.Empty() || c.After.Count < c.Before.Count) {
			p.loc.World.DropXP(p.loc.Pos, f.xp)
			f.xp, b.dirty = 0, true
			return
		}
	}
}
