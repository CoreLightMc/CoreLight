package server

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// Kinds of projectiles, for World.Launch.
const (
	ArrowProjectile      = "minecraft:arrow"
	SnowballProjectile   = "minecraft:snowball"
	EggProjectile        = "minecraft:egg"
	PearlProjectile      = "minecraft:ender_pearl"
	XPBottleProjectile   = "minecraft:xp_bottle"
	PotionProjectile     = "minecraft:splash_potion"
	LingeringProjectile  = "minecraft:lingering_potion"
	TridentProjectile    = "minecraft:thrown_trident"
	WindChargeProjectile = "minecraft:wind_charge_projectile"
)

type projectileKind struct {
	saveAs                string
	size, height, gravity float64
	damage                float64 // less than 0 doesn't even push
}

var projectileKinds = map[string]projectileKind{
	ArrowProjectile: {"Arrow", 0.25, 0.25, 0.05, 2}, TridentProjectile: {"Trident", 0.25, 0.35, 0.1, 8}, SnowballProjectile: {"", 0.25, 0.25, 0.03, 0},
	EggProjectile: {"", 0.25, 0.25, 0.03, 0}, PearlProjectile: {"", 0.25, 0.25, 0.03, 0}, XPBottleProjectile: {"", 0.25, 0.25, 0.07, -1},
	PotionProjectile: {"", 0.25, 0.25, 0.05, -1}, LingeringProjectile: {"", 0.25, 0.25, 0.05, -1},
	WindChargeProjectile: {"", 0.3125, 0.3125, 0, 1},
}

// Pickup tells who can take an arrow that sticks in a block.
type Pickup int

const (
	PickupNone Pickup = iota
	PickupAny
	PickupCreative // only players in creative mode
)

const (
	arrowLife      = 1200 // ticks in a block
	projectileLife = 1200 // ticks in the air
)

// Projectile is something that flies until it hits something: an arrow, a snowball, a potion.
type Projectile struct {
	body
	// Damage is for a hit; that of an arrow is multiplied by its speed. Less than 0 means that it doesn't hurt or push.
	Damage float64
	// Critical arrows hurt more and leave a trail.
	Critical bool
	// Punch is the level of the enchantment.
	Punch  int
	Pickup Pickup

	owner    *Player
	item     item.Stack // the thrown item: a trident, a potion
	age      int
	stuck    int // ticks in a block
	in       *stuckIn
	spent    bool // a trident that has hit someone
	piercing int
	pierced  []int64
}

type stuckIn struct {
	pos world.BlockPos
	id  block.ID
}

// Owner is who has shot or thrown it, or nil. The player may be in another world or have left.
func (a *Projectile) Owner() *Player { return a.owner }

// Item is what was thrown: a trident or a potion. It's empty for an arrow that a plugin has made.
func (a *Projectile) Item() item.Stack { return a.item }

// InBlock tells whether it's stuck.
func (a *Projectile) InBlock() bool { return a.in != nil }

// Direction is the direction of the view, of length 1.
func (l Location) Direction() Vec3 {
	yaw, pitch := l.Yaw*math.Pi/180, l.Pitch*math.Pi/180
	return Vec3{X: -math.Sin(yaw) * math.Cos(pitch), Y: -math.Sin(pitch), Z: math.Cos(yaw) * math.Cos(pitch)}
}

func (w *World) newProjectile(kind string, by *Player, at, motion Vec3, s item.Stack) *Projectile {
	k, ok := projectileKinds[kind]
	if !ok {
		return nil
	}
	a := &Projectile{body: w.newBody(kind, k.saveAs, Location{Pos: at}, k.size, k.height, k.gravity, 0.01), Damage: k.damage, owner: by, item: s, Pickup: PickupAny}
	a.motion, a.goods = motion, kind == TridentProjectile
	if kind == WindChargeProjectile {
		a.drag = 0
	}
	a.aim()
	a.sentYaw, a.sentPitch = a.yaw, a.pitch
	return a
}

// Launch shoots a projectile. by may be nil. s is the thrown item, which matters for potions and tridents. It returns nil if a plugin
// prevents it or the kind isn't known.
func (w *World) Launch(kind string, by *Player, at, motion Vec3, s item.Stack) *Projectile {
	a := w.newProjectile(kind, by, at, motion, s)
	if a == nil || !w.launch(a) {
		return nil
	}
	return a
}

