package server

import (
	"maps"
	"slices"

	"corelight/item"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// This file holds what plugins can show to a single player. The ideas come from Dragonfly.

// ---- boss bar

// BossBar is the bar at the top of the screen.
type BossBar struct {
	Text  string
	Full  float64 // how much of the bar is filled, from 0 to 1
	Color BarColor
}

// BarColor is the colour of a BossBar.
type BarColor = types.BossBarColor

const (
	BarPink   BarColor = types.BossBarColor_PINK
	BarBlue   BarColor = types.BossBarColor_BLUE
	BarRed    BarColor = types.BossBarColor_RED
	BarGreen  BarColor = types.BossBarColor_GREEN
	BarYellow BarColor = types.BossBarColor_YELLOW
	BarPurple BarColor = types.BossBarColor_PURPLE
	BarWhite  BarColor = types.BossBarColor_WHITE
)

// SendBossBar shows a bar, or changes the one that is there. Only what is different is sent.
func (p *Player) SendBossBar(b BossBar) {
	b.Full = max(0, min(1, b.Full))
	p.ui.Lock()
	old := p.bossBar
	p.bossBar = &b
	p.ui.Unlock()
	if old != nil && old.Color != b.Color {
		p.Send(packet.BossEventPacket_Hide(p.id))
		old = nil
	}
	if old == nil {
		p.Send(packet.BossEventPacket_Show(p.id, b.Text, b.Full, false, b.Color, types.BossBarOverlay_PROGRESS))
		return
	}
	if old.Text != b.Text {
		p.Send(packet.BossEventPacket_Title(p.id, b.Text))
	}
	if old.Full != b.Full {
		p.Send(packet.BossEventPacket_HealthPercent(p.id, b.Full))
	}
}

// renewBossBar shows the bar again to a client that has forgotten it.
func (p *Player) renewBossBar() {
	p.ui.Lock()
	b := p.bossBar
	p.bossBar = nil
	p.ui.Unlock()
	if b != nil {
		p.Send(packet.BossEventPacket_Hide(p.id))
		p.SendBossBar(*b)
	}
}

// RemoveBossBar takes the bar away.
func (p *Player) RemoveBossBar() {
	p.ui.Lock()
	old := p.bossBar
	p.bossBar = nil
	p.ui.Unlock()
	if old != nil {
		p.Send(packet.BossEventPacket_Hide(p.id))
	}
}

// ---- parts of the screen

// HUD is a part of the screen.
type HUD = types.HudElement

const (
	HUDPaperDoll   HUD = types.HudElement_PAPER_DOLL
	HUDArmor       HUD = types.HudElement_ARMOR
	HUDTooltips    HUD = types.HudElement_TOOLTIPS
	HUDTouch       HUD = types.HudElement_TOUCH_CONTROLS
	HUDCrosshair   HUD = types.HudElement_CROSSHAIR
	HUDHotbar      HUD = types.HudElement_HOTBAR
	HUDHealth      HUD = types.HudElement_HEALTH
	HUDExperience  HUD = types.HudElement_XP
	HUDFood        HUD = types.HudElement_FOOD
	HUDAir         HUD = types.HudElement_AIR_BUBBLES
	HUDHorseHealth HUD = types.HudElement_HORSE_HEALTH
	HUDEffects     HUD = types.HudElement_STATUS_EFFECTS
	HUDItemText    HUD = types.HudElement_ITEM_TEXT
)

// HideHUD takes parts of the screen away, ShowHUD brings them back. Without parts, it's about all of them.
// Clients before 1.20.60 can't do it.
func (p *Player) HideHUD(parts ...HUD) { p.setHUD(types.HudVisibility_HIDE, parts) }

// ShowHUD undoes HideHUD.
func (p *Player) ShowHUD(parts ...HUD) { p.setHUD(types.HudVisibility_RESET, parts) }

func (p *Player) setHUD(v types.HudVisibility, parts []HUD) {
	proto := p.Protocol()
	if len(parts) == 0 {
		parts = types.HudElement_Cases()
	}
	if proto < protocol.PROTOCOL_1_21_20 { // these two came later
		parts = slices.DeleteFunc(slices.Clone(parts), func(h HUD) bool { return h == HUDEffects || h == HUDItemText })
	}
	if proto >= protocol.PROTOCOL_1_20_60 && len(parts) > 0 {
		p.Send(packet.SetHudPacket_Create(parts, v))
	}
}

// Lock is something a player can be stopped from doing. The client does this itself, so there's no jerking, but
// it's no protection from cheats; see SetImmobile.
type Lock int64

const (
	LockCamera   Lock = 1 << 1
	LockMovement Lock = 1 << 2 // with jumping and sneaking
	LockWalking  Lock = 1 << 4 // without them
	LockSneaking Lock = 1 << 5
	LockJumping  Lock = 1 << 6
)

// LockInput stops the player from doing these things until it's called again. Without locks, everything is allowed.
func (p *Player) LockInput(locks ...Lock) {
	all := Lock(0)
	for _, l := range locks {
		all |= l
	}
	p.Send(packet.UpdateClientInputLocksPacket_Create(int64(all), offset(p.loc.Pos)))
}

// ShowCoordinates shows the player where they are, in the corner of the screen.
func (p *Player) ShowCoordinates(on bool) { p.gameRule("showcoordinates", on) }

// InstantRespawn leaves the death screen out.
func (p *Player) InstantRespawn(on bool) { p.gameRule("doimmediaterespawn", on) }

func (p *Player) gameRule(name string, on bool) {
	p.Send(packet.GameRulesChangedPacket_Create(map[string]types.GameRule{name: types.NewBoolGameRule(on, false)}))
}

// ---- names for one player

// View is how a player sees another one.
type View struct {
	NameTag  string // "" for the usual one
	ScoreTag string // "" for the usual one
}

// ViewPlayer changes what this player reads above another player's head, for example the names of a team in green. It stays
// until it's called with an empty View, also when they meet in another world.
func (p *Player) ViewPlayer(o *Player, v View) {
	if v == (View{}) {
		delete(p.views, o.id)
	} else {
		if p.views == nil {
			p.views = map[int64]View{}
		}
		p.views[o.id] = v
	}
	if _, ok := p.seen[o]; ok {
		p.Send(o.tagPacket(v))
	}
}

func (p *Player) tagPacket(v View) packet.Packet {
	if p.shown != nil && (p.shown.nameTag != p.nameTag || p.shown.scoreTag != p.scoreTag) {
		p.shown = nil // the others don't know this name yet
	}
	if v.NameTag == "" {
		v.NameTag = p.nameTag
	}
	if v.ScoreTag == "" {
		v.ScoreTag = p.scoreTag
	}
	return p.lookPacket(map[int64]types.MetadataProperty{
		types.EntityMetadataProperties_NAMETAG:   types.NewStringMetadataProperty(v.NameTag),
		types.EntityMetadataProperties_SCORE_TAG: types.NewStringMetadataProperty(v.ScoreTag),
	})
}

// sendViews corrects the names for those who see this player in their own way.
func (p *Player) sendViews(to []*Player) {
	for _, o := range to {
		if v, ok := o.views[p.id]; ok {
			o.Send(p.tagPacket(v))
		}
	}
}

// ---- cooldowns

// SetCooldown keeps the player from using items for some ticks. name is an item such as "minecraft:ender_pearl", or a word that
// plugins agree on. The client shows it for items that have a cooldown in the game. 0 ends it.
func (p *Player) SetCooldown(name string, ticks int64) {
	if p.cooldowns == nil {
		p.cooldowns = map[string]int64{}
	}
	maps.DeleteFunc(p.cooldowns, func(_ string, until int64) bool { return until <= p.now })
	if ticks > 0 {
		p.cooldowns[name] = p.now + ticks
	} else {
		delete(p.cooldowns, name)
	}
	c, ok := cooldownNames[name]
	if s := (item.Stack{Name: name}).Custom(); s != nil && s.Cooldown > 0 {
		c, ok = name, true
	}
	if ok {
		p.Send(packet.PlayerStartItemCooldownPacket_Create(c, max(0, ticks)))
	}
}

// Cooldown is how many ticks the player has to wait, 0 for not at all.
func (p *Player) Cooldown(name string) int64 { return max(0, p.cooldowns[name]-p.now) }

// cooldownNames are the client's names for the cooldowns of items.
var cooldownNames = map[string]string{"minecraft:ender_pearl": "ender_pearl", "minecraft:chorus_fruit": "chorusfruit", "minecraft:goat_horn": "goat_horn",
	"minecraft:shield": "shield", "minecraft:wind_charge": "wind_charge"}
