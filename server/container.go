package server

import (
	"slices"
	"strings"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// boxKind is a kind of block that holds items.
type boxKind struct {
	tile   string
	size   int
	window int64
}

// boxOf tells how much fits in a block. ok is false for blocks that can't be opened.
func boxOf(id block.ID) (k boxKind, ok bool) {
	n := id.Vanilla()
	switch {
	case n == "ender_chest":
		return boxKind{"EnderChest", 27, types.WindowTypes_CONTAINER}, true
	case strings.HasSuffix(n, "chest"):
		return boxKind{"Chest", 27, types.WindowTypes_CONTAINER}, true
	case n == "barrel":
		return boxKind{"Barrel", 27, types.WindowTypes_CONTAINER}, true
	case strings.HasSuffix(n, "shulker_box"):
		return boxKind{"ShulkerBox", 27, types.WindowTypes_CONTAINER}, true
	case n == "furnace", n == "lit_furnace":
		return boxKind{"Furnace", 3, types.WindowTypes_FURNACE}, true
	case n == "blast_furnace", n == "lit_blast_furnace":
		return boxKind{"BlastFurnace", 3, types.WindowTypes_BLAST_FURNACE}, true
	case n == "smoker", n == "lit_smoker":
		return boxKind{"Smoker", 3, types.WindowTypes_SMOKER}, true
	case n == "brewing_stand":
		return boxKind{"BrewingStand", 5, types.WindowTypes_BREWING_STAND}, true
	case n == "hopper":
		return boxKind{"Hopper", 5, types.WindowTypes_HOPPER}, true
	case n == "dispenser":
		return boxKind{"Dispenser", 9, types.WindowTypes_DISPENSER}, true
	case n == "dropper":
		return boxKind{"Dropper", 9, types.WindowTypes_DROPPER}, true
	}
	return k, false
}

func isShulker(name string) bool {
	return strings.HasSuffix(name, "shulker_box") && (strings.HasPrefix(name, "minecraft:") || !strings.Contains(name, ":"))
}

// blockInventory is what is in a block of a loaded chunk.
type blockInventory struct {
	*Inventory
	w       *World
	pos     world.BlockPos
	col     *column
	viewers map[*Player]struct{}
	unknown map[int]*nbt.Compound // items this server doesn't know, to be saved as they were
	machine machine               // what a furnace or a brewing stand does with it, or nil
	dirty   bool
	closed  bool
}

// box finds the inventory of a block, or nil if it has none.
func (w *World) box(p world.BlockPos) *blockInventory {
	k, ok := boxOf(w.Block(p))
	if !ok || k.tile == "EnderChest" {
		return nil
	}
	c := w.column(p.Chunk())
	if b := c.boxes[p]; b != nil {
		return b
	}
	t := c.Tiles[p]
	if t == nil {
		t = nbt.NewCompound().SetString("id", k.tile)
		w.putTile(p, t)
	}
	b := &blockInventory{Inventory: NewInventory(k.size), w: w, pos: p, col: c, viewers: map[*Player]struct{}{}, unknown: map[int]*nbt.Compound{}}
	if l := t.GetListTag("Items"); l != nil {
		for _, v := range l.Values {
			tag, ok := v.(*nbt.Compound)
			if !ok {
				continue
			}
			s, slot, err := item.Load(tag)
			switch {
			case slot < 0 || slot >= k.size:
			case err != nil:
				b.unknown[slot] = tag
			default:
				b.SetItem(slot, s)
			}
		}
	}
	if isShulker(w.Block(p).Name()) {
		b.accepts = func(_ int, s item.Stack) bool { return !isShulker(s.Name) }
	}
	b.OnChange(func(slot int, before item.Stack) {
		b.dirty, c.OtherChanged = true, true
		w.noteMove(nil, c, before, b.Item(slot))
	})
	if b.machine = newMachine(k.tile, t); b.machine != nil {
		b.accepts = b.machine.accepts
		b.OnChange(func(int, item.Stack) { w.machines[p] = struct{}{} })
	}
	if len(b.unknown) > 0 { // nothing may take the place of what comes back with its plugin
		also := b.accepts
		b.accepts = func(slot int, s item.Stack) bool { return b.unknown[slot] == nil && (also == nil || also(slot, s)) }
	}
	c.boxes[p] = b
	return b
}

// Container is what is in a chest, barrel, shulker box, hopper, dispenser or dropper; of a big chest only this half.
// A furnace has the slots 0 (what is smelted), 1 (fuel) and 2 (the result); a brewing stand 0 (the ingredient),
// 1 to 3 (the bottles) and 4 (blaze powder).
// It's nil for other blocks.
func (w *World) Container(p world.BlockPos) *Inventory {
	if b := w.box(p); b != nil {
		return b.Inventory
	}
	return nil
}

// store writes the items into the data of the block.
func (b *blockInventory) store() {
	if !b.dirty || b.closed {
		return
	}
	b.dirty = false
	l := nbt.NewList()
	for slot, s := range b.slots {
		if !s.Empty() {
			l.Append(s.Save(slot))
		} else if u := b.unknown[slot]; u != nil {
			l.Append(u.Clone())
		}
	}
	if t := b.col.Tiles[b.pos]; t != nil {
		t = t.Clone()
		if l.Len() == 0 {
			t.Remove("Items")
		} else {
			t.SetTag("Items", l)
		}
		if b.machine != nil {
			b.machine.save(t)
		}
		b.col.Tiles[b.pos] = t
	}
}

// closeBox shuts the inventory of a block that is about to disappear.
func (w *World) closeBox(c *column, p world.BlockPos) {
	b := c.boxes[p]
	if b == nil {
		return
	}
	b.store()
	b.closed = true
	delete(c.boxes, p)
	for _, v := range playersOf(b.viewers) {
		v.view.close()
	}
}

func playersOf(m map[*Player]struct{}) []*Player {
	out := make([]*Player, 0, len(m))
	for p := range m {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b *Player) int { return int(a.id - b.id) })
	return out
}