func (w *World) launch(a *Projectile) bool {
	if emit(w, &ProjectileLaunchEvent{Projectile: a, Player: a.owner}).Cancelled() || a.owner != nil && a.owner.closed.Load() {
		return false
	}
	if !w.spawn(a) {
		return false
	}
	if a.owner != nil && a.owner.loc.World == w && a.kind == TridentProjectile {
		a.owner.exchange(a.col)
	}
	return true
}

// aim turns it to where it flies.
func (a *Projectile) aim() {
	m := a.motion
	if m == (Vec3{}) {
		return
	}
	a.yaw = math.Atan2(m.X, m.Z) * 180 / math.Pi
	a.pitch = math.Atan2(m.Y, math.Hypot(m.X, m.Z)) * 180 / math.Pi
}

func (a *Projectile) metadata(proto int64) map[int64]types.MetadataProperty {
	m := a.body.metadata(proto)
	f := a.flags()
	switch a.kind {
	case ArrowProjectile:
		f |= number(a.Critical) << types.EntityMetadataFlags_CRITICAL
	case TridentProjectile:
		f |= number(a.item.NBT.GetListTag("ench").Len() > 0) << types.EntityMetadataFlags_ENCHANTED
	case PotionProjectile, LingeringProjectile:
		f |= number(a.kind == LingeringProjectile) << types.EntityMetadataFlags_LINGER
		m[types.EntityMetadataProperties_POTION_AUX_VALUE] = types.NewShortMetadataProperty(int64(a.item.Meta))
	}
	m[types.EntityMetadataProperties_FLAGS] = types.NewLongMetadataProperty(f)
	if a.owner != nil {
		m[types.EntityMetadataProperties_OWNER_EID] = types.NewLongMetadataProperty(a.owner.id)
	}
	return m
}

// shooter is the owner if they're still here.
func (a *Projectile) shooter() *Player {
	if o := a.owner; o != nil && o.in(a.w) && o.joined.Load() && !o.closed.Load() {
		return o
	}
	return nil
}

func (a *Projectile) tick() {
	a.age++
	if a.in != nil {
		if a.w.loaded(a.in.pos) == a.in.id {
			if a.stuck++; a.stuck > arrowLife && a.kind == ArrowProjectile {
				a.Remove()
				return
			}
			a.w.press(a.box())
			a.collect()
			if !a.removed {
				a.broadcast()
			}
			return
		}
		a.in = nil // the block is gone, so it falls again
	} else if a.age > projectileLife {
		a.Remove()
		return
	}
	a.slowDown()
	from, way := a.pos, a.motion
	hit, wall := a.w.RayBlock(from, Vec3{X: from.X + way.X, Y: from.Y + way.Y, Z: from.Z + way.Z})
	end := 1.0
	if wall {
		end = hit.t
	}
	e := &ProjectileHitEvent{Projectile: a}
	var thing strikable // a painting or an end crystal in the way
	if !a.spent {
		// The middle of the way, and half of it.
		a.w.playersNear(along(from, way, 0.5), max(math.Abs(way.X), math.Abs(way.Z))/2+2, func(p *Player) bool {
			if !p.touchable(a.w) || p == a.owner && a.age < 5 || slices.Contains(a.pierced, p.id) {
				return true
			}
			if t, _, ok := p.box().grow(0.3, 0.3, 0.3).ray(from, way); ok && t < end {
				end, e.Player, e.Mob = t, p, nil
			}
			return true
		})
		reach := math.Sqrt(way.X*way.X+way.Z*way.Z) + 4
		a.w.around(from, reach, func(o Entity) {
			if s, ok := o.(strikable); ok {
				if t, _, ok := s.get().box().ray(from, way); ok && t < end {
					end, thing, e.Player, e.Mob = t, s, nil, nil
				}
				return
			}
			m, ok := o.(*Mob)
			if !ok || !m.Alive() || slices.Contains(a.pierced, m.id) {
				return
			}
			if t, _, ok := m.box().grow(0.3, 0.3, 0.3).ray(from, way); ok && t < end {
				end, thing, e.Mob, e.Player = t, nil, m, nil
			}
		})
	}
	a.pos = along(from, way, end)
	if a.pos.Y < world.MinY-16 || a.w.chunks[blockAt(a.pos).Chunk()] == nil {
		a.Remove()
		return
	}
	a.changeColumn()
	a.aim()
	if thing != nil {
		if a.kind == WindChargeProjectile {
			a.windBurst(nil)
			a.Remove()
			return
		}
		thing.struck(a.shooter())
		if a.kind != TridentProjectile {
			a.Remove()
		}
		return
	}
	if e.Player == nil && e.Mob == nil {
		if !wall {
			a.broadcast()
			return
		}
		e.Block = &hit
	}
	e.At = a.pos
	if emit(a.w, e); !a.removed {
		a.land(e)
	}
	if !a.removed {
		a.changed()
		a.broadcast()
	}
}

