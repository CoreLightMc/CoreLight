package server

import (
	"math"
	"math/rand/v2"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// Rocket is a firework that flies up and explodes.
type Rocket struct {
	body
	owner *Player
	pulls *Player // who flies with it on their back
	works *nbt.Compound
	age   int
	life  int
	shot  bool
}

// FireworkExplodeEvent is called when a rocket is at the end of its flight. If it's cancelled the rocket disappears quietly.
type FireworkExplodeEvent struct {
	Cancellable
	Rocket *Rocket
}

// Owner is who has lit the rocket, or nil.
func (r *Rocket) Owner() *Player { return r.owner }

// LaunchFirework lets a rocket fly. s is a firework rocket with its explosions; by may be nil.
func (w *World) LaunchFirework(at Vec3, s item.Stack, by *Player) *Rocket {
	return w.launchRocket(at, s, by, Vec3{})
}

func (w *World) launchRocket(at Vec3, s item.Stack, by *Player, velocity Vec3) *Rocket {
	works := s.NBT.GetCompoundTag("Fireworks")
	if works == nil {
		works = nbt.NewCompound().SetTag("Explosions", nbt.NewList()).SetByte("Flight", 1)
	}
	flight := int(min(max(works.GetByte("Flight", 1), 0), 127))
	r := &Rocket{body: w.newBody("minecraft:fireworks_rocket", "", Location{Pos: at, Yaw: rand.Float64() * 360, Pitch: 90}, 0.25, 0.25, 0, 0), owner: by, works: works.Clone(),
		life: (flight+1)*10 + rand.IntN(13)}
	r.motion = Vec3{X: (rand.Float64() - rand.Float64()) * 0.0023, Y: 0.05, Z: (rand.Float64() - rand.Float64()) * 0.0023}
	if velocity != (Vec3{}) {
		r.shot, r.motion = true, velocity
		r.yaw, r.pitch = lookAt(at, along(at, velocity, 1))
	}
	if !w.spawn(r) {
		return nil
	}
	w.s.send(w.watching(blockAt(at)), packet.LevelSoundEventPacket_NonActorSound(types.LevelSoundEvent_LAUNCH, at, false, -1))
	return r
}

func (r *Rocket) metadata(proto int64) map[int64]types.MetadataProperty {
	m := r.body.metadata(proto)
	m[types.EntityMetadataProperties_FIREWORK_ITEM] = types.NewCompoundTagMetadataProperty(types.NewCacheableNbt(nbt.NewCompound().SetTag("Fireworks", r.works.Clone())))
	return m
}

func (r *Rocket) save() *nbt.Compound { return nil }

func (r *Rocket) tick() {
	r.age++
	if p := r.pulls; p != nil {
		if p.closed.Load() || !p.in(r.w) || p.dead || !p.gliding {
			r.pulls = nil
		} else {
			if r.age%2 == 1 {
				d := p.loc.Direction()
				p.SetMotion(Vec3{X: d.X * 1.7, Y: d.Y * 1.7, Z: d.Z * 1.7})
			}
			r.pos = p.loc.Pos
			r.changed()
			r.changeColumn()
		}
	}
	if r.removed {
		return
	}
	if r.pulls == nil {
		if r.shot {
			if r.impact() {
				r.life = r.age
			}
		} else {
			if r.age < 60 {
				r.motion = Vec3{X: r.motion.X * 1.15, Y: r.motion.Y + 0.04, Z: r.motion.Z * 1.15}
			}
			if _, ok := r.fly(); !ok || r.removed {
				return
			}
		}
		if r.removed {
			return
		}
	}
	if r.age < r.life {
		r.broadcast()
		return
	}
	if !emit(r.w, &FireworkExplodeEvent{Rocket: r}).Cancelled() && !r.removed {
		r.explode()
	}
	r.Remove()
}

func (r *Rocket) explode() {
	w, l := r.w, r.works.GetListTag("Explosions")
	if l.Len() == 0 {
		return
	}
	near := r.col.watching()
	w.s.send(near, packet.ActorEventPacket_Create(r.id, types.ActorEvent_FIREWORK_PARTICLES, 0, nil))
	for _, v := range l.Values[:min(l.Len(), 8)] {
		e, _ := v.(*nbt.Compound)
		sound := types.LevelSoundEvent_BLAST
		if e.GetByte("FireworkType") == 1 {
			sound = types.LevelSoundEvent_LARGE_BLAST
		}
		w.s.send(near, packet.LevelSoundEventPacket_NonActorSound(sound, r.pos, false, -1))
		if e.GetByte("FireworkFlicker") != 0 {
			w.s.send(near, packet.LevelSoundEventPacket_NonActorSound(types.LevelSoundEvent_TWINKLE, r.pos, false, -1))
		}
	}
	force := float64(2*min(l.Len(), 7) + 5)
	hits := func(at Vec3, height float64) (float64, bool) {
		d := Distance(at, r.pos)
		if d > 5 {
			return 0, false
		}
		for i := range 2 {
			if _, wall := w.RayBlock(r.pos, Vec3{X: at.X, Y: at.Y + 0.5*float64(i)*height, Z: at.Z}); !wall {
				return force * math.Sqrt((5-d)/5), true
			}
		}
		return 0, false
	}
	for _, p := range w.here() {
		if !p.touchable(w) {
			continue
		}
		if f, ok := hits(p.loc.Pos, 1.8); ok {
			if r.shot && r.owner != nil && r.owner != p && !w.s.Conf.PvP {
				continue
			}
			p.Damage(f, ByExplosion)
		}
	}
	w.around(r.pos, 6, func(e Entity) {
		if m, ok := e.(*Mob); ok && m.Alive() {
			if f, ok := hits(m.pos, m.height); ok {
				m.Damage(f, ByExplosion)
			}
		}
	})
}

// lightRocket is a click on a block with a firework rocket.
func (p *Player) lightRocket(pos world.BlockPos, face block.Face) bool {
	held := p.HeldItem()
	if held.Name != "minecraft:firework_rocket" || held.Empty() {
		return false
	}
	if p.gliding {
		return p.boost()
	}
	h := p.lastClick.hit
	x, y, z := face.Offset()
	at := Vec3{X: float64(pos.X) + h.X + float64(x)*0.15, Y: float64(pos.Y) + h.Y + float64(y)*0.15, Z: float64(pos.Z) + h.Z + float64(z)*0.15}
	if p.useUp(held) {
		p.loc.World.LaunchFirework(at, held, p)
	}
	return true
}

// boost uses a rocket to fly faster with wings.
func (p *Player) boost() bool {
	held := p.HeldItem()
	if !p.gliding || held.Name != "minecraft:firework_rocket" || held.Empty() || !p.useUp(held) {
		return false
	}
	if r := p.loc.World.LaunchFirework(p.loc.Pos, held, p); r != nil {
		r.pulls = p
	}
	return true
}
