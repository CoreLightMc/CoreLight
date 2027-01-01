package server

import (
	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// machine is a block that works by itself while someone is near: a furnace or a brewing stand.
type machine interface {
	// tick does a twentieth of a second of work. busy is false if it has nothing to do until its items change.
	tick(b *blockInventory) (busy bool)
	// numbers are what its window shows as bars, by property.
	numbers() [3]int64
	save(t *nbt.Compound)
	accepts(slot int, s item.Stack) bool
}

func newMachine(tile string, t *nbt.Compound) machine {
	short := func(names ...string) int {
		for _, n := range names {
			if t.Has(n) {
				return int(min(max(t.GetShort(n), 0), 32767))
			}
		}
		return 0
	}
	switch tile {
	case "Furnace", "BlastFurnace", "Smoker":
		f := &furnace{station: item.Furnace, need: 200, left: short("BurnTime"), cook: short("CookTime"), max: short("MaxTime", "BurnDuration"), xp: int(min(max(t.GetInt("StoredXPInt"), 0), 100_000))}
		switch tile {
		case "BlastFurnace":
			f.station, f.need = item.BlastFurnace, 100
		case "Smoker":
			f.station, f.need = item.Smoker, 100
		}
		if f.max == 0 {
			f.max = f.left
		}
		return f
	case "BrewingStand":
		return &brewing{time: short("CookTime", "BrewTime"), fuel: short("FuelAmount", "Fuel"), max: short("FuelTotal")}
	}
	return nil
}

func isMachine(tile string) bool {
	switch tile {
	case "Furnace", "BlastFurnace", "Smoker", "BrewingStand":
		return true
	}
	return false
}

// wake looks for furnaces in a chunk that was loaded, which go on with their work.
func (w *World) wake(c *column) {
	for p, t := range c.Tiles {
		if isMachine(t.GetString("id")) && (t.GetListTag("Items").Len() > 0 || t.GetShort("BurnTime") > 0) {
			w.machines[p] = struct{}{}
		}
		switch t.GetString("id") {
		case "Campfire":
			w.Schedule(p, 10)
		case "DaylightDetector", "Beacon":
			w.Schedule(p, 20)
		}
	}
}

func (w *World) tickMachines() {
	for p := range w.machines {
		c := w.chunks[p.Chunk()]
		if c == nil {
			delete(w.machines, p)
			continue
		}
		if len(c.viewers) == 0 {
			continue // or else the chunk would never be done with saving
		}
		busy := false
		w.s.protect("a furnace", func() {
			if b := w.box(p); b != nil && b.machine != nil {
				before := b.machine.numbers()
				busy = b.machine.tick(b)
				if now := b.machine.numbers(); now != before {
					b.dirty, c.OtherChanged = true, true
					for _, v := range playersOf(b.viewers) {
						b.show(v, before)
					}
				}
			}
		})
		if !busy {
			delete(w.machines, p)
		}
	}
}

// show sends the bars of a furnace's window, as far as they have changed.
func (b *blockInventory) show(p *Player, before [3]int64) {
	for i, n := range b.machine.numbers() {
		if n != before[i] {
			p.Send(packet.ContainerSetDataPacket_Create(p.view.window, int64(i), n))
		}
	}
}

// ---- furnaces

const (
	slotSmelting = iota
	slotFuel
	slotSmelted
)

type furnace struct {
	station         string
	need            int // how long one item takes
	left, cook, max int // of the fuel, of the item, and how long the fuel burns in all
	xp              int // for who takes out what was smelted

	// what is smelted into what, as far as it's known
	book   *recipeBook
	name   string
	meta   int
	recipe *item.Recipe
}

func (f *furnace) numbers() [3]int64 { return [3]int64{int64(f.cook), int64(f.left), int64(f.max)} }

func (f *furnace) save(t *nbt.Compound) {
	t.SetShort("BurnTime", int64(f.left)).SetShort("CookTime", int64(f.cook)).SetShort("MaxTime", int64(f.max)).SetInt("StoredXPInt", int64(f.xp))
}

func (f *furnace) accepts(slot int, s item.Stack) bool {
	return slot == slotSmelting || slot == slotFuel && (s.FuelTime() > 0 || s.Name == "minecraft:bucket")
}

func (f *furnace) result(b *recipeBook, s item.Stack) *item.Recipe {
	if s.Empty() {
		return nil
	}
	if f.book != b || f.name != s.Name || f.meta != s.Meta {
		f.book, f.name, f.meta, f.recipe = b, s.Name, s.Meta, nil
		for _, r := range b.at[f.station] {
			if r.Input[0].Matches(s) {
				f.recipe = r // of two for the same item the later one counts, so that plugins can change them
			}
		}
	}
	return f.recipe
}

func (f *furnace) tick(b *blockInventory) bool {
	s := b.w.s
	raw, fuel, done := b.Item(slotSmelting), b.Item(slotFuel), b.Item(slotSmelted)
	r := f.result(s.recipeBook(), raw)
	fits := false
	if r != nil {
		out := r.Output[0]
		fits = done.Empty() || done.SameType(out) && done.Count+out.Count <= out.MaxCount()
	}
	if f.left <= 0 && fits && fuel.FuelTime() > 0 {
		e := emit(b.w, &FurnaceBurnEvent{World: b.w, Pos: b.pos, Fuel: fuel, Time: fuel.FuelTime()})
		if !e.Cancelled() && e.Time > 0 && b.Item(slotFuel).Equal(fuel) { // a plugin may have taken it
			f.left = min(e.Time, 32767)
			f.max = f.left
			b.SetItem(slotFuel, fuel.FuelResidue())
			b.w.light(b.pos, true)
		}
	}
	if f.left <= 0 {
		f.left, f.cook, f.max = 0, 0, 0
		b.w.light(b.pos, false)
		return false
	}
	f.left--
	if !fits {
		f.cook = 0
		return true
	}
	if f.cook++; f.cook >= f.need {
		f.cook = 0
		out := r.Output[0]
		if !done.Empty() {
			out = done.WithCount(done.Count + out.Count)
		}
		if e := emit(b.w, &FurnaceSmeltEvent{World: b.w, Pos: b.pos, Source: raw, Result: out}); !e.Cancelled() &&
			b.Item(slotSmelting).Equal(raw) && b.Item(slotSmelted).Equal(done) { // a plugin may have taken them
			b.SetItem(slotSmelted, e.Result)
			f.earn(r.Output[0])
			if raw.Name == "minecraft:wet_sponge" && b.Item(slotFuel).Name == "minecraft:bucket" {
				b.SetItem(slotFuel, item.Must("water_bucket", 1))
			}
			b.SetItem(slotSmelting, raw.WithCount(raw.Count-1))
		}
	}
	return true
}

var litNames = map[string]string{"minecraft:furnace": "lit_furnace", "minecraft:blast_furnace": "lit_blast_furnace", "minecraft:smoker": "lit_smoker"}
var unlitNames = map[string]string{"minecraft:lit_furnace": "furnace", "minecraft:lit_blast_furnace": "blast_furnace", "minecraft:lit_smoker": "smoker"}

// light shows a furnace burning, or not.
func (w *World) light(p world.BlockPos, on bool) {
	id := w.Block(p)
	names := unlitNames
	if on {
		names = litNames
	}
	t, ok := block.Lookup(names[id.Name()])
	if !ok {
		return
	}
	const facing = "minecraft:cardinal_direction"
	w.change(p, t.States[0].With(facing, id.Property(facing)))
	if on {
		w.Sound(p, types.LevelSoundEvent_BLOCK_FURNACE_LIT)
	}
}

// ---- brewing stands

const (
	slotIngredient = 0 // the bottles are 1 to 3
	slotPowder     = 4
	brewTime       = 400
	powderLasts    = 20
)

type brewing struct{ time, fuel, max int }

func (f *brewing) numbers() [3]int64 { return [3]int64{int64(f.time), int64(f.fuel), int64(f.max)} }

func (f *brewing) save(t *nbt.Compound) {
	t.SetShort("CookTime", int64(f.time)).SetShort("FuelAmount", int64(f.fuel)).SetShort("FuelTotal", int64(f.max))
}

func (f *brewing) accepts(slot int, s item.Stack) bool {
	switch slot {
	case slotIngredient:
		return true
	case slotPowder:
		return s.Name == "minecraft:blaze_powder"
	}
	switch s.Name {
	case "minecraft:potion", "minecraft:splash_potion", "minecraft:lingering_potion", "minecraft:glass_bottle":
		return s.Count == 1
	}
	return false
}

func brew(bottle, ingredient item.Stack) item.Stack {
	if bottle.Empty() || ingredient.Empty() {
		return item.Stack{}
	}
	for _, r := range item.BrewingRecipes() {
		if out := r.Brew(bottle, ingredient); !out.Empty() {
			return out
		}
	}
	return item.Stack{}
}

func (f *brewing) tick(b *blockInventory) bool {
	id := b.w.Block(b.pos)
	now := id
	for i, bit := range [3]string{"brewing_stand_slot_a_bit", "brewing_stand_slot_b_bit", "brewing_stand_slot_c_bit"} {
		now = now.WithBit(bit, !b.Item(i+1).Empty())
	}
	if now != id {
		b.w.change(b.pos, now)
	}
	with := b.Item(slotIngredient)
	var made [4]item.Stack
	any := false
	for i := 1; i <= 3; i++ {
		made[i] = brew(b.Item(i), with)
		any = any || !made[i].Empty()
	}
	if !any {
		f.time = 0
		return false
	}
	if f.fuel <= 0 {
		powder := b.Item(slotPowder)
		if powder.Name != "minecraft:blaze_powder" {
			f.time, f.fuel, f.max = 0, 0, 0
			return false
		}
		b.SetItem(slotPowder, powder.WithCount(powder.Count-1))
		f.fuel, f.max = powderLasts, powderLasts
	}
	if f.time <= 0 {
		f.time = brewTime
		f.fuel--
	}
	if f.time--; f.time > 0 {
		return true
	}
	for i := 1; i <= 3; i++ {
		if made[i].Empty() {
			continue
		}
		from := b.Item(i)
		e := emit(b.w, &BrewItemEvent{World: b.w, Pos: b.pos, Ingredient: with, Source: from, Result: made[i]})
		if !b.Item(slotIngredient).Equal(with) { // a plugin has taken it
			return true
		}
		if !e.Cancelled() && b.Item(i).Equal(from) {
			b.SetItem(i, e.Result)
		}
	}
	b.SetItem(slotIngredient, with.WithCount(with.Count-1))
	b.w.Sound(b.pos, types.LevelSoundEvent_POTION_BREWED)
	return true
}