// land is what happens when it hits something.
func (a *Projectile) land(e *ProjectileHitEvent) {
	w, at := a.w, blockAt(a.pos)
	someone := e.Block == nil
	speed := math.Hypot(a.motion.X, a.motion.Z)
	if someone {
		a.wound(e)
		if a.removed {
			return
		}
	}
	near := func(pk ...packet.Packet) { w.s.send(w.watching(at), pk...) }
	if !someone && e.Block.ID.Vanilla() == "bell" {
		w.ringBell(e.Block.Pos, e.Block.Face, a.shooter())
	}
	if !someone && a.fire > 0 {
		w.lightByShot(e.Block.Pos)
	}
	switch a.kind {
	case WindChargeProjectile:
		a.windBurst(e.Block)
	case ArrowProjectile, TridentProjectile:
		sound := types.LevelSoundEvent_BOW_HIT
		if a.kind == TridentProjectile {
			if sound = types.LevelSoundEvent_ITEM_TRIDENT_HIT_GROUND; someone {
				sound = types.LevelSoundEvent_ITEM_TRIDENT_HIT
			}
		}
		near(packet.LevelSoundEventPacket_NonActorSound(sound, a.pos, false, -1))
		if !someone {
			a.in, a.stuck, a.motion, a.spent = &stuckIn{e.Block.Pos, e.Block.ID}, 0, Vec3{}, false
			if a.Critical {
				a.Critical, a.dirty = false, true
			}
			near(packet.ActorEventPacket_Create(a.id, types.ActorEvent_ARROW_SHAKE, 7, nil))
			return
		}
		if a.kind == TridentProjectile { // it falls down in front of them
			a.spent, a.motion = true, Vec3{X: a.motion.X * -0.01, Y: a.motion.Y * -0.1, Z: a.motion.Z * -0.01}
			return
		}
		if a.Punch > 0 && speed > 0 {
			f := float64(a.Punch) * 0.6 / speed
			push := Vec3{X: a.motion.X * f, Y: 0.1, Z: a.motion.Z * f}
			if p := e.Player; p != nil && p.Alive() && p.hurtBy(a) {
				p.SetMotion(Vec3{X: p.motion.X + push.X, Y: p.motion.Y + push.Y, Z: p.motion.Z + push.Z})
			} else if m := e.Mob; m != nil && m.Alive() {
				m.SetMotion(Vec3{X: m.motion.X + push.X, Y: m.motion.Y + push.Y, Z: m.motion.Z + push.Z})
			}
		}
		if a.piercing > 0 {
			a.piercing--
			if e.Player != nil {
				a.pierced = append(a.pierced, e.Player.id)
			} else {
				a.pierced = append(a.pierced, e.Mob.id)
			}
			return
		}
	case SnowballProjectile:
		w.s.sendFor(w.watching(at), func(proto int64) (out []packet.Packet) {
			for range 6 {
				out = append(out, packet.LevelEventPacket_StandardParticle(types.ParticleIds_SNOWBALL_POOF, 0, a.pos, proto))
			}
			return out
		})
	case EggProjectile:
		egg := item.Must("egg", 1)
		w.s.sendFor(w.watching(at), func(proto int64) (out []packet.Packet) {
			i := networkItem(proto, egg)
			for range 6 {
				out = append(out, packet.LevelEventPacket_StandardParticle(types.ParticleIds_ITEM_BREAK, i.Id<<16|i.Meta, a.pos, proto))
			}
			return out
		})
	case PearlProjectile:
		a.Remove()
		a.pearl(e)
		return
	case XPBottleProjectile:
		a.splash(0x385dc6)
		w.DropXP(a.pos, 3+rand.IntN(9))
	case PotionProjectile, LingeringProjectile:
		a.potion(e)
	}
	a.Remove()
}

