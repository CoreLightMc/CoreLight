package server

import (
	"math"

	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

func crossbowAmmo(s item.Stack) bool {
	return s.Count == 1 && (s.Name == "minecraft:arrow" && s.Meta == 0 || s.Name == "minecraft:firework_rocket")
}

func chargeTicks(s item.Stack) int64 {
	return int64(25 - 5*min(3, max(0, s.Enchantment(item.QuickCharge))))
}

func (p *Player) chargeSound(s item.Stack, stage int) {
	sounds := [3]string{types.LevelSoundEvent_CROSSBOW_LOADING_START, types.LevelSoundEvent_CROSSBOW_LOADING_MIDDLE, types.LevelSoundEvent_CROSSBOW_LOADING_END}
	if s.Enchantment(item.QuickCharge) > 0 {
		sounds = [3]string{types.LevelSoundEvent_CROSSBOW_QUICK_CHARGE_START, types.LevelSoundEvent_CROSSBOW_QUICK_CHARGE_MIDDLE, types.LevelSoundEvent_CROSSBOW_QUICK_CHARGE_END}
	}
	p.sound(sounds[stage], -1)
}

// The charged projectile belongs to the item, even after a slot change or reconnect.
func (p *Player) loadCrossbow(s item.Stack, ticks int64) {
	p.view.correctHand()
	if s.NBT.Has("chargedItem") {
		return
	}
	inv, slot := p.quiver()
	if inv != nil {
		p.view.correct(inv, slot)
	}
	if ticks < chargeTicks(s) || inv == nil && p.mode != Creative {
		return
	}
	ammo := item.Must("arrow", 1)
	if inv != nil {
		ammo = inv.Item(slot)
		if p.mode != Creative {
			inv.SetItem(slot, ammo.WithCount(ammo.Count-1))
		}
	}
	p.SetHeldItem(s.WithTag("chargedItem", ammo.WithCount(1).Save(-1)))
	p.chargeSound(s, 2)
	p.Send(packet.ActorEventPacket_Create(p.id, types.ActorEvent_CHARGED_ITEM, 0, nil))
}

func (p *Player) fireCrossbow(s item.Stack) {
	p.view.correctHand()
	ammo, _, err := item.Load(s.NBT.GetCompoundTag("chargedItem"))
	if err != nil || !crossbowAmmo(ammo) {
		return
	}
	if _, known := item.ForProtocol(int32(p.Protocol())).ToNetwork(ammo); !known {
		return
	}
	w, at := p.loc.World, p.eyes()
	multi := s.Enchantment(item.Multishot) > 0
	rocket := ammo.Name == "minecraft:firework_rocket"
	shoot := func(angle float64) bool {
		loc := p.loc
		loc.Yaw += angle
		if rocket {
			return w.launchRocket(at, ammo, p, along(Vec3{}, loc.Direction(), 1.6)) != nil
		}
		a := w.newProjectile(ArrowProjectile, p, at, along(Vec3{}, loc.Direction(), 3.15), ammo)
		a.Critical = true
		a.piercing = min(4, max(0, s.Enchantment(item.Piercing)))
		if angle != 0 || p.mode == Creative {
			a.Pickup = PickupCreative
		}
		if emit(p, &PlayerShootBowEvent{Player: p, Bow: s, Arrow: a}).Cancelled() || p.closed.Load() || p.loc.World != w || !p.HeldItem().Equal(s) {
			return false
		}
		return w.launch(a)
	}
	if !shoot(0) {
		return
	}
	if multi {
		for _, angle := range []float64{-10, 10} {
			if !p.closed.Load() && p.loc.World == w && p.HeldItem().Equal(s) {
				shoot(angle)
			}
		}
	}
	if !p.HeldItem().Equal(s) || p.closed.Load() {
		return
	}
	next := s.WithTag("chargedItem", nil)
	if p.mode != Creative {
		wear := 1
		if rocket {
			wear = 3
		}
		if multi {
			wear *= 3
		}
		next = next.Wear(wear)
	}
	p.wearHeld(next)
	p.sound(types.LevelSoundEvent_CROSSBOW_SHOOT, -1)
}

// impact sweeps the whole flight step so fast rockets cannot pass through a thin wall.
func (r *Rocket) impact() bool {
	from, way := r.pos, r.motion
	end := 1.0
	if h, ok := r.w.RayBlock(from, along(from, way, 1)); ok {
		end = h.t
	}
	check := func(b box) {
		if t, _, ok := b.grow(0.125, 0.125, 0.125).ray(from, way); ok && t < end {
			end = t
		}
	}
	r.w.playersNear(from, 4, func(p *Player) bool {
		if p.touchable(r.w) && (p != r.owner || r.age >= 5) {
			check(p.box())
		}
		return true
	})
	r.w.around(from, 5, func(e Entity) {
		if m, ok := e.(*Mob); ok && m.Alive() {
			check(m.box())
		}
	})
	if end < 1 {
		end = math.Max(0, end-0.001)
	}
	r.pos = along(from, way, end)
	if r.pos.Y < world.MinY-16 || r.w.chunks[blockAt(r.pos).Chunk()] == nil {
		r.Remove()
		return false
	}
	r.changeColumn()
	return end < 1
}
