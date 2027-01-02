package server

import (
	"math"
	"strings"
	"time"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

func nbtText(t nbt.Tag) string { s, _ := t.(nbt.String); return string(s) }

// click is remembered because the client sends some twice.
type click struct {
	at      time.Time
	pos     world.BlockPos
	face    int64
	feet    Vec3
	hit     Vec3
	refused bool
}

func (p *Player) useItem(d *types.UseItemTransactionData) {
	p.clientSelects(d.HotbarSlot)
	// Holding use repeats the interaction, even after the crossbow has loaded.
	// A simulation tick can finish a draw, but must never fire or start one.
	if d.TriggerType == types.TriggerType_SIMULATION_TICK && p.HeldItem().Name == "minecraft:crossbow" &&
		(d.ActionType == types.UseItemTransactionData_ACTION_CLICK_AIR || d.ActionType == types.UseItemTransactionData_ACTION_CLICK_BLOCK) {
		if p.using && p.HeldItem().SameType(p.usingItem) {
			p.useHeld()
		}
		return
	}
	switch d.ActionType {
	case types.UseItemTransactionData_ACTION_CLICK_AIR:
		if p.mode != Spectator {
			p.useHeld()
		}
	case types.UseItemTransactionData_ACTION_CLICK_BLOCK:
		p.clickBlock(d)
	case types.UseItemTransactionData_ACTION_BREAK_BLOCK:
		p.blockAction(types.PlayerAction_PREDICT_DESTROY_BLOCK, d.BlockPosition, d.Face)
	}
}

func (p *Player) clickBlock(d *types.UseItemTransactionData) {
	pos, ok := p.reach(d.BlockPosition)
	if d.Face < 0 || d.Face > 5 || d.BlockPosition == nil {
		return
	}
	face := block.Face(d.Face)
	w := p.loc.World
	if !ok {
		if _, known := p.known[pos.Chunk()]; known && p.arriving == nil && p.mode != Spectator && d.BlockPosition.Y >= world.MinY && d.BlockPosition.Y < world.MaxY {
			p.correctClick(pos, face)
		}
		return
	}
	var hit Vec3
	if h := d.ClickPosition; finite(h.X, h.Y, h.Z) {
		in := func(v float64) float64 { return math.Max(0, math.Min(1, v)) }
		hit = Vec3{X: in(h.X), Y: in(h.Y), Z: in(h.Z)}
	}
	defer p.trades(pos.Chunk(), side(pos, face).Chunk())()
	now := click{at: time.Now(), pos: pos, face: d.Face, feet: p.loc.Pos, hit: hit}
	last := p.lastClick
	// A retry after a refusal can be a new placement. Prediction is only a hint
	// for filtering repeats, never permission to bypass any placement check.
	retry := last.refused && (p.Protocol() < protocol.PROTOCOL_1_21_20 || d.ClientInteractPrediction == types.PredictedResult_SUCCESS)
	if !retry && now.at.Sub(last.at) < 100*time.Millisecond && last.pos == pos && last.face == now.face && last.feet == now.feet && Distance(last.hit, hit) < 0.003 {
		return
	}
	p.lastClick = now
	refuse := func() {
		p.lastClick.refused = true
		p.correctClick(pos, face)
		if d.ClientInteractPrediction == types.PredictedResult_SUCCESS && p.mode != Creative {
			p.view.correctHand()
		}
	}
	id := w.Block(pos)
	if id == block.Air() {
		refuse()
		return
	}
	event := emit(p, &PlayerInteractEvent{Player: p, World: w, Pos: pos, Block: id, Face: int(face), Item: p.HeldItem()})
	if p.closed.Load() || p.loc.World != w {
		return
	}
	if id = w.Block(pos); event.Cancelled() || id == block.Air() {
		refuse()
		return
	}
	if (!p.sneaking || p.HeldItem().Empty()) && p.useBlock(pos, id) {
		return
	}
	if p.mode == Adventure && !allowed(p.HeldItem(), "CanPlaceOn", id) {
		refuse()
		return
	}
	switch p.HeldItem().Name {
	case "minecraft:wind_charge", "minecraft:crossbow":
		p.useHeld()
		return
	}
	if !p.pour(pos, id, face) && !p.fertilize(pos, id) && !p.light(pos, id, face) && !p.useCopper(pos, id) && !p.useOn(pos, id, face) && !p.hangPainting(pos, face) && !p.placeCrystal(pos, id) && !p.lightRocket(pos, face) && !p.spawnEgg(pos, face) {
		// World.set and Update already publish every change. Sending unchanged
		// neighbours here can erase the next block of a bridge on the client.
		if !p.place(pos, face, hit, d) && !p.closed.Load() && p.loc.World == w {
			refuse()
		}
		return
	}
	p.showAround(pos, face)
}

// correctClick restores both possible placement positions (replace or attach).
func (p *Player) correctClick(pos world.BlockPos, face block.Face) {
	if id, ok := p.HeldItem().Places(); ok {
		if _, multi := id.OtherHalf(); multi {
			p.showAround(pos, face)
			return
		}
	}
	for _, at := range [2]world.BlockPos{pos, side(pos, face)} {
		if _, known := p.known[at.Chunk()]; !known || at.Y < world.MinY || at.Y >= world.MaxY {
			continue
		}
		if id := p.loc.World.loaded(at); id != block.Missing {
			p.resend(at, id)
		}
	}
}

// Multi-block placements and special item interactions may also affect adjacent blocks.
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
func (p *Player) place(clicked world.BlockPos, face block.Face, hit Vec3, d *types.UseItemTransactionData) bool {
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
	e := emit(p, &BlockPlaceEvent{Player: p, World: w, Pos: at, Block: changes[0].Block, Item: held, Against: clicked})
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
	w.blockSound(at, types.LevelSoundEvent_PLACE, changes[0].Block)
	if p.mode != Creative && p.HeldItem().Equal(held) {
		p.view.consumeBlock(held, d)
	}
	if strings.HasSuffix(changes[0].Block.Vanilla(), "sign") && w.Block(at).Is(changes[0].Block) {
		p.writeSign(at, w.Tile(at), false)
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
		fillSign(t).SetByte("IsWaxed", 0).SetLong("LockedForEditingBy", p.id)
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