// hurtBy tells whether the last wound came from this projectile, so nothing has prevented it.
func (p *Player) hurtBy(a *Projectile) bool {
	return p.lastDamage != nil && p.lastDamage.Projectile == a
}

// force is the damage of a hit now.
func (a *Projectile) force() float64 {
	if a.kind != ArrowProjectile || a.Damage < 0 {
		return math.Ceil(a.Damage)
	}
	n := math.Ceil(math.Sqrt(dist2(a.motion, Vec3{})) * a.Damage)
	if a.Critical {
		n += float64(rand.IntN(int(n/2) + 2))
	}
	return n
}

func (a *Projectile) wound(e *ProjectileHitEvent) {
	n := a.force()
	if n < 0 {
		return
	}
	by := a.shooter()
	if m := e.Mob; m != nil {
		if m.hurt(&MobDamageEvent{Mob: m, Cause: ByProjectile, Attacker: by, Projectile: a, Amount: n, Knockback: knockback}) && a.fire > 0 {
			m.SetOnFire(5)
		}
		return
	}
	p := e.Player
	d := &PlayerDamageEvent{Player: p, Cause: ByProjectile, Base: n, Knockback: knockback, KnockbackLimit: knockback, Cooldown: hurtCooldown}
	if by != nil {
		d = p.hitBy(by, n, ByProjectile)
	}
	d.Projectile = a
	if a.owner != nil && a.owner != p && !p.s.Conf.PvP {
		d.Cancel()
	}
	if p.hurt(d) && a.fire > 0 && p.Alive() {
		p.SetOnFire(5)
	}
}

// pearl brings the thrower to where the ender pearl has landed.
func (a *Projectile) pearl(e *ProjectileHitEvent) {
	p := a.shooter()
	if p == nil || p.dead {
		return
	}
	to := Location{World: a.w, Pos: a.pos, Yaw: p.loc.Yaw, Pitch: p.loc.Pitch}
	if e.Block != nil { // not halfway into the wall
		switch x, _, z := e.Block.Face.Offset(); e.Block.Face {
		case block.Up:
		case block.Down:
			to.Pos.Y -= 1.85
		default:
			to.Pos.X += float64(x) * 0.31
			to.Pos.Z += float64(z) * 0.31
		}
	}
	show := func(at Vec3) {
		a.w.s.send(a.w.watching(blockAt(at)), packet.LevelEventPacket_Create(types.LevelEvent_PARTICLE_ENDERMAN_TELEPORT, 0, &at),
			packet.LevelEventPacket_Create(types.LevelEvent_SOUND_ENDERMAN_TELEPORT, 0, &at))
	}
	from := p.loc.Pos
	if !p.teleport(to, false) || !p.in(a.w) || p.closed.Load() {
		return
	}
	show(from)
	show(p.loc.Pos)
	p.Damage(5, ByFall)
}

func (a *Projectile) splash(color uint32) {
	at := a.pos
	a.w.s.send(a.w.watching(blockAt(at)), packet.LevelEventPacket_Create(types.LevelEvent_PARTICLE_SPLASH, int64(int32(0xff000000|color)), &at),
		packet.LevelSoundEventPacket_NonActorSound(types.LevelSoundEvent_GLASS, at, false, -1))
}

// mix is the colour of some effects together.
func mix(effects []effect.Effect) uint32 {
	var r, g, b, n uint32
	for _, e := range effects {
		l, c := uint32(e.Level()), e.Type.Color()
		r, g, b, n = r+l*(c>>16&255), g+l*(c>>8&255), b+l*(c&255), n+l
	}
	if n == 0 {
		return 0x385dc6
	}
	return r/n<<16 | g/n<<8 | b/n
}