// look counts who looks into the block, and opens its lid for the first one.
func (b *blockInventory) look(p *Player, on bool) {
	before := len(b.viewers)
	if on {
		b.viewers[p] = struct{}{}
	} else {
		delete(b.viewers, p)
	}
	if now := len(b.viewers); !b.closed && (before == 0) != (now == 0) {
		b.w.lid(b.pos, now > 0)
	}
}

// lid shows a chest opening or closing.
func (w *World) lid(p world.BlockPos, open bool) {
	id := w.Block(p)
	n := id.Name()
	sound := func(on, off string) {
		if !open {
			on = off
		}
		w.Sound(p, on)
	}
	switch {
	case n == "minecraft:barrel":
		w.change(p, id.WithBit("open_bit", open))
		sound(types.LevelSoundEvent_BLOCK_BARREL_OPEN, types.LevelSoundEvent_BLOCK_BARREL_CLOSE)
		return
	case isShulker(n):
		sound(types.LevelSoundEvent_SHULKERBOX_OPEN, types.LevelSoundEvent_SHULKERBOX_CLOSED)
	case n == "minecraft:ender_chest":
		sound(types.LevelSoundEvent_ENDERCHEST_OPEN, types.LevelSoundEvent_ENDERCHEST_CLOSED)
	case strings.HasSuffix(n, "chest"):
		sound(types.LevelSoundEvent_CHEST_OPEN, types.LevelSoundEvent_CHEST_CLOSED)
	default:
		return
	}
	state := int64(0)
	if open {
		state = 1
	}
	w.s.send(w.watching(p), packet.BlockEventPacket_Create(netPos(p), 1, state))
}

