package server

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// ---- tables: windows whose slots only exist while they're open

type tableKind struct {
	station string
	window  int64
	slots   []int64 // the numbers of its slots in the client's "UI" window
}

// Stations that have no recipes.
const (
	stationAnvil      = "anvil"
	stationEnchanting = "enchanting_table"
	stationGrindstone = "grindstone"
	stationLoom       = "loom"
)

var tableKinds = map[string]tableKind{
	"crafting_table":    {item.CraftingTable, types.WindowTypes_WORKBENCH, []int64{32, 33, 34, 35, 36, 37, 38, 39, 40}},
	"stonecutter":       {item.Stonecutter, types.WindowTypes_STONECUTTER, []int64{3}},
	"stonecutter_block": {item.Stonecutter, types.WindowTypes_STONECUTTER, []int64{3}},
	"cartography_table": {item.Cartography, types.WindowTypes_CARTOGRAPHY, []int64{12, 13}},
	"smithing_table":    {item.SmithingTable, types.WindowTypes_SMITHING_TABLE, []int64{53, 51, 52}}, // template, item, material
	"anvil":             {stationAnvil, types.WindowTypes_ANVIL, []int64{1, 2}},
	"chipped_anvil":     {stationAnvil, types.WindowTypes_ANVIL, []int64{1, 2}},
	"damaged_anvil":     {stationAnvil, types.WindowTypes_ANVIL, []int64{1, 2}},
	"enchanting_table":  {stationEnchanting, types.WindowTypes_ENCHANTMENT, []int64{14, 15}}, // item, lapis
	"grindstone":        {stationGrindstone, types.WindowTypes_GRINDSTONE, []int64{16, 17}},
	"beacon":            {stationBeacon, types.WindowTypes_BEACON, []int64{types.UIInventorySlotOffset_BEACON_PAYMENT}},
	"loom":              {stationLoom, types.WindowTypes_LOOM, []int64{9, 10, 11}}, // banner, dye, pattern
}

func tableOf(id block.ID) (tableKind, bool) {
	k, ok := tableKinds[id.Vanilla()]
	return k, ok
}

// openTable is a table that a player works at.
type openTable struct {
	tableKind
	*Inventory
	view *trackedInventory
	w    *World
	pos  world.BlockPos

	offers  map[int64]enchantOffer // of an enchanting table, by the number that the client uses
	offered item.Stack             // what they are for
}

type enchantOffer struct {
	item.EnchantOption
	cost int
}

// openTable shows the player the window of a table. done is false if the block isn't one.
func (p *Player) openTable(at world.BlockPos, id block.ID) (done bool) {
	k, ok := tableOf(id)
	if !ok {
		return false
	}
	w := p.loc.World
	t := &openTable{tableKind: k, Inventory: NewInventory(len(k.slots)), w: w, pos: at}
	if k.station == stationBeacon {
		t.accepts = func(_ int, s item.Stack) bool { return beaconPayment(s) }
	}
	if emit(p, &InventoryOpenEvent{Player: p, World: w, Pos: at, Inventory: t.Inventory}).Cancelled() {
		return true
	}
	v := p.view
	v.open(func() {
		v.nextWindow(k.window)
		v.table = t
		t.view = v.track(t.Inventory, types.ContainerIds_UI, k.slots...)
		p.Send(packet.ContainerOpenPacket_BlockInv(v.window, k.window, netPos(at)))
		if k.station == stationEnchanting {
			p.Send(packet.PlayerEnchantOptionsPacket_Create([]*types.EnchantOption{}))
			t.OnChange(func(slot int, _ item.Stack) {
				if slot == 0 {
					p.offerEnchantments(t)
				}
			})
		}
	})
	return true
}

// forgetTable ends working at a table. What lies on it goes back to the player.
func (v *inventoryView) forgetTable() {
	t := v.table
	if t == nil {
		return
	}
	v.table = nil
	v.untrack(t.view)
	items := t.Items()
	t.Clear()
	for _, s := range items {
		if !s.Empty() {
			v.p.Give(s)
		}
	}
	emit(v.p, &InventoryCloseEvent{Player: v.p, World: t.w, Pos: t.pos, Inventory: t.Inventory})
}