func (a *Projectile) potion(e *ProjectileHitEvent) {
	w, effects := a.w, a.item.PotionEffects()
	a.splash(mix(effects))
	if len(effects) == 0 { // water
		at := blockAt(a.pos)
		if e.Block != nil {
			at = side(e.Block.Pos, e.Block.Face)
		}
		for _, q := range []world.BlockPos{at, at.Add(1, 0, 0), at.Add(-1, 0, 0), at.Add(0, 0, 1), at.Add(0, 0, -1)} {
			if n := w.loaded(q).Name(); n == "minecraft:fire" || n == "minecraft:soul_fire" {
				w.SetBlock(q, block.Air())
				w.Sound(q, types.LevelSoundEvent_EXTINGUISH_FIRE)
			} else if (n == "minecraft:campfire" || n == "minecraft:soul_campfire") && !w.loaded(q).Bit("extinguished") {
				w.lightCampfire(q, w.loaded(q), false)
			}
		}
	}
	if a.kind == LingeringProjectile {
		if len(effects) > 0 {
			w.SpawnCloud(a.pos, effects, 3, 600)
		}
		return
	}
	area := a.box().grow(4.125, 2.125, 4.125)
	share := func(eyes Vec3, hit bool) float64 {
		if hit {
			return 1
		}
		return 1 - Distance(eyes, a.pos)/4
	}
	for _, p := range w.here() {
		if !p.touchable(w) || !area.touches(p.box()) {
			continue
		}
		f := share(p.eyes(), p == e.Player)
		if f <= 0 {
			continue
		}
		if len(effects) == 0 {
			p.Extinguish()
		}
		for _, x := range effects {
			if x.Type.Instant() {
				p.applyPart(x, f)
			} else if x.Duration = int(math.Round(float64(x.Duration) * 0.75 * f)); x.Duration >= 20 {
				p.AddEffect(x)
			}
		}
	}
	w.around(a.pos, 6, func(o Entity) {
		if m, ok := o.(*Mob); ok && m.Alive() && area.touches(m.box()) {
			if f := share(Vec3{X: m.pos.X, Y: m.pos.Y + m.height*0.9, Z: m.pos.Z}, m == e.Mob); f > 0 {
				m.applyPart(effects, f, a.shooter())
			}
		}
	})
}

// applyPart is an instant effect that is weaker because it came from a distance.
func (p *Player) applyPart(e effect.Effect, f float64) {
	switch e.Type {
	case effect.InstantHealth:
		p.Heal(float64(int(4)<<min(e.Amplifier, 16))*f, HealEffect)
	case effect.InstantDamage:
		p.Damage(float64(int(6)<<min(e.Amplifier, 16))*f, ByMagic)
	default:
		p.apply(e)
	}
}

// collect lets a player near take an arrow or a trident out of the block.
func (a *Projectile) collect() {
	for _, p := range a.w.players {
		if !p.touchable(a.w) || !p.box().grow(1, 0.5, 1).touches(a.box()) {
			continue
		}
		s := a.item
		if a.kind == ArrowProjectile {
			s = item.Must("arrow", 1)
		}
		into := p.inv
		if p.offHand.Item(0).SameType(s) && p.offHand.Room(s) > 0 {
			into = p.offHand
		}
		e := &PlayerPickupProjectileEvent{Player: p, Projectile: a, Item: s}
		if into.Room(s) < s.Count && p.mode != Creative || a.Pickup == PickupNone || a.Pickup == PickupCreative && p.mode != Creative {
			e.Cancel()
		}
		if emit(p, e).Cancelled() || a.removed {
			continue
		}
		p.s.send(a.col.watching(), packet.TakeItemActorPacket_Create(p.id, a.id))
		p.exchange(a.col)
		a.Remove()
		if p.mode != Creative || a.kind == TridentProjectile {
			into.Add(e.Item)
		}
		return
	}
}

// ---- throwing and shooting

type thrown struct {
	kind  string
	speed float64
	wait  int64 // cooldown
}

var throwables = map[string]thrown{"minecraft:snowball": {SnowballProjectile, 1.5, 0}, "minecraft:egg": {EggProjectile, 1.5, 0}, "minecraft:blue_egg": {EggProjectile, 1.5, 0},
	"minecraft:wind_charge": {WindChargeProjectile, 1.5, 10},
	"minecraft:brown_egg":   {EggProjectile, 1.5, 0}, "minecraft:ender_pearl": {PearlProjectile, 1.5, 20}, "minecraft:experience_bottle": {XPBottleProjectile, 0.7, 0},
	"minecraft:splash_potion": {PotionProjectile, 0.5, 0}, "minecraft:lingering_potion": {LingeringProjectile, 0.5, 0}}

