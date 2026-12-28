package server

import (
	"math"
	"strings"
	"time"

	"corelight/block"
	"corelight/item"
	"corelight/nbt"
	"corelight/protocol"
	"corelight/world"
)

func nbtText(t nbt.Tag) string { s, _ := t.(nbt.String); return string(s) }

// click is remembered because the client sends some twice.
type click struct {
	at   time.Time
	pos  world.BlockPos
	face int64
	feet Vec3
	hit  Vec3
}

func (p *Player) useItem(d *protocol.UseItemTransactionData) {
	p.clientSelects(d.HotbarSlot)
	switch d.ActionType {
	case protocol.UseItemTransactionData_ACTION_CLICK_AIR:
		if p.mode != Spectator {
			p.useHeld()
		}
	case protocol.UseItemTransactionData_ACTION_CLICK_BLOCK:
		p.clickBlock(d)
	case protocol.UseItemTransactionData_ACTION_BREAK_BLOCK:
		p.blockAction(protocol.PlayerAction_PREDICT_DESTROY_BLOCK, d.BlockPosition, d.Face)
	}
}

func (p *Player) clickBlock(d *protocol.UseItemTransactionData) {
	pos, ok := p.reach(d.BlockPosition)
	if d.Face < 0 || d.Face > 5 {
		return
	}
	face := block.Face(d.Face)
	w := p.loc.World
	if !ok {
		p.showAround(pos, face)
		return
	}
	var hit Vec3
	if h := d.ClickPosition; finite(h.X, h.Y, h.Z) {
		in := func(v float64) float64 { return math.Max(0, math.Min(1, v)) }
		hit = Vec3{X: in(h.X), Y: in(h.Y), Z: in(h.Z)}
	}
	now := click{time.Now(), pos, d.Face, p.loc.Pos, hit}
	last := p.lastClick
	p.lastClick = now
	if now.at.Sub(last.at) < 100*time.Millisecond && last.pos == pos && last.face == now.face && last.feet == now.feet && Distance(last.hit, hit) < 0.003 {
		return
	}
	id := w.Block(pos)
	if id == block.Air() {
		p.showAround(pos, face)
		return
	}
	if Call(p.s, &PlayerInteractEvent{Player: p, World: w, Pos: pos, Block: id, Face: int(face), Item: p.HeldItem()}).Cancelled() {
		p.showAround(pos, face)
		return
	}
	if id = w.Block(pos); p.closed.Load() || p.loc.World != w || id == block.Air() {
		return
	}
	if (!p.sneaking || p.HeldItem().Empty()) && p.useBlock(pos, id) {
		return
	}
	if p.mode == Adventure && !allowed(p.HeldItem(), "CanPlaceOn", id) {
		p.showAround(pos, face)
		return
	}
	if !p.pour(pos, id, face) && !p.fertilize(pos, id) && !p.light(pos, id, face) && !p.useCopper(pos, id) && !p.useOn(pos, id, face) && !p.hangPainting(pos, face) && !p.placeCrystal(pos, id) && !p.lightRocket(pos, face) && !p.spawnEgg(pos, face) {
		p.place(pos, face, hit)
	}
	p.showAround(pos, face)
}

// showAround sends the blocks near a click, because the client may think that something has changed there.
func (p *Player) showAround(pos world.BlockPos, face block.Face) {
	w := p.loc.World
	for _, at := range [2]world.BlockPos{pos, side(pos, face)} {
		if id := w.loaded(at); id != block.Missing && at.Y >= world.MinY && at.Y < world.MaxY {
			p.resend(at, id)
		}
		for f := block.Down; f <= block.East; f++ {
			if id := w.loaded(side(at, f)); id != block.Missing {
				p.sendBlock(side(at, f), id)
			}
		}
	}
}