// station is where the player is making things.
func (p *Player) station() string {
	if t := p.view.table; t != nil && p.view.windowOpen {
		return t.station
	}
	return ""
}

// ---- making things

// making is what a request makes, of what, and what comes with it.
type making struct {
	station string
	recipe  *item.Recipe
	times   int
	output  []item.Stack
	given   []bool       // which of the output the player has placed already
	first   bool         // the client may take the first of several things without asking for it, and leave some of them
	current int64        // the number of the thing in the player's hand
	used    []item.Stack // what the request took for it
	right   func(used []item.Stack) error
	paid    func() // takes levels, makes a sound, ... when it's done
}

func (t *transaction) make(m *making) error {
	if t.making != nil {
		return errors.New("two things at once")
	}
	m.given = make([]bool, len(m.output))
	t.making = m
	if len(m.output) == 1 || m.first {
		return t.pick(0)
	}
	return nil
}

// pick puts one of the things that are made into the player's hand.
func (t *transaction) pick(i int64) error {
	m := t.making
	if m != nil && t.created != nil && i == m.current {
		return nil // it was picked already
	}
	if m == nil || i < 0 || i >= int64(len(m.output)) || m.given[i] {
		what := "nothing"
		if m != nil {
			what = fmt.Sprint(m.output)
		}
		return fmt.Errorf("asked for number %d, but made %s", i, what)
	}
	t.putBack()
	if t.created != nil && t.left > 0 {
		return errors.New("the last thing wasn't put away")
	}
	m.given[i], m.current = true, i
	t.created, t.left = &m.output[i], m.output[i].Count
	return nil
}

// putBack lays the thing in the hand down again if nothing was taken of it, so that another one can come first.
func (t *transaction) putBack() {
	if m := t.making; m.first && len(m.output) > 1 && t.created == &m.output[m.current] && t.left == t.created.Count {
		m.given[m.current] = false
		t.created, t.left = nil, 0
	}
}

// finish checks at the end of a request that everything was used up and put away.
func (t *transaction) finish() error {
	m := t.making
	if m == nil {
		return nil
	}
	if slices.Contains(m.given[:m.current], true) || slices.Contains(m.given[m.current+1:], true) {
		t.putBack() // the player gets it below
	}
	if t.left > 0 {
		return fmt.Errorf("%d of %s weren't put anywhere", t.left, t.created.Name)
	}
	for i, s := range m.output { // such as the empty bottles of a honey block
		if !m.given[i] {
			t.extra = append(t.extra, s)
		}
	}
	return m.right(m.used)
}

func (t *transaction) craft(id, times int64) error {
	if t.p.station() == stationEnchanting {
		return t.enchant(id)
	}
	r, ok := t.p.s.recipeBook().forProtocol(t.p.Protocol()).byID[id]
	if !ok {
		return fmt.Errorf("there is no recipe %d", id)
	}
	if times < 1 || times > 256 {
		return fmt.Errorf("can't make it %d times", times)
	}
	if r == nil || r.Station == item.CraftingTable && !r.KeepsData && fireworks(r) {
		return t.special(int(times))
	}
	if t.p.station() != r.Station && !(r.Station == item.CraftingTable && r.FitsInHand() && t.p.station() == "") {
		return fmt.Errorf("a recipe for %s at %q", r.Station, t.p.station())
	}
	if r.Station == item.SmithingTable {
		return t.smith(r, times)
	}
	m := &making{station: r.Station, recipe: r, times: int(times)}
	for _, s := range r.Output {
		m.output = append(m.output, s.WithCount(s.Count*int(times)))
	}
	var keep item.Stack
	if r.KeepsData {
		in, err := t.ingredients(int(times))
		if err != nil {
			return err
		}
		for _, s := range in {
			if r.Input[0].Matches(s.Stack) {
				if times != 1 || s.Count != 1 {
					return errors.New("one at a time")
				}
				m.output[0].NBT, keep = s.NBT, s.Stack
			}
		}
	}
	m.right = func(used []item.Stack) error {
		if !r.Uses(used, int(times)) {
			return fmt.Errorf("%v isn't what %d times %s takes", used, times, r.Output[0].Name)
		}
		if r.KeepsData && !slices.ContainsFunc(used, keep.SameType) { // another one was put in its place meanwhile
			return fmt.Errorf("%s has the data of something that wasn't used", r.Output[0].Name)
		}
		return nil
	}
	if r.Station == item.Stonecutter {
		m.paid = t.sound(types.LevelSoundEvent_UI_STONECUTTER_TAKE_RESULT)
	}
	return t.make(m)
}

