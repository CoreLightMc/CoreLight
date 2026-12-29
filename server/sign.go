package server

import (
	"math"
	"strings"

	"corelight/block"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// SignChangeEvent is called before a side of a sign changes: a player has written on it, or used a dye or an ink sac.
// Plugins may change what will be on it.
type SignChangeEvent struct {
	Cancellable
	Player  *Player
	World   *World
	Pos     world.BlockPos
	Lines   []string
	Back    bool
	Color   uint32 // of the text, as 0xRRGGBB
	Glowing bool
}

func isSign(id block.ID) bool { return id != block.Missing && strings.HasSuffix(id.Vanilla(), "sign") }

func signSide(back bool) string {
	if back {
		return "BackText"
	}
	return "FrontText"
}

// fillSign adds what a sign needs. Those of old worlds have the text of the front only.
func fillSign(t *nbt.Compound) *nbt.Compound {
	for _, name := range []string{"FrontText", "BackText"} {
		if t.GetCompoundTag(name) == nil {
			s := nbt.NewCompound().SetString("Text", "").SetInt("SignTextColor", -0x1000000).SetByte("IgnoreLighting", 0).SetByte("PersistFormatting", 1)
			if name == "FrontText" && t.GetString("Text") != "" {
				s.SetString("Text", t.GetString("Text"))
			}
			t.SetTag(name, s)
		}
	}
	return t
}

// signFront tells whether someone at a place sees the front of a sign.
func signFront(pos world.BlockPos, id block.ID, from Vec3) bool {
	x, z := float64(pos.X)+0.5, float64(pos.Z)+0.5
	hanging := strings.HasSuffix(id.Vanilla(), "hanging_sign")
	var yaw float64
	if id.Property("ground_sign_direction") != nil && (!hanging || id.Bit("hanging") && id.Bit("attached_bit")) {
		yaw = float64(id.Int("ground_sign_direction")) * 22.5
	} else {
		dx, dz := 0.0, 0.0
		switch id.Int("facing_direction") {
		case 2:
			yaw, dz = 180, 7.0/16
		case 4:
			yaw, dx = 90, 7.0/16
		case 5:
			yaw, dx = 270, -7.0/16
		default:
			dz = -7.0 / 16
		}
		if !hanging { // it's flat on the wall behind it
			x, z = x+dx, z+dz
		}
	}
	to := math.Atan2(from.Z-z, from.X-x)*180/math.Pi - 90
	return math.Abs(math.Remainder(yaw-to, 360)) <= 90
}

// useSign is a click on a sign: a dye or an ink sac changes how the text looks, a honeycomb keeps it as it is, and everything
// else opens it for writing.
func (p *Player) useSign(pos world.BlockPos, id block.ID) (done bool) {
	w, held := p.loc.World, p.HeldItem()
	if strings.HasSuffix(held.Name, "_hanging_sign") && strings.HasSuffix(id.Vanilla(), "hanging_sign") && block.Face(p.lastClick.face) == block.Down {
		return false // another one goes below
	}
	if p.mode == Adventure {
		return true
	}
	t := w.Tile(pos)
	if t == nil {
		t = nbt.NewCompound().SetString("id", "Sign")
		if strings.HasSuffix(id.Vanilla(), "hanging_sign") {
			t.SetString("id", "HangingSign")
		}
	}
	fillSign(t)
	if t.GetByte("IsWaxed") != 0 {
		w.Sound(pos, types.LevelSoundEvent_BLOCK_SIGN_WAXED_INTERACT_FAIL)
		return true
	}
	back := !signFront(pos, id, p.loc.Pos)
	side := t.GetCompoundTag(signSide(back))
	color, glowing := uint32(side.GetInt("SignTextColor"))&0xffffff, side.GetByte("IgnoreLighting") != 0
	lines := strings.Split(side.GetString("Text"), "\n")
	look := func(c uint32, glow bool, event int64) {
		if p.changeSign(pos, id, t, lines, back, c, glow) && p.useUp(held) {
			w.levelEvent(pos, event, 0)
		}
	}
	if d := dyeOf(held); d >= 0 {
		c := dyeColors[d]
		if d == 0 {
			c = 0
		}
		if c != color {
			look(c, glowing, types.LevelEvent_SOUND_DYE_USED)
			return true
		}
	}
	switch glow := held.Name == "minecraft:glow_ink_sac"; {
	case (glow || held.Name == "minecraft:ink_sac") && glow != glowing:
		look(color, glow, types.LevelEvent_SOUND_INK_SAC_USED)
		return true
	case held.Name == "minecraft:honeycomb":
		if p.useUp(held) {
			w.putTile(pos, t.SetByte("IsWaxed", 1).SetLong("LockedForEditingBy", -1))
			w.levelEvent(pos, types.LevelEvent_COPPER_WAX_ON, 0)
		}
		return true
	}
	p.writeSign(pos, t, back)
	return true
}

// writeSign lets the player write on a sign. Whoever did so before can't any more.
func (p *Player) writeSign(pos world.BlockPos, t *nbt.Compound, back bool) {
	w := p.loc.World
	for _, o := range w.players {
		if o.signEdit != nil && *o.signEdit == pos {
			o.signEdit = nil
		}
	}
	p.signEdit = &pos
	w.putTile(pos, t.SetLong("LockedForEditingBy", p.id))
	p.Send(packet.OpenSignPacket_Create(netPos(pos), !back))
}

// changeSign asks the plugins and changes one side of a sign.
func (p *Player) changeSign(pos world.BlockPos, id block.ID, t *nbt.Compound, lines []string, back bool, color uint32, glowing bool) bool {
	w := p.loc.World
	e := Call(p.s, &SignChangeEvent{Player: p, World: w, Pos: pos, Lines: lines, Back: back, Color: color, Glowing: glowing})
	if e.Cancelled() || p.loc.World != w || w.Block(pos) != id {
		return false
	}
	side := t.GetCompoundTag(signSide(back)).Clone()
	side.SetString("Text", strings.Join(e.Lines, "\n")).SetInt("SignTextColor", int64(int32(0xff000000|e.Color))).SetByte("IgnoreLighting", 0)
	if e.Glowing {
		side.SetByte("IgnoreLighting", 1)
	}
	w.putTile(pos, t.SetTag(signSide(back), side))
	return true
}

// signText is what the player wrote on a sign.
func (p *Player) signText(pk *packet.BlockActorDataPacket) {
	pos, ok := p.reach(pk.BlockPosition)
	if !ok || p.signEdit == nil || *p.signEdit != pos || pk.Nbt == nil {
		return
	}
	w := p.loc.World
	id, t := w.Block(pos), w.Tile(pos)
	sent, _ := pk.Nbt.GetRoot().(*nbt.Compound)
	if t == nil || sent == nil || !isSign(id) || t.GetByte("IsWaxed") != 0 {
		p.signEdit = nil
		return
	}
	fillSign(t)
	for _, back := range []bool{false, true} {
		text := sent.GetCompoundTag(signSide(back)).GetString("Text")
		old := t.GetCompoundTag(signSide(back))
		if text == old.GetString("Text") {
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
		p.signEdit = nil // to write again, the player clicks again
		t.SetLong("LockedForEditingBy", -1)
		if !p.changeSign(pos, id, t, lines, back, uint32(old.GetInt("SignTextColor"))&0xffffff, old.GetByte("IgnoreLighting") != 0) && w.Block(pos) == id {
			w.putTile(pos, t)
		}
		return
	}
}