// place puts down the block in the player's hand.
func (p *Player) place(clicked world.BlockPos, face block.Face, hit Vec3) bool {
	w, held := p.loc.World, p.HeldItem()
	id, ok := held.Places()
	if !ok {
		return false
	}
	c := block.Click{Face: face, X: hit.X, Y: hit.Y, Z: hit.Z, Yaw: p.loc.Yaw, Pitch: p.loc.Pitch, Sneak: p.sneaking, Inside: true}
	at := clicked
	if id.Fits(w.Block(at), c) {
		c.Face = block.Up
	} else {
		at, c.Inside = side(clicked, face), false
		if at.Y < world.MinY || at.Y >= world.MaxY || w.loaded(at) == block.Missing || !id.Fits(w.Block(at), c) {
			return false
		}
	}
	c.Eye = p.loc.Pos.Y + eyeHeight - float64(at.Y)
	c.Close = math.Abs(p.loc.Pos.X-float64(at.X)) < 2 && math.Abs(p.loc.Pos.Z-float64(at.Z)) < 2
	changes := id.Place(w.near(at), c)
	if len(changes) == 0 {
		return false
	}
	for _, ch := range changes {
		q := at.Add(ch.X, ch.Y, ch.Z)
		if q.Y < world.MinY || q.Y >= world.MaxY || w.loaded(q) == block.Missing || w.occupied(q, ch.Block) {
			return false
		}
	}
	e := Call(p.s, &BlockPlaceEvent{Player: p, World: w, Pos: at, Block: changes[0].Block, Item: held, Against: clicked})
	if e.Cancelled() || p.closed.Load() || p.loc.World != w || !p.HeldItem().Equal(held) {
		return false
	}
	if len(changes) == 1 {
		changes[0].Block = e.Block
	}
	var parts []world.BlockPos
	for _, ch := range changes {
		q := at.Add(ch.X, ch.Y, ch.Z)
		had := w.Tile(q)
		same := w.Block(q).Is(ch.Block)
		w.set(q, ch.Block)
		if t := p.newTile(ch.Block, held, c); t != nil {
			w.putTile(q, t)
		} else if same && had != nil {
			w.putTile(q, had)
		}
		parts = append(parts, q)
	}
	w.pair(at)
	w.Update(parts...)
	w.blockSound(at, protocol.LevelSoundEvent_PLACE, changes[0].Block)
	if p.mode != Creative {
		p.SetHeldItem(held.WithCount(held.Count - 1))
	}
	if strings.HasSuffix(changes[0].Block.Vanilla(), "sign") && w.Block(at).Is(changes[0].Block) {
		p.signEdit = &at
		p.Send(protocol.OpenSignPacket_Create(netPos(at), true))
	}
	return true
}

// occupied tells whether someone stands where a block should go.
func (w *World) occupied(pos world.BlockPos, id block.ID) bool {
	lo, hi, ok := id.Box()
	if !ok {
		return false
	}
	x, y, z := float64(pos.X), float64(pos.Y), float64(pos.Z)
	const slack = 0.01
	for _, p := range w.here() {
		if p.mode == Spectator || !p.joined.Load() || p.dead {
			continue
		}
		v, h := p.loc.Pos, 1.8
		switch {
		case p.swimming, p.gliding, p.crawling:
			h = 0.6
		case p.sneaking:
			h = 1.5
		}
		if v.X-0.3+slack < x+hi[0] && v.X+0.3-slack > x+lo[0] && v.Z-0.3+slack < z+hi[2] && v.Z+0.3-slack > z+lo[2] &&
			v.Y+slack < y+hi[1] && v.Y+h-slack > y+lo[1] {
			return true
		}
	}
	return false
}

var tileNames = map[string]string{
	"standing_banner": "Banner", "wall_banner": "Banner", "bed": "Bed", "campfire": "Campfire", "soul_campfire": "Campfire", "flower_pot": "FlowerPot", "frame": "ItemFrame",
	"glow_frame": "GlowItemFrame", "jukebox": "Jukebox", "lectern": "Lectern", "bell": "Bell", "enchanting_table": "EnchantTable", "beacon": "Beacon",
	"daylight_detector": "DaylightDetector", "noteblock": "Music", "cauldron": "Cauldron", "unpowered_comparator": "Comparator",
	"chiseled_bookshelf": "ChiseledBookshelf", "spore_blossom": "SporeBlossom", "decorated_pot": "DecoratedPot", "conduit": "Conduit",
}

var skulls = map[string]int64{"skeleton_skull": 0, "wither_skeleton_skull": 1, "zombie_head": 2, "player_head": 3, "creeper_head": 4, "dragon_head": 5, "piglin_head": 6}

