package server

import (
	"corelight/effect"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// look is what clients show of a player apart from the place and the items. It's compared to find out what has changed: with
// many players close together, telling everybody everything about each one who begins to run is much of what a server sends.
type look struct {
	flags             [2]int64
	height            float64
	nameTag, scoreTag string
	air               int
	noName            bool // the name of an invisible player isn't shown
	bubbles           int32
	ambient           bool
	effects           int64
	asleep            bool
	bed               world.BlockPos // only if the player sleeps
}

func (p *Player) look() look {
	l := look{height: p.height(), nameTag: p.nameTag, scoreTag: p.scoreTag, air: max(0, p.air), noName: p.has(effect.Invisibility), asleep: p.asleep != nil}
	l.bubbles, l.ambient, l.effects = p.bubbles()
	if p.asleep != nil {
		l.bed = p.asleep.at
	}
	set := func(flag int64, on bool) {
		if on {
			l.flags[flag/64] |= 1 << (flag % 64)
		}
	}
	set(types.EntityMetadataFlags_AFFECTED_BY_GRAVITY, true)
	set(types.EntityMetadataFlags_CAN_CLIMB, true)
	set(types.EntityMetadataFlags_CAN_SHOW_NAMETAG, !p.has(effect.Invisibility))
	set(types.EntityMetadataFlags_BREATHING, p.air >= fullAir || !p.underwater())
	set(types.EntityMetadataFlags_ONFIRE, p.fire > 0)
	set(types.EntityMetadataFlags_ACTION, p.using)
	set(types.EntityMetadataFlags_HAS_COLLISION, !p.noClip)
	set(types.EntityMetadataFlags_NO_AI, p.immobile)
	set(types.EntityMetadataFlags_INVISIBLE, p.invisible || p.has(effect.Invisibility))
	set(types.EntityMetadataFlags_SNEAKING, p.sneaking && p.asleep == nil)
	set(types.EntityMetadataFlags_SLEEPING, p.asleep != nil)
	set(types.EntityMetadataFlags_SPRINTING, p.sprinting)
	set(types.EntityMetadataFlags_SWIMMING, p.swimming)
	set(types.EntityMetadataFlags_GLIDING, p.gliding)
	set(types.EntityMetadataFlags_CRAWLING, p.crawling)
	return l
}

// data is what a client must be told that knows old, or everything if old is nil.
func (l look) data(old *look) map[int64]types.MetadataProperty {
	all := old == nil
	if all {
		old = &look{}
	}
	asByte := func(b bool) types.MetadataProperty {
		if b {
			return types.NewByteMetadataProperty(1)
		}
		return types.NewByteMetadataProperty(0)
	}
	data := map[int64]types.MetadataProperty{}
	if all {
		data[types.EntityMetadataProperties_SCALE] = types.NewFloatMetadataProperty(1)
		data[types.EntityMetadataProperties_LEAD_HOLDER_EID] = types.NewLongMetadataProperty(-1)
		data[types.EntityMetadataProperties_OWNER_EID] = types.NewLongMetadataProperty(-1)
		data[types.EntityMetadataProperties_TARGET_EID] = types.NewLongMetadataProperty(0)
		data[types.EntityMetadataProperties_COLOR] = types.NewByteMetadataProperty(0)
		data[types.EntityMetadataProperties_MAX_AIR] = types.NewShortMetadataProperty(fullAir)
		data[types.EntityMetadataProperties_PLAYER_HAS_DIED] = types.NewByteMetadataProperty(0)
	}
	if all || l.flags != old.flags { // always both, without the second part some clients keep an old one
		data[types.EntityMetadataProperties_FLAGS] = types.NewLongMetadataProperty(l.flags[0])
		data[types.EntityMetadataProperties_FLAGS2] = types.NewLongMetadataProperty(l.flags[1])
	}
	if all || l.height != old.height || l.asleep != old.asleep {
		width := 0.6
		if l.asleep {
			width = 0.2
		}
		data[types.EntityMetadataProperties_BOUNDING_BOX_HEIGHT] = types.NewFloatMetadataProperty(l.height)
		data[types.EntityMetadataProperties_BOUNDING_BOX_WIDTH] = types.NewFloatMetadataProperty(width)
	}
	if all || l.nameTag != old.nameTag {
		data[types.EntityMetadataProperties_NAMETAG] = types.NewStringMetadataProperty(l.nameTag)
	}
	if all || l.scoreTag != old.scoreTag {
		data[types.EntityMetadataProperties_SCORE_TAG] = types.NewStringMetadataProperty(l.scoreTag)
	}
	if all || l.noName != old.noName {
		data[types.EntityMetadataProperties_ALWAYS_SHOW_NAMETAG] = asByte(!l.noName)
	}
	if all || l.air != old.air {
		data[types.EntityMetadataProperties_AIR] = types.NewShortMetadataProperty(int64(l.air))
	}
	if all || l.bubbles != old.bubbles || l.ambient != old.ambient || l.effects != old.effects {
		data[types.EntityMetadataProperties_POTION_AMBIENT] = asByte(l.ambient)
		data[types.EntityMetadataProperties_POTION_COLOR] = types.NewIntMetadataProperty(int64(l.bubbles))
		data[types.EntityMetadataProperties_VISIBLE_MOB_EFFECTS] = types.NewLongMetadataProperty(l.effects)
	}
	if all || l.asleep != old.asleep || l.bed != old.bed {
		var flags int64
		if l.asleep {
			flags = 1 << types.PlayerMetadataFlags_SLEEP
			// Only for those who sleep: a client that gets up goes to this place, wherever it is.
			data[types.EntityMetadataProperties_PLAYER_BED_POSITION] = types.NewBlockPosMetadataProperty(netPos(l.bed))
		}
		data[types.EntityMetadataProperties_PLAYER_FLAGS] = types.NewByteMetadataProperty(flags)
	}
	return data
}

func (p *Player) metadata() map[int64]types.MetadataProperty { return p.look().data(nil) }

// lookFor is the player's look for somebody who begins to see them. The others may not know yet what has just changed, so the
// next time all are told everything.
func (p *Player) lookFor() look {
	l := p.look()
	if p.shown != nil && *p.shown != l {
		p.shown = nil
	}
	return l
}

func (p *Player) sendMetadata() {
	if p.stage != stagePlaying {
		return
	}
	p.dirtyMetadata = false
	l := p.look()
	// The own client changes some of it by itself, and what the server doesn't agree with must be undone there.
	p.Send(p.lookPacket(l.data(nil)))
	if to := p.Viewers(); len(to) > 0 {
		if data := l.data(p.shown); len(data) > 0 {
			p.s.send(to, p.lookPacket(data))
			if p.shown == nil || l.nameTag != p.shown.nameTag || l.scoreTag != p.shown.scoreTag {
				p.sendViews(to)
			}
		}
	}
	p.shown = &l
}

func (p *Player) lookPacket(data map[int64]types.MetadataProperty) packet.Packet {
	return packet.SetActorDataPacket_Create(p.id, data, types.NewPropertySyncData(nil, nil), 0)
}