// partner is the other half of a big chest.
func (w *World) partner(p world.BlockPos) (world.BlockPos, bool) {
	c := w.chunks[p.Chunk()]
	if c == nil {
		return p, false
	}
	t := c.Tiles[p]
	if !t.Has("pairx") || !t.Has("pairz") {
		return p, false
	}
	o := world.BlockPos{X: int32(t.GetInt("pairx")), Y: p.Y, Z: int32(t.GetInt("pairz"))}
	if dx, dz := o.X-p.X, o.Z-p.Z; dx*dx+dz*dz != 1 {
		return p, false
	}
	oc := w.chunks[o.Chunk()]
	if oc == nil || w.loaded(p) != w.loaded(o) { // the same chest, turned the same way
		return p, false
	}
	ot := oc.Tiles[o]
	if !ot.Has("pairx") || !ot.Has("pairz") {
		return p, false
	}
	return o, ot.GetInt("pairx") == int64(p.X) && ot.GetInt("pairz") == int64(p.Z)
}

// pair makes a new chest one with the chest beside it.
func (w *World) pair(p world.BlockPos) {
	id := w.Block(p)
	f, ok := id.Facing()
	if k, box := boxOf(id); !ok || !box || k.tile != "Chest" {
		return
	}
	for _, s := range [2]block.Face{f.Left(), f.Right()} {
		o := side(p, s)
		if w.loaded(o) != id {
			continue
		}
		if _, taken := w.partner(o); taken {
			continue
		}
		link := func(a, b world.BlockPos) {
			t := w.Tile(a)
			if t == nil {
				t = nbt.NewCompound().SetString("id", "Chest")
			}
			w.putTile(a, t.SetInt("pairx", int64(b.X)).SetInt("pairz", int64(b.Z)))
		}
		link(p, o)
		link(o, p)
		return
	}
}

// openBlock shows the player what is in a block. done is false if the block can't be opened at all.
func (p *Player) openBlock(at world.BlockPos, id block.ID) (done bool) {
	k, ok := boxOf(id)
	if !ok {
		return false
	}
	w := p.loc.World
	covered := func(at world.BlockPos) bool {
		above := w.Block(side(at, block.Up))
		return !above.Transparent()
	}
	chest := strings.HasSuffix(id.Vanilla(), "chest")
	if chest && covered(at) {
		return true
	}
	if k.tile == "EnderChest" {
		b := &blockInventory{Inventory: p.enderChest, w: w, pos: at, viewers: map[*Player]struct{}{}}
		if !emit(p, &InventoryOpenEvent{Player: p, World: w, Pos: at, Inventory: p.enderChest}).Cancelled() {
			p.view.openBlock(k.window, at, []*blockInventory{b})
		}
		return true
	}
	first := w.box(at)
	if first == nil {
		return true
	}
	t := w.Tile(at)
	if lock := t.GetString("Lock"); lock != "" && lock != p.HeldItem().CustomName() {
		return true
	}
	if isShulker(id.Name()) {
		if f := block.Face(t.GetByte("facing", 1)); f.Valid() {
			if front := w.Block(side(at, f)); front.Solid() && front != block.Air() {
				return true
			}
		}
	}
	parts := []*blockInventory{first}
	if o, ok := w.partner(at); ok && chest {
		if covered(o) {
			return true
		}
		if other := w.box(o); other != nil {
			// Keep the stored order of the two halves.
			if int64(o.X)+int64(o.Z)<<15 > int64(at.X)+int64(at.Z)<<15 {
				parts = []*blockInventory{other, first}
			} else {
				parts = append(parts, other)
			}
		}
	}
	if !emit(p, &InventoryOpenEvent{Player: p, World: w, Pos: parts[0].pos, Inventory: parts[0].Inventory}).Cancelled() {
		p.view.openBlock(k.window, at, parts)
	}
	return true
}

// CloseWindow closes the window that the player has open.
func (p *Player) CloseWindow() { p.view.close() }

