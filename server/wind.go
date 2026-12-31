package server

import (
	"math"
	"strings"

	"corelight/block"
	"corelight/item"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// Older clients do not know the wind charge actor or the trial sounds.
func (a *Projectile) addPackets(proto int64) []packet.Packet {
	out := a.body.addPackets(proto)
	if a.kind == WindChargeProjectile && proto < protocol.PROTOCOL_1_21_0 {
		out[0].(*packet.AddActorPacket).Type = SnowballProjectile
	}
	return out
}

func (w *World) burstFX(at Vec3, sound string) {
	w.s.sendFor(w.watching(blockAt(at)), func(proto int64) []packet.Packet {
		if proto < protocol.PROTOCOL_1_21_0 {
			return []packet.Packet{packet.LevelSoundEventPacket_NonActorSound(types.LevelSoundEvent_EXPLODE, at, false, -1)}
		}
		return []packet.Packet{packet.LevelSoundEventPacket_NonActorSound(sound, at, false, -1), packet.LevelEventPacket_StandardParticle(types.ParticleIds_WIND_EXPLOSION, 0, at, proto)}
	})
}

func (a *Projectile) windBurst(hit *BlockHit) {
	w, by := a.w, a.shooter()
	at := a.pos
	if hit != nil {
		x, y, z := hit.Face.Offset()
		at = along(at, Vec3{X: float64(x), Y: float64(y), Z: float64(z)}, 0.02)
	}
	w.burstFX(at, types.LevelSoundEvent_WIND_CHARGE_BURST)
	// Use the centre of the body for the vertical impulse. In particular a
	// downward throw must lift its owner, even at zero horizontal distance.
	impulse := func(feet Vec3, height float64) (Vec3, bool) {
		target := feet
		target.Y += height / 2
		d := Distance(at, target)
		if d >= 3 || d < 0.001 {
			return Vec3{}, false
		}
		if _, wall := w.RayBlock(at, target); wall {
			return Vec3{}, false
		}
		strength := 1.05 * (1 - d/3) / d
		return Vec3{X: (target.X - at.X) * strength, Y: (target.Y - at.Y) * strength, Z: (target.Z - at.Z) * strength}, true
	}
	w.playersNear(at, 4, func(p *Player) bool {
		if p.touchable(w) && (a.owner == nil || p == by || w.s.Conf.PvP) {
			if v, ok := impulse(p.loc.Pos, p.height()); ok {
				p.SetMotion(v)
				if by == p && p.motion.Y > 0 && p.motion == v {
					p.windLift, p.windY = true, p.loc.Pos.Y
				}
			}
		}
		return true
	})
	w.around(at, 4, func(e Entity) {
		if m, ok := e.(*Mob); ok && m.Alive() {
			if v, ok := impulse(m.pos, m.height); ok {
				m.SetMotion(v)
			}
		}
	})
	if hit == nil || by == nil || by.mode == Spectator {
		return
	}
	id := w.loaded(hit.Pos)
	if id != hit.ID || id == block.Missing {
		return
	}
	name := id.Vanilla()
	if name == "iron_door" || name == "iron_trapdoor" || name == "bell" {
		return
	}
	if strings.HasSuffix(name, "_button") || strings.HasSuffix(name, "trapdoor") || strings.HasSuffix(name, "_door") || strings.HasSuffix(name, "fence_gate") || name == "lever" {
		if !emit(by, &PlayerInteractEvent{Player: by, World: w, Pos: hit.Pos, Block: id, Face: int(hit.Face), Item: a.item}).Cancelled() && by.touchable(w) && w.loaded(hit.Pos) == id {
			by.useBlock(hit.Pos, id)
		}
	}
}

func (p *Player) smashDamage(s item.Stack) float64 {
	if s.Name != "minecraft:mace" || p.fallen <= 1.5 || p.flying || p.gliding || p.Protocol() < protocol.PROTOCOL_1_21_0 {
		return 0
	}
	d := p.fallen
	return 4*min(d, 3) + 2*min(max(0, d-3), 5) + max(0, d-8) + 0.5*d*float64(min(5, max(0, s.Enchantment(item.Density))))
}

// Only a successful damage event cancels the attacker's fall.
func (p *Player) smash(held item.Stack, at Vec3, ground bool, target int64) {
	if !p.touchable(p.loc.World) {
		return
	}
	w, heavy := p.loc.World, p.fallen > 5
	p.fallen, p.windLift = 0, false
	sound := types.LevelSoundEvent_MACE_SMASH_AIR
	if ground {
		sound = types.LevelSoundEvent_MACE_SMASH_GROUND
		if heavy {
			sound = types.LevelSoundEvent_MACE_HEAVY_SMASH_GROUND
		}
	}
	w.burstFX(at, sound)
	force := func(v Vec3) float64 {
		f := max(0, 3.5-Distance(at, v)) * 0.35
		if heavy {
			f *= 2
		}
		return f
	}
	if w.s.Conf.PvP {
		w.playersNear(at, 4, func(o *Player) bool {
			if o != p && o.id != target && o.touchable(w) {
				if f := force(o.loc.Pos); f > 0 {
					o.Knock(at, f)
				}
			}
			return true
		})
	}
	w.around(at, 4, func(e Entity) {
		if m, ok := e.(*Mob); ok && m.id != target && m.Alive() {
			if f := force(m.pos); f > 0 {
				m.Knock(at, f)
			}
		}
	})
	if level := min(3, held.Enchantment(item.WindBurst)); level > 0 {
		p.SetMotion(Vec3{Y: math.Sqrt(0.16 * float64(4+3*level))})
	} else {
		p.SetMotion(Vec3{X: p.motion.X, Z: p.motion.Z})
	}
}