// throwHeld throws what is in the hand, if it's something for that.
func (p *Player) throwHeld() (done bool) {
	s := p.HeldItem()
	t, ok := throwables[s.Name]
	if !ok {
		return false
	}
	d, w := p.loc.Direction(), p.loc.World
	at := p.eyes()
	a := w.Launch(t.kind, p, at, Vec3{X: d.X * t.speed, Y: d.Y * t.speed, Z: d.Z * t.speed}, s.WithCount(1))
	if a == nil {
		p.view.correctHand()
		return true
	}
	w.s.send(w.watching(blockAt(at)), packet.LevelSoundEventPacket_Create(types.LevelSoundEvent_THROW, at, -1, "minecraft:player", false, false, -1, nil))
	if t.wait > 0 {
		p.SetCooldown(s.Name, t.wait)
	}
	if p.mode != Creative && p.HeldItem().Equal(s) {
		p.SetHeldItem(s.WithCount(s.Count - 1))
	}
	return true
}

// drawn tells whether the item does something when the player lets go of it.
func drawn(s item.Stack) bool {
	return s.Name == "minecraft:bow" || s.Name == "minecraft:trident" || s.Name == "minecraft:crossbow"
}

// quiver prefers offhand ammunition. Only a crossbow can use a rocket.
func (p *Player) quiver() (from *Inventory, slot int) {
	if p.HeldItem().Name == "minecraft:crossbow" && p.offHand.Item(0).Name == "minecraft:firework_rocket" {
		return p.offHand, 0
	}
	arrow := item.Must("arrow", 1)
	for _, inv := range []*Inventory{p.offHand, p.inv} {
		if i := inv.First(arrow); i >= 0 {
			return inv, i
		}
	}
	return nil, -1
}

func (p *Player) canDraw(s item.Stack) bool {
	if s.Name == "minecraft:trident" {
		return s.Damage() < 250
	}
	from, _ := p.quiver()
	return from != nil || p.mode == Creative
}

// release is when the player lets go of a drawn bow.
func (p *Player) release() {
	s, ticks := p.HeldItem(), p.now-p.usingSince
	was := p.using && drawn(p.usingItem) && s.SameType(p.usingItem) && !p.dead && p.mode != Spectator
	p.stopUsing()
	if was && s.Name == "minecraft:crossbow" {
		p.loadCrossbow(s, ticks)
		return
	}
	if !was || !p.canDraw(s) {
		return
	}
	d, w, at := p.loc.Direction(), p.loc.World, p.eyes()
	pull := float64(ticks) / 20
	force := math.Min((pull*pull+pull*2)/3, 1)
	times := func(f float64) Vec3 { return Vec3{X: d.X * f, Y: d.Y * f, Z: d.Z * f} }
	// Include short draws and cancelled launches. The client may already have used the ammunition.
	p.view.correctHand()
	if s.Name == "minecraft:trident" {
		if ticks < 14 {
			return
		}
		one := s.WithCount(1)
		if p.mode != Creative {
			one = one.Wear(1)
		}
		a := w.newProjectile(TridentProjectile, p, at, times(force*2.4), one)
		if p.mode == Creative {
			a.Pickup = PickupCreative
		}
		if one.Empty() || !w.launch(a) {
			return
		}
		w.s.send(w.watching(blockAt(at)), packet.LevelSoundEventPacket_NonActorSound(types.LevelSoundEvent_ITEM_TRIDENT_THROW, at, false, -1))
		if p.mode != Creative && p.HeldItem().Equal(s) {
			p.SetHeldItem(s.WithCount(s.Count - 1))
		}
		return
	}
	if from, slot := p.quiver(); from != nil {
		p.view.correct(from, slot)
	}
	a := w.newProjectile(ArrowProjectile, p, at, times(force*3), item.Must("arrow", 1))
	a.Critical = force >= 1
	if l := s.Enchantment(item.Power); l > 0 {
		a.Damage += float64(l+1) / 2
	}
	a.Punch = s.Enchantment(item.Punch)
	if s.Enchantment(item.Flame) > 0 {
		a.fire = projectileLife
	}
	endless := s.Enchantment(item.Infinity) > 0
	if endless || p.mode == Creative {
		a.Pickup = PickupCreative
	}
	e := &PlayerShootBowEvent{Player: p, Bow: s, Arrow: a}
	if force < 0.1 || ticks < 5 {
		e.Cancel()
	}
	if emit(p, e).Cancelled() || p.closed.Load() || p.loc.World != w || !w.launch(a) {
		return
	}
	w.s.send(w.watching(blockAt(at)), packet.LevelSoundEventPacket_NonActorSound(types.LevelSoundEvent_BOW, at, false, -1))
	if p.mode == Creative {
		return
	}
	if from, i := p.quiver(); from != nil && !endless {
		x := from.Item(i)
		from.SetItem(i, x.WithCount(x.Count-1))
	}
	if p.HeldItem().Equal(s) {
		p.wearHeld(s.Wear(1))
	}
}