// contents takes out everything that is in a block, for when it's broken.
func (w *World) contents(p world.BlockPos, id block.ID) (out []item.Stack) {
	if isShulker(id.Name()) {
		return nil // it takes them along
	}
	if b := w.box(p); b != nil {
		for i, s := range b.Items() {
			if !s.Empty() {
				out = append(out, s)
				b.SetItem(i, item.Stack{})
			}
		}
		for i, tag := range b.unknown {
			w.leaveUnknown(p, tag)
			delete(b.unknown, i)
			b.dirty = true
		}
		if f, ok := b.machine.(*furnace); ok {
			w.DropXP(middle(p), f.xp)
			f.xp = 0
		}
		return out
	}
	t := w.Tile(p)
	load := func(tag *nbt.Compound) {
		if tag.Len() > 0 {
			if s, _, err := item.Load(tag); err != nil {
				w.leaveUnknown(p, tag)
			} else if !s.Empty() {
				out = append(out, s)
			}
		}
	}
	if l := t.GetListTag("Items"); l != nil { // furnaces, brewing stands, ...
		for _, v := range l.Values {
			if tag, ok := v.(*nbt.Compound); ok {
				load(tag)
			}
		}
	}
	for _, name := range []string{"Item", "Item1", "Item2", "Item3", "Item4", "RecordItem", "book"} {
		load(t.GetCompoundTag(name))
	}
	if plant := t.GetCompoundTag("PlantBlock"); plant.Len() > 0 {
		if b, err := block.FromNBT(plant); err == nil {
			if s := item.PickBlock(b, 1); !s.Empty() {
				out = append(out, s)
			}
		}
	}
	return out
}

// drops is what a block itself leaves, with the colour and the name it had.
func (w *World) drops(p world.BlockPos, id block.ID, tool item.Stack) []item.Stack {
	out := item.Drops(id, tool)
	t := w.Tile(p)
	if t == nil {
		return out
	}
	for i := range out {
		if !out[i].Empty() && out[i].Name == item.PickBlock(id, 1).Name {
			out[i] = keepTile(out[i], t)
		}
	}
	return out
}

// keepTile gives an item what its block had: the colour of a bed, the pattern of a banner, the contents of a shulker box.
func keepTile(s item.Stack, t *nbt.Compound) item.Stack {
	n := s.Vanilla()
	switch {
	case n == "bed":
		s.Meta = int(t.GetByte("color"))
	case n == "banner":
		s.Meta = int(t.GetInt("Base"))
		if p := t.GetListTag("Patterns"); p != nil && p.Len() > 0 {
			s = s.WithTag("Patterns", p.Clone())
		}
		if k := t.GetInt("Type"); k != 0 {
			s = s.WithTag("Type", nbt.Int(k))
		}
	case n == "decorated_pot":
		if l := t.GetListTag("sherds"); l != nil && l.Len() == 4 {
			s = s.WithTag("sherds", l.Clone())
		}
	case isShulker(n):
		if l := t.GetListTag("Items"); l != nil && l.Len() > 0 {
			s = s.WithTag("Items", l.Clone())
		}
	}
	if _, box := boxOf(s.Block); box && s.IsBlock || n == "hopper" {
		if name := t.GetString("CustomName"); name != "" {
			s = s.WithCustomName(name)
		}
	}
	return s
}

// leaveUnknown lets an item that this server doesn't know lie where its block was. Nobody sees it, but it's saved with the chunk, and it's
// there again when the chunk is loaded by a server that knows it, for example because the plugin it belongs to is back.
func (w *World) leaveUnknown(p world.BlockPos, tag *nbt.Compound) {
	c, at := w.column(p.Chunk()), middle(p)
	t := tag.Clone()
	t.Remove("Slot")
	c.Entities = append(c.Entities, nbt.NewCompound().SetString("identifier", "minecraft:item").SetTag("Item", t).
		SetTag("Pos", nbt.NewList(nbt.Float(at.X), nbt.Float(at.Y), nbt.Float(at.Z))).
		SetTag("Motion", nbt.NewList(nbt.Float(0), nbt.Float(0), nbt.Float(0))).SetShort("Age", neverAge).SetShort("PickupDelay", 10))
	c.OtherChanged = true
}