func (t *transaction) sound(name string) func() {
	at := t.p.view.table
	return func() { at.w.Sound(at.pos, name) }
}

// exactly checks that the items used are the wanted ones, in any order.
func exactly(want ...item.Stack) func([]item.Stack) error {
	return func(used []item.Stack) error {
		left := slices.Clone(want)
		for _, u := range used {
			for i := range left {
				if n := min(u.Count, left[i].Count); n > 0 && left[i].SameType(u) {
					u.Count -= n
					left[i].Count -= n
				}
			}
			if u.Count > 0 {
				return fmt.Errorf("%v used too much", u)
			}
		}
		for _, s := range left {
			if s.Count > 0 {
				return fmt.Errorf("%v not used", s)
			}
		}
		return nil
	}
}

// at is what lies in a slot of the table, without what the request took already.
func (t *transaction) at(slot int) item.Stack { return t.change(t.p.view.table.Inventory, slot).After }

func (t *transaction) smith(r *item.Recipe, times int64) error {
	if times != 1 {
		return errors.New("a smithing table makes one at a time")
	}
	in := [3]item.Stack{t.at(0).WithCount(1), t.at(1).WithCount(1), t.at(2).WithCount(1)}
	for i, s := range in {
		if s.Name == "" || !r.Input[i].Matches(s) {
			return fmt.Errorf("%s doesn't belong there", s.Name)
		}
	}
	out := in[1]
	if len(r.Output) > 0 { // it stays the same item, with its name, its enchantments and its scratches
		out.Name = r.Output[0].Name
	} else {
		pattern, material := trimPattern(in[0]), trimMaterial(in[2])
		if pattern == "" || material == "" {
			return errors.New("no such trim")
		}
		out = out.WithTag("Trim", nbt.NewCompound().SetString("Material", material).SetString("Pattern", pattern))
		if out.SameType(in[1]) {
			return errors.New("it has that trim already")
		}
	}
	return t.make(&making{station: r.Station, recipe: r, times: 1, output: []item.Stack{out}, right: exactly(in[:]...), paid: t.sound(types.LevelSoundEvent_SMITHING_TABLE_USE)})
}

// ---- the enchanting table

// shelves counts the bookshelves around a table that nothing stands in front of.
func (w *World) shelves(p world.BlockPos) (n int) {
	for x := int32(-2); x <= 2; x++ {
		for z := int32(-2); z <= 2; z++ {
			if max(x, -x) != 2 && max(z, -z) != 2 {
				continue
			}
			nx, nz := min(max(x, -1), 1), min(max(z, -1), 1)
			if w.Block(p.Add(nx, 0, nz)) != block.Air() || w.Block(p.Add(nx, 1, nz)) != block.Air() {
				continue
			}
			for y := range int32(2) {
				if w.Block(p.Add(x, y, z)).Name() == "minecraft:bookshelf" {
					n++
				}
			}
		}
	}
	return min(n, 15)
}