// newTile makes the data of a block that is placed from an item, or nil if it needs none.
func (p *Player) newTile(id block.ID, s item.Stack, c block.Click) *nbt.Compound {
	n := id.Vanilla()
	t := nbt.NewCompound()
	k, box := boxOf(id)
	skull, isSkull := skulls[n]
	switch {
	case box:
		t.SetString("id", k.tile)
		if isShulker(n) {
			t.SetByte("facing", int64(c.Face))
			if l := s.NBT.GetListTag("Items"); l != nil {
				t.SetTag("Items", l.Clone())
			}
		}
	case strings.HasSuffix(n, "_hanging_sign"):
		t.SetString("id", "HangingSign")
	case strings.HasSuffix(n, "_sign"):
		t.SetString("id", "Sign")
	case isSkull:
		t.SetString("id", "Skull").SetByte("SkullType", skull)
		rot := math.Floor(c.Yaw*16/360 + 0.5)
		if f, _ := id.Facing(); f != block.Up {
			rot = 0
		}
		t.SetFloat("Rotation", float64(int(rot)&15)*22.5)
	case tileNames[n] != "":
		t.SetString("id", tileNames[n])
		switch n {
		case "decorated_pot":
			if l := s.NBT.GetListTag("sherds"); l != nil {
				t.SetTag("sherds", l.Clone())
			}
		case "bed":
			t.SetByte("color", int64(s.Meta))
		case "standing_banner", "wall_banner":
			t.SetInt("Base", int64(s.Meta)).SetInt("Type", s.NBT.GetInt("Type"))
			if l := s.NBT.GetListTag("Patterns"); l != nil {
				t.SetTag("Patterns", l.Clone())
			}
		}
	default:
		return nil
	}
	if strings.HasSuffix(n, "sign") {
		side := func() *nbt.Compound {
			return nbt.NewCompound().SetString("Text", "").SetInt("SignTextColor", -0x1000000).SetByte("IgnoreLighting", 0).SetByte("PersistFormatting", 1)
		}
		t.SetTag("FrontText", side()).SetTag("BackText", side()).SetByte("IsWaxed", 0).SetLong("LockedForEditingBy", p.id)
	}
	if name := s.CustomName(); name != "" {
		t.SetString("CustomName", name)
	}
	if extra := s.NBT.GetCompoundTag("BlockEntityTag"); extra != nil {
		for _, key := range extra.Keys() {
			if key != "id" && key != "x" && key != "y" && key != "z" && key != "pairx" && key != "pairz" {
				t.SetTag(key, extra.Clone().Get(key))
			}
		}
	}
	return t
}

// signText is what the player wrote on a new sign.
func (p *Player) signText(pk *protocol.BlockActorDataPacket) {
	pos, ok := p.reach(pk.BlockPosition)
	if !ok || p.signEdit == nil || *p.signEdit != pos || pk.Nbt == nil {
		return
	}
	w := p.loc.World
	id, t := w.Block(pos), w.Tile(pos)
	sent, _ := pk.Nbt.GetRoot().(*nbt.Compound)
	if t == nil || sent == nil || !strings.HasSuffix(id.Vanilla(), "sign") {
		p.signEdit = nil
		return
	}
	for _, name := range []string{"FrontText", "BackText"} {
		text := sent.GetCompoundTag(name).GetString("Text")
		old := t.GetCompoundTag(name)
		if old == nil || text == old.GetString("Text") {
			continue
		}
		lines := strings.Split(Clean(text), "\n")
		if len(lines) > 4 {
			lines = lines[:4]
		}
		for i, l := range lines {
			if r := []rune(l); len(r) > 128 {
				lines[i] = string(r[:128])
			}
		}
		p.signEdit = nil // it can be written on once
		e := Call(p.s, &SignChangeEvent{Player: p, World: w, Pos: pos, Lines: lines, Back: name == "BackText"})
		if !e.Cancelled() && w.Block(pos) == id {
			t.SetTag(name, old.Clone().SetString("Text", strings.Join(e.Lines, "\n")))
		}
		t.SetLong("LockedForEditingBy", -1)
		if w.Block(pos) == id {
			w.putTile(pos, t)
		}
		return
	}
}