// ---- saving

func loadArrow(w *World, t *nbt.Compound, at Location) Entity {
	motion, _ := vecTag(t, "Motion")
	a := w.newProjectile(ArrowProjectile, nil, at.Pos, motion, item.Must("arrow", 1))
	a.piercing = int(min(4, max(0, t.GetByte("PiercingLevel"))))
	a.yaw, a.pitch = at.Yaw, at.Pitch
	a.sentYaw, a.sentPitch = a.yaw, a.pitch
	a.Pickup, a.Critical, a.stuck = Pickup(t.GetByte("pickup", int64(PickupAny))), t.GetByte("crit") != 0, int(t.GetShort("life"))
	if d := t.GetDouble("damage", 2); finite(d) {
		a.Damage = d
	}
	a.stick(t)
	return a
}

func loadTrident(w *World, t *nbt.Compound, at Location) Entity {
	s, _, err := item.Load(t.GetCompoundTag("Trident"))
	if err != nil || s.Empty() {
		return nil
	}
	motion, _ := vecTag(t, "Motion")
	a := w.newProjectile(TridentProjectile, nil, at.Pos, motion, s)
	a.yaw, a.pitch = at.Yaw, at.Pitch
	a.sentYaw, a.sentPitch = a.yaw, a.pitch
	if t.GetByte("isCreative") != 0 {
		a.Pickup = PickupCreative
	}
	a.stick(t)
	return a
}

// stick remembers the block that it's in.
func (a *Projectile) stick(t *nbt.Compound) {
	l := t.GetListTag("StuckToBlockPos")
	if l.Len() != 3 {
		return
	}
	var v [3]int32
	for i, x := range l.Values {
		n, _ := nbt.Number(x)
		v[i] = int32(n)
	}
	pos := world.BlockPos{X: v[0], Y: v[1], Z: v[2]}
	if id := a.w.loaded(pos); id != block.Missing && id != block.Air() && dist2(middle(pos), a.pos) < 9 {
		a.in = &stuckIn{pos, id}
	}
}

func (a *Projectile) save() *nbt.Compound {
	t := a.body.save()
	if t == nil {
		return nil
	}
	t.SetByte("pickup", int64(a.Pickup)).SetByte("crit", number(a.Critical)).SetShort("life", int64(a.stuck)).SetDouble("damage", a.Damage)
	if a.kind == ArrowProjectile && a.piercing > 0 {
		t.SetByte("PiercingLevel", int64(a.piercing))
	}
	if a.kind == TridentProjectile {
		t.SetTag("Trident", a.item.Save(-1)).SetByte("isCreative", number(a.Pickup == PickupCreative))
	}
	if t.Remove("StuckToBlockPos"); a.in != nil {
		p := a.in.pos
		t.SetTag("StuckToBlockPos", nbt.NewList(nbt.Int(p.X), nbt.Int(p.Y), nbt.Int(p.Z)))
	}
	return t
}

// ---- clouds of lingering potions

// Cloud is the smoke of a lingering potion. It isn't saved.
type Cloud struct {
	body
	Effects []effect.Effect
	radius  float64
	shrink  float64 // per tick
	age     int
	life    int
	victims map[int64]int // until when they're left alone
}