func (p *Player) offerEnchantments(t *openTable) {
	options := item.EnchantOptions(t.Item(0), p.enchantSeed, t.w.shelves(t.pos))
	options = emit(p, &PlayerEnchantOptionsEvent{Player: p, World: t.w, Pos: t.pos, Item: t.Item(0), Options: options}).Options
	t.offers, t.offered = map[int64]enchantOffer{}, t.Item(0)
	list := []*types.EnchantOption{}
	last := int64(item.ForProtocol(int32(p.Protocol())).LastEnchantment())
	for i, o := range options[:min(len(options), 3)] {
		p.view.nextOffer++
		t.offers[p.view.nextOffer] = enchantOffer{o, i + 1}
		var es []*types.Enchant
		for _, e := range o.Enchantments {
			if int64(e.ID) <= last {
				es = append(es, types.NewEnchant(int64(e.ID), int64(e.Level)))
			}
		}
		list = append(list, types.NewEnchantOption(int64(o.Level), 0, es, nil, nil, o.Name, p.view.nextOffer))
	}
	p.Send(packet.PlayerEnchantOptionsPacket_Create(list))
}

var lapis = item.Ingredient{Name: "minecraft:lapis_lazuli"}

func (t *transaction) enchant(id int64) error {
	p, table := t.p, t.p.view.table
	o, ok := table.offers[id]
	in := t.at(0)
	if !ok || in.Empty() {
		return fmt.Errorf("the table doesn't offer %d", id)
	}
	if !in.SameType(table.offered) { // another one was put in its place in this request
		return fmt.Errorf("the offer is for %s", table.offered.Name)
	}
	in.Count = 1
	free := p.mode == Creative
	if !free && p.level < max(o.Level, o.cost) {
		return fmt.Errorf("it needs level %d", max(o.Level, o.cost))
	}
	return t.make(&making{station: stationEnchanting, times: 1, output: []item.Stack{in.Enchant(o.Enchantments...)},
		right: func(used []item.Stack) error {
			spent := 0
			var rest []item.Stack
			for _, s := range used {
				if lapis.Matches(s) {
					spent += s.Count
				} else {
					rest = append(rest, s)
				}
			}
			if !free && spent != o.cost {
				return fmt.Errorf("%d lapis lazuli instead of %d", spent, o.cost)
			}
			return exactly(in)(rest)
		},
		paid: func() {
			if !free {
				p.SetLevel(max(0, p.level-o.cost))
			}
			p.enchantSeed = int32(rand.Uint32())
			table.w.Sound(table.pos, types.LevelSoundEvent_BLOCK_ENCHANTING_TABLE_USE)
		}})
}

// ---- the anvil

const (
	mostLevels  = 39 // that an anvil takes
	longestName = 50
)

func (t *transaction) anvil(name *string) error {
	p, table := t.p, t.p.view.table
	if p.station() != stationAnvil {
		return errors.New("not at an anvil")
	}
	in, with := t.at(0), t.at(1)
	want := in.CustomName()
	if name != nil {
		want = *name
	}
	if want != in.CustomName() && len([]rune(want)) > longestName {
		return errors.New("the name is too long")
	}
	c, ok := in.Combine(with, want)
	if !ok {
		return errors.New("an anvil can't do anything with that")
	}
	if with.Empty() {
		c.Cost = min(c.Cost, mostLevels) // a new name is always possible
	}
	e := emit(p, &PlayerUseAnvilEvent{Player: p, World: table.w, Pos: table.pos, Item: in, Material: with.WithCount(c.Used), Result: c.Item, Cost: c.Cost})
	if e.Cancelled() {
		return errCancelled
	}
	if e.Result.Empty() {
		return errors.New("the anvil makes nothing")
	}
	free := p.mode == Creative
	if !free && (e.Cost > mostLevels || e.Cost > p.level) {
		return fmt.Errorf("it costs %d levels", e.Cost)
	}
	return t.make(&making{station: stationAnvil, times: 1, output: []item.Stack{e.Result}, right: exactly(in, with.WithCount(c.Used)),
		paid: func() {
			if !free {
				p.SetLevel(max(0, p.level-e.Cost))
			}
			table.w.useAnvil(table.pos, !free && rand.Float64() < 0.12)
		}})
}

