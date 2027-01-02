package server

import (
	"math"
	"strings"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// breaking is a block that a player is hitting.
type breaking struct {
	pos       world.BlockPos
	id        block.ID
	face      int64
	progress  float64 // 1 when it breaks
	speed     float64 // per tick
	ticks     int64
	stopUntil int64 // STOP may arrive just before the final prediction
}

// reach returns the position if the player can touch the block there.
func (p *Player) reach(b *types.BlockPosition) (pos world.BlockPos, ok bool) {
	if b == nil || p.arriving != nil || b.Y < world.MinY || b.Y >= world.MaxY || p.mode == Spectator {
		return pos, false
	}
	pos = world.BlockPos{X: int32(b.X), Y: int32(b.Y), Z: int32(b.Z)}
	limit := 7.0
	if p.mode == Creative {
		limit = 13
	}
	if _, known := p.known[pos.Chunk()]; !known {
		return pos, false
	}
	return pos, Distance(offset(p.loc.Pos), middle(pos)) <= limit
}

func (p *Player) blockAction(action int64, at *types.BlockPosition, face int64) {
	switch action {
	case types.PlayerAction_START_BREAK, types.PlayerAction_CONTINUE_DESTROY_BLOCK:
		pos, ok := p.reach(at)
		if !ok || p.breaking != nil && p.breaking.stopUntil == 0 && p.breaking.pos == pos && p.breaking.id == p.loc.World.Block(pos) {
			return
		}
		p.stopBreaking()
		p.startBreaking(pos, face)
	case types.PlayerAction_CRACK_BREAK:
		if p.breaking != nil && at != nil && face >= 0 && face <= 5 {
			p.breaking.face = face
		}
	case types.PlayerAction_CREATIVE_PLAYER_DESTROY_BLOCK, types.PlayerAction_PREDICT_DESTROY_BLOCK:
		if at == nil {
			return
		}
		pos, ok := p.reach(at)
		w := p.loc.World
		switch {
		case !ok:
			if b := (world.BlockPos{X: int32(at.X), Y: int32(at.Y), Z: int32(at.Z)}); b.Y >= world.MinY && b.Y < world.MaxY && w.loaded(b) != block.Missing {
				p.sendBlock(b, w.loaded(b))
			}
			return
		case p.mode == Creative:
			if w.Block(pos) != block.Air() && (p.broke != pos || p.now > p.brokeAt+5) { // START_BREAK has done it already, and sand may have fallen there since
				p.breakBlock(pos)
			}
			return
		case action == types.PlayerAction_CREATIVE_PLAYER_DESTROY_BLOCK:
			return
		}
		b := p.breaking
		id := w.Block(pos)
		if b == nil || b.pos != pos || b.id != id || !b.done() {
			p.resend(pos, id)
			return
		}
		p.stopBreaking()
		p.breakBlock(pos)
	case types.PlayerAction_STOP_SLEEPING:
		p.WakeUp()
	case types.PlayerAction_STOP_BREAK:
		// Freeze completed work through the next tick. STOP has
		// no position on older clients and never authorises a break itself.
		if b := p.breaking; b != nil && b.done() {
			if b.stopUntil == 0 {
				b.stopUntil = p.now + 2
			}
			return
		}
		p.stopBreaking()
	case types.PlayerAction_ABORT_BREAK:
		p.stopBreaking()
	}
}

// done tells whether the block may break now. Packets don't arrive evenly, so a few ticks are forgiven.
func (b *breaking) done() bool {
	return b.speed > 0 && b.progress+4*b.speed+0.1 >= 1
}

func (p *Player) startBreaking(pos world.BlockPos, face int64) {
	w := p.loc.World
	id := w.Block(pos)
	if id == block.Air() || face < 0 || face > 5 {
		return
	}
	if emit(p, &PlayerInteractEvent{Player: p, World: w, Pos: pos, Block: id, Face: int(face), Left: true, Item: p.HeldItem()}).Cancelled() {
		p.resend(pos, id)
		return
	}
	defer p.trades(pos.Chunk())()
	if p.takeFromFrame(pos, id) || p.hitSmall(pos, id) {
		p.broke, p.brokeAt = pos, p.now
		p.resend(pos, w.Block(pos))
		return
	}
	if at := side(pos, block.Face(face)); w.loaded(at) != block.Missing && w.loaded(at).Name() == "minecraft:fire" || w.loaded(at).Name() == "minecraft:soul_fire" {
		w.SetBlock(at, block.Air())
		w.Update(at)
	}
	if p.mode == Creative {
		p.broke, p.brokeAt = pos, p.now
		p.breakBlock(pos)
		return
	}
	b := &breaking{pos: pos, id: id, face: face, speed: p.breakSpeed(id)}
	p.breaking = b
	if b.speed > 0 && b.speed < 1 {
		p.showCracks(types.LevelEvent_BLOCK_START_BREAK, b)
	}
}

// breakSpeed is the part of the block that the player breaks per tick; 0 if it can't be broken.
func (p *Player) breakSpeed(id block.ID) float64 {
	if !id.Breakable() {
		return 0
	}
	time := p.HeldItem().BreakTime(id)
	if time <= 0 {
		return 1
	}
	if !p.onGround && !p.flying {
		time *= 5
	}
	if p.loc.World.loaded(blockAt(offset(p.loc.Pos))).Water() && p.armor.Item(0).Enchantment(item.AquaAffinity) == 0 {
		time *= 5
	}
	speed := 1 / (time * TicksPerSecond)
	if e, ok := p.effects[effect.Haste]; ok {
		speed *= (1 + 0.2*float64(e.Level())) * math.Pow(1.2, float64(e.Level()))
	}
	if e, ok := p.effects[effect.MiningFatigue]; ok {
		speed *= math.Pow(0.21, float64(e.Level()))
	}
	return min(1, speed)
}

// carries tells whether someone whose feet are at v stands on something, maybe only with the edge of a foot.
func (w *World) carries(v Vec3) bool {
	for _, d := range [5][2]float64{{0, 0}, {-0.3, -0.3}, {-0.3, 0.3}, {0.3, -0.3}, {0.3, 0.3}} {
		at := blockAt(Vec3{X: v.X + d[0], Y: v.Y - 0.01, Z: v.Z + d[1]})
		under := w.loaded(side(at, block.Down))
		n := under.Vanilla()
		high := under.Height() > 0 && (strings.Contains(n, "fence") || strings.HasSuffix(n, "_wall")) // these reach into the block above
		if w.loaded(at).Height() > 0 || strings.HasSuffix(w.loaded(at).Vanilla(), "door") || high {
			return true
		}
	}
	return false
}

func (p *Player) showCracks(event int64, b *breaking) {
	at := Vec3{X: float64(b.pos.X), Y: float64(b.pos.Y), Z: float64(b.pos.Z)}
	p.s.send(p.loc.World.watching(b.pos), packet.LevelEventPacket_Create(event, int64(math.Round(65535*b.speed)), &at))
}

func (p *Player) tickBreaking() {
	b := p.breaking
	if b == nil {
		return
	}
	w := p.loc.World
	if w.loaded(b.pos) != b.id || Distance(offset(p.loc.Pos), middle(b.pos)) > 16 {
		p.stopBreaking()
		return
	}
	if b.stopUntil != 0 {
		if p.now >= b.stopUntil {
			p.stopBreaking()
		}
		return
	}
	if speed := p.breakSpeed(b.id); speed != b.speed {
		if b.speed = speed; speed < 1 {
			p.showCracks(types.LevelEvent_BLOCK_BREAK_SPEED, b)
		}
	}
	b.progress += b.speed
	if b.ticks%5 == 0 && b.progress < 1 {
		at := middle(b.pos)
		event := [6]int64{types.LevelEvent_PARTICLE_PUNCH_BLOCK_DOWN, types.LevelEvent_PARTICLE_PUNCH_BLOCK_UP, types.LevelEvent_PARTICLE_PUNCH_BLOCK_NORTH,
			types.LevelEvent_PARTICLE_PUNCH_BLOCK_SOUTH, types.LevelEvent_PARTICLE_PUNCH_BLOCK_WEST, types.LevelEvent_PARTICLE_PUNCH_BLOCK_EAST}[b.face]
		p.s.sendFor(w.watching(b.pos), func(proto int64) []packet.Packet {
			id := int64(block.ForProtocol(int32(proto)).Network(b.id))
			return []packet.Packet{packet.LevelEventPacket_Create(event, id, &at),
				packet.LevelSoundEventPacket_NonActorSound(types.LevelSoundEvent_HIT, at, false, id)}
		})
		p.swing()
	}
	b.ticks++
	if b.progress >= 1.25 && (b.id.Type().Custom() != nil || p.HeldItem().Custom() != nil) {
		// The client may not know how fast this goes, and it would go on without end.
		p.stopBreaking()
		p.breakBlock(b.pos)
	}
}

func (p *Player) stopBreaking() {
	if b := p.breaking; b != nil {
		p.breaking = nil
		p.showCracks(types.LevelEvent_BLOCK_STOP_BREAK, b)
	}
}

// resend shows the player a block, with its other half, that they think to have changed.
func (p *Player) resend(pos world.BlockPos, id block.ID) {
	p.sendBlock(pos, id)
	if f, ok := id.OtherHalf(); ok {
		if o := side(pos, f); p.loc.World.loaded(o) != block.Missing {
			p.sendBlock(o, p.loc.World.loaded(o))
		}
	}
	if t := p.loc.World.Tile(pos); t != nil {
		p.Send(packet.BlockActorDataPacket_Create(netPos(pos), types.NewCacheableNbt(publicTile(t, p.Protocol()))))
	}
}

// breakBlock breaks a block as the player, if plugins and the game mode allow it.
func (p *Player) breakBlock(pos world.BlockPos) bool {
	w := p.loc.World
	id := w.Block(pos)
	tool := p.HeldItem()
	if id == block.Air() || p.mode != Creative && !id.Breakable() || p.mode == Adventure && !allowed(tool, "CanDestroy", id) || p.mode == Spectator {
		p.resend(pos, id)
		return false
	}
	parts := []world.BlockPos{pos}
	if f, ok := id.OtherHalf(); ok {
		if o := side(pos, f); w.loaded(o).Is(id) {
			parts = append(parts, o)
		}
	}
	e := &BlockBreakEvent{Player: p, World: w, Pos: pos, Block: id, Item: tool}
	if p.mode != Creative {
		for _, at := range parts {
			e.Drops = append(e.Drops, w.drops(at, w.Block(at), tool)...)
		}
		e.XP = blockXP(id, tool)
	} else if isShulker(id.Name()) && w.Tile(pos).GetListTag("Items").Len() > 0 {
		e.Drops = w.drops(pos, id, tool)
	}
	if emit(p, e).Cancelled() {
		p.resend(pos, id)
		return false
	}
	if w.Block(pos) != id { // a plugin was faster
		return false
	}
	w.particles(pos, id)
	var inside []item.Stack
	for _, at := range parts {
		inside = append(inside, w.contents(at, w.Block(at))...)
	}
	for _, at := range parts {
		w.set(at, w.left(at))
		w.column(at.Chunk()).join(w.column(pos.Chunk()))
	}
	w.spill(pos, e.Drops)
	w.DropXP(middle(pos), e.XP)
	w.spill(pos, inside)
	w.Update(parts...)
	if p.mode != Creative && p.HeldItem().Equal(tool) && !tool.Empty() {
		p.wearHeld(tool.WearByBreaking(id))
	}
	p.exhaust(0.005, ExhaustMining)
	return true
}

// wearHeld replaces the tool in the hand by a more worn one. The client foresees it and gets the exact number with the answer to its request.
func (p *Player) wearHeld(s item.Stack) {
	v := p.view
	if s.Empty() {
		p.SetHeldItem(s)
		p.s.send(append(p.Viewers(), p), packet.LevelSoundEventPacket_NonActorSound(types.LevelSoundEvent_BREAK, offset(p.loc.Pos), false, -1))
		return
	}
	if v.mining != 0 {
		if t := v.of(p.inv); t != nil {
			t.predicted[p.held] = v.network(s)
			before := v.request
			v.request = v.mining
			defer func() { v.request = before }()
		}
	}
	p.SetHeldItem(s)
}

// allowed is for the adventure mode, where only marked items work on blocks.
func allowed(s item.Stack, tag string, id block.ID) bool {
	l := s.NBT.GetListTag(tag)
	if l == nil {
		return false
	}
	for _, v := range l.Values {
		if n := nbtText(v); n == id.Name() || "minecraft:"+n == id.Name() {
			return true
		}
	}
	return false
}