// SpawnCloud makes a cloud that gives effects to those who stand in it. It becomes smaller until it's gone.
func (w *World) SpawnCloud(at Vec3, effects []effect.Effect, radius float64, ticks int) *Cloud {
	c := &Cloud{body: w.newBody("minecraft:area_effect_cloud", "", Location{Pos: at}, 2*radius, 0.5, 0, 0), Effects: effects, radius: radius, life: ticks, victims: map[int64]int{}}
	if ticks <= 0 || !(radius > 0) || radius > 100 {
		return nil
	}
	c.shrink = radius / float64(ticks)
	if !w.spawn(c) {
		return nil
	}
	return c
}

func (c *Cloud) metadata(proto int64) map[int64]types.MetadataProperty {
	m := c.body.metadata(proto)
	float := func(k int64, v float64) { m[k] = types.NewFloatMetadataProperty(v) }
	int := func(k, v int64) { m[k] = types.NewIntMetadataProperty(v) }
	float(types.EntityMetadataProperties_AREA_EFFECT_CLOUD_RADIUS, c.radius)
	int(types.EntityMetadataProperties_POTION_COLOR, int64(int32(0xff000000|mix(c.Effects))))
	m[types.EntityMetadataProperties_POTION_AMBIENT] = types.NewByteMetadataProperty(0)
	// The client would do things by itself with these.
	int(types.EntityMetadataProperties_AREA_EFFECT_CLOUD_DURATION, -1)
	float(types.EntityMetadataProperties_AREA_EFFECT_CLOUD_RADIUS_CHANGE_ON_PICKUP, 0)
	float(types.EntityMetadataProperties_AREA_EFFECT_CLOUD_RADIUS_PER_TICK, 0)
	int(types.EntityMetadataProperties_AREA_EFFECT_CLOUD_SPAWN_TIME, 0)
	float(types.EntityMetadataProperties_AREA_EFFECT_CLOUD_PICKUP_COUNT, 0)
	int(types.EntityMetadataProperties_AREA_EFFECT_CLOUD_WAITING, 0)
	return m
}

func (c *Cloud) tick() {
	c.age++
	c.radius -= c.shrink
	if c.radius < 0.5 || c.age > c.life {
		c.Remove()
		return
	}
	c.width = 2 * c.radius
	if c.age%10 == 0 {
		for id, until := range c.victims {
			if c.age >= until {
				delete(c.victims, id)
			}
		}
		in := func(id int64, at Vec3, b box) bool {
			_, had := c.victims[id]
			return !had && c.radius >= 0.5 && math.Hypot(at.X-c.pos.X, at.Z-c.pos.Z) <= c.radius && c.box().touches(b)
		}
		for _, p := range c.w.here() {
			if !p.touchable(c.w) || !in(p.id, p.loc.Pos, p.box()) {
				continue
			}
			for _, x := range c.Effects {
				if x.Type.Instant() {
					p.applyPart(x, 0.5)
				} else {
					x.Duration = max(1, x.Duration/4)
					p.AddEffect(x)
				}
			}
			c.victims[p.id], c.radius = c.age+40, c.radius-0.5
		}
		c.w.around(c.pos, c.radius+1, func(o Entity) {
			if m, ok := o.(*Mob); ok && m.Alive() && in(m.id, m.pos, m.box()) {
				m.applyPart(c.Effects, 0.5, nil)
				c.victims[m.id], c.radius = c.age+40, c.radius-0.5
			}
		})
		c.dirty = true
	}
	c.broadcast()
}

// ---- things that start with an item

// spawnEgg puts a mob down where the player clicks.
func (p *Player) spawnEgg(clicked world.BlockPos, face block.Face) (done bool) {
	s := p.HeldItem()
	kind, ok := strings.CutSuffix(s.Name, "_spawn_egg")
	if !ok {
		return false
	}
	w, at := p.loc.World, side(clicked, face)
	if id := w.loaded(clicked); id.Replaceable() {
		at = clicked
	}
	if w.loaded(at) == block.Missing || p.mode == Spectator {
		return true
	}
	v := middle(at)
	v.Y = float64(at.Y)
	m := w.SpawnMob(kind, Location{Pos: v, Yaw: rand.Float64() * 360})
	if m == nil {
		return true
	}
	if n := s.CustomName(); n != "" {
		m.SetNameTag(n)
	}
	if p.mode != Creative && p.HeldItem().Equal(s) {
		p.SetHeldItem(s.WithCount(s.Count - 1))
	}
	return true
}