// useAnvil makes the sound of an anvil, and wears it off.
func (w *World) useAnvil(at world.BlockPos, wear bool) {
	id := w.Block(at)
	next, ok := map[string]string{"minecraft:anvil": "chipped_anvil", "minecraft:chipped_anvil": "damaged_anvil", "minecraft:damaged_anvil": "air"}[id.Name()]
	sound := types.LevelEvent_SOUND_ANVIL_USE
	if wear && ok {
		if next == "air" {
			sound = types.LevelEvent_SOUND_ANVIL_BREAK
			w.SetBlock(at, block.Air())
			w.Update(at)
		} else if t, ok := block.Lookup(next); ok {
			w.change(at, t.States[0].With("minecraft:cardinal_direction", id.Property("minecraft:cardinal_direction")))
		}
	}
	w.s.send(w.watching(at), packet.LevelEventPacket_Create(sound, 0, new(middle(at))))
}

// ---- the grindstone and the loom

func (t *transaction) grind() error {
	p, table := t.p, t.p.view.table
	if p.station() != stationGrindstone {
		return errors.New("not at a grindstone")
	}
	a, b := t.at(0), t.at(1)
	if a.Empty() {
		a, b = b, a
	}
	if a.Empty() {
		return errors.New("there's nothing on the grindstone")
	}
	out, worth := a.Disenchant()
	if b.Empty() {
		if out.SameType(a) {
			return errors.New("there's nothing to take off")
		}
	} else {
		if a.Name != b.Name || a.Durability() == 0 || a.Count != 1 || b.Count != 1 {
			return errors.New("those don't go together")
		}
		_, more := b.Disenchant()
		worth += more
		most := a.Durability()
		out = out.WithDamage(max(0, most-(most-a.Damage())-(most-b.Damage())-most*5/100))
	}
	worth *= a.Count
	return t.make(&making{station: stationGrindstone, times: 1, output: []item.Stack{out}, right: exactly(a, b), paid: func() {
		table.w.Sound(table.pos, types.LevelSoundEvent_BLOCK_GRINDSTONE_USE)
		if half := (worth + 1) / 2; half > 0 {
			table.w.DropXP(p.loc.Pos, half+rand.IntN(half))
		}
	}})
}

// dyes are the colours in the order banners have them.
var dyes = []string{"black", "red", "green", "brown", "blue", "purple", "cyan", "light_gray", "gray", "pink", "lime", "yellow", "light_blue", "magenta", "orange", "white"}

// bannerPatterns are those of the loom. Some need an item.
var bannerPatterns = map[string]string{"cre": "creeper", "sku": "skull", "flo": "flower", "moj": "mojang", "bri": "field_masoned", "cbo": "bordure_indented",
	"pig": "piglin", "glb": "globe", "flw": "flow", "gus": "guster"}

func init() {
	for _, p := range strings.Fields("bo mc cr lud rd ld rud gra gru hh hhb vh vhr mr ss bl br tl tr sc bs cs dls drs ls ms rs ts bt tt bts tts") {
		bannerPatterns[p] = ""
	}
}

func (t *transaction) weave(pattern string, times int64) error {
	if t.p.station() != stationLoom {
		return errors.New("not at a loom")
	}
	banner, dye, drawing := t.at(0), t.at(1), t.at(2)
	color := slices.Index(dyes, strings.TrimSuffix(dye.Vanilla(), "_dye"))
	need, ok := bannerPatterns[pattern]
	layers := banner.NBT.GetListTag("Patterns")
	switch {
	case times < 1 || times > 64:
		return fmt.Errorf("can't make it %d times", times)
	case banner.Name != "minecraft:banner" || banner.NBT.GetInt("Type") != 0 || color < 0 || dye.Empty():
		return errors.New("a loom takes a banner and a dye")
	case !ok || need != "" && drawing.Name != "minecraft:"+need+"_banner_pattern":
		return fmt.Errorf("no pattern %q", pattern)
	case layers.Len() >= 6:
		return errors.New("the banner is full")
	}
	l := nbt.NewList()
	if layers != nil {
		l = layers.Clone()
	}
	l.Append(nbt.NewCompound().SetInt("Color", int64(color)).SetString("Pattern", pattern))
	return t.make(&making{station: stationLoom, times: int(times), output: []item.Stack{banner.WithCount(int(times)).WithTag("Patterns", l)},
		right: exactly(banner.WithCount(int(times)), dye.WithCount(int(times)))})
}
