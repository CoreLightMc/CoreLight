package server

import (
	"math"
	"math/rand/v2"
	"strings"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// Cause is why a player loses health.
type Cause int

const (
	ByCustom Cause = iota // plugins
	ByContact
	ByAttack
	ByProjectile
	BySuffocation
	ByFall
	ByFire
	ByFireTick // burning on
	ByLava
	ByDrowning
	ByExplosion
	ByVoid
	BySuicide // also /kill; nothing protects from it
	ByMagic
	ByStarvation
	ByFallingBlock
)

var causeNames = [...]string{"custom", "contact", "attack", "projectile", "suffocation", "fall", "fire", "burning", "lava", "drowning", "explosion", "void",
	"suicide", "magic", "starvation", "falling block"}

func (c Cause) String() string { return causeNames[c] }

// armorHelps tells whether armour protects from it.
func (c Cause) armorHelps() bool {
	switch c {
	case ByFireTick, BySuffocation, ByDrowning, ByStarvation, ByFall, ByVoid, ByMagic, BySuicide:
		return false
	}
	return true
}

func (c Cause) hot() bool { return c == ByFire || c == ByFireTick || c == ByLava }

// Modifier is something that makes damage bigger or smaller.
type Modifier int

const (
	ModStrength Modifier = iota
	ModWeakness
	ModWeapon // enchantments of the weapon
	ModCritical
	ModCooldown // what the last hit has already taken
	ModArmor
	ModResistance
	ModArmorEnchantments
	ModAbsorption
	ModTotem
	modifierCount
)

const (
	knockback    = 0.4
	hurtCooldown = 10 // ticks
	fullAir      = 300
)

// PlayerDamageEvent is called before a player loses health.
type PlayerDamageEvent struct {
	Cancellable
	Player         *Player
	Cause          Cause
	Attacker       *Player     // nil if nobody did it
	Projectile     *Projectile // what has hit the player, or nil
	Base           float64     // without the modifiers
	Modifiers      [modifierCount]float64
	Knockback      float64 // how hard the attacker pushes
	KnockbackLimit float64 // how fast it can throw the player up
	Cooldown       int     // ticks in which only stronger hits count
}

// Final is what the player loses.
func (e *PlayerDamageEvent) Final() float64 {
	sum := e.Base
	for _, m := range e.Modifiers {
		sum += m
	}
	return math.Max(0, sum)
}

// HealCause is why a player gets health back.
type HealCause int

const (
	HealCustom HealCause = iota // plugins
	HealFull                    // the player has eaten enough
	HealEffect
)

// ---- what a player can take

// gone tells whether the player is dead and the body has disappeared.
func (p *Player) gone() bool { return p.dead && p.now >= p.deadAt+20 }

// Alive tells whether the player isn't dead. A dead player waits on the death screen.
func (p *Player) Alive() bool { return !p.dead }

// Health is the player's life; two are one heart.
func (p *Player) Health() float64 { return p.health }

// MaxHealth is the health of a player without wounds.
func (p *Player) MaxHealth() float64 { return p.maxHealth }

// SetHealth changes the health at once, without the protection of armour. With 0 the player dies.
func (p *Player) SetHealth(v float64) {
	if p.dead || math.IsNaN(v) {
		return
	}
	p.health, p.dirtyAttributes = math.Min(v, p.maxHealth), true
	if p.health <= 0 {
		p.die()
	}
}

// SetMaxHealth changes how much health the player can have.
func (p *Player) SetMaxHealth(v float64) {
	p.maxHealth = math.Max(1, v)
	p.health, p.dirtyAttributes = math.Min(p.health, p.maxHealth), true
}

// Absorption is extra health from golden apples, the yellow hearts.
func (p *Player) Absorption() float64 { return p.absorption }

// SetAbsorption changes the extra health.
func (p *Player) SetAbsorption(v float64) { p.absorption, p.dirtyAttributes = math.Max(0, v), true }

// Heal gives health back.
func (p *Player) Heal(amount float64, cause HealCause) bool {
	if p.dead || amount <= 0 || p.health >= p.maxHealth {
		return false
	}
	e := emit(p, &PlayerHealEvent{Player: p, Amount: amount, Cause: cause})
	if e.Cancelled() {
		return false
	}
	p.SetHealth(p.health + e.Amount)
	return true
}

// Damage hurts the player. Armour, effects and plugins may make it less. It returns whether it had any effect.
func (p *Player) Damage(amount float64, cause Cause) bool {
	return p.hurt(&PlayerDamageEvent{Player: p, Cause: cause, Base: amount, Cooldown: hurtCooldown})
}

// DamageBy is Damage by another player, with everything that belongs to it: knockback, thorns and the message.
func (p *Player) DamageBy(attacker *Player, amount float64, cause Cause) bool {
	return p.hurt(p.hitBy(attacker, amount, cause))
}

func (p *Player) hitBy(attacker *Player, amount float64, cause Cause) *PlayerDamageEvent {
	e := &PlayerDamageEvent{Player: p, Attacker: attacker, Cause: cause, Base: amount, Knockback: knockback, KnockbackLimit: knockback, Cooldown: hurtCooldown}
	if x, ok := attacker.effects[effect.Strength]; ok && cause == ByAttack {
		e.Modifiers[ModStrength] = amount * 0.3 * float64(x.Level())
	}
	if x, ok := attacker.effects[effect.Weakness]; ok && cause == ByAttack {
		e.Modifiers[ModWeakness] = -amount * 0.2 * float64(x.Level())
	}
	return e
}

// Kill ends the player's life. Only a plugin can prevent it.
func (p *Player) Kill() bool { return p.Damage(p.maxHealth+p.absorption+1000, BySuicide) }

func (p *Player) hurt(e *PlayerDamageEvent) bool {
	p.mine()
	if p.dead || !p.joined.Load() || p.closed.Load() || math.IsNaN(e.Base) {
		return false
	}
	if e.Cause != BySuicide {
		_, cold := p.effects[effect.FireResistance]
		if p.mode == Creative || p.mode == Spectator || p.safeTicks > 0 || cold && e.Cause.hot() || p.allowFlight && e.Cause == ByFall {
			e.Cancel()
		}
		p.protect(e)
	}
	attacker := e.Attacker
	if emit(p, e).Cancelled() || p.dead || p.closed.Load() || attacker != nil && attacker.closed.Load() {
		return false
	}
	final := e.Final()
	p.lastDamage, p.lastBase = e, e.Base
	if final > 0 && p.has(effect.Infested) {
		p.loc.World.infest(p.loc.Pos)
	}
	if p.hurtTicks <= 0 {
		p.hurtTicks = e.Cooldown
		if a := e.Projectile; a != nil {
			p.push(a.motion.X, a.motion.Z, e.Knockback, e.KnockbackLimit)
		} else if attacker != nil {
			from := attacker.loc.Pos
			p.push(p.loc.Pos.X-from.X, p.loc.Pos.Z-from.Z, e.Knockback, e.KnockbackLimit)
		}
		if final < p.health {
			p.s.send(append(p.Viewers(), p), packet.ActorEventPacket_Create(p.id, types.ActorEvent_HURT_ANIMATION, 0, nil))
		}
	}
	p.WakeUp()
	p.SetHealth(p.health - final)
	if p.dead {
		return true
	}
	p.SetAbsorption(p.absorption + e.Modifiers[ModAbsorption])
	if e.Modifiers[ModTotem] < 0 {
		p.useTotem()
	}
	if e.Cause.armorHelps() {
		p.wearArmor(max(1, int(e.Base/4)))
	}
	if attacker != nil && (e.Cause == ByAttack || e.Cause == ByProjectile) {
		p.sting(attacker)
	}
	p.exhaust(0.1, ExhaustDamage)
	return true
}

// protect works out what is left of the damage.
func (p *Player) protect(e *PlayerDamageEvent) {
	m := &e.Modifiers
	if p.hurtTicks > 0 {
		if p.lastBase >= e.Base {
			e.Cancel()
		}
		m[ModCooldown] = -p.lastBase
	}
	if e.Cause.armorHelps() {
		points := 0
		for _, s := range p.armor.Items() {
			points += s.ArmorPoints()
		}
		armor := math.Min(1, float64(points)*0.04)
		if e.Cause == ByAttack && e.Attacker != nil && e.Attacker.in(p.loc.World) {
			if weapon := e.Attacker.HeldItem(); weapon.Name == "minecraft:mace" {
				armor *= 1 - 0.15*float64(min(4, max(0, weapon.Enchantment(item.Breach))))
			}
		}
		m[ModArmor] = -e.Final() * armor
	}
	if x, ok := p.effects[effect.Resistance]; ok && e.Cause != ByVoid {
		m[ModResistance] = -e.Final() * math.Min(1, 0.2*float64(x.Level()))
	}
	total := 0.0
	for _, s := range p.armor.Items() {
		total += protection(s, e.Cause)
	}
	if total > 0 {
		luck := 0.5 + rand.Float64()/2
		m[ModArmorEnchantments] = -e.Final() * math.Min(math.Ceil(math.Min(total, 25)*luck), 20) * 0.04
	}
	m[ModAbsorption] = -math.Min(p.absorption, e.Final())
	if e.Cause != ByVoid && (isTotem(p.HeldItem()) || isTotem(p.offHand.Item(0))) {
		if left := p.health - e.Final() - 1; left <= -1 {
			m[ModTotem] = left
		}
	}
}

func protection(s item.Stack, c Cause) (sum float64) {
	add := func(id int, factor float64, helps bool) {
		if l := s.Enchantment(id); l > 0 && helps {
			sum += math.Floor(float64(6+l*l) * factor / 3)
		}
	}
	if s.ArmorPoints() == 0 {
		return 0
	}
	add(item.Protection, 0.75, true)
	add(item.FireProtection, 1.25, c.hot())
	add(item.FeatherFalling, 2.5, c == ByFall)
	add(item.BlastProtection, 1.5, c == ByExplosion)
	add(item.ProjectileProtection, 1.5, c == ByProjectile)
	return sum
}

func isTotem(s item.Stack) bool { return s.Name == "minecraft:totem_of_undying" }

// useTotem is what happens when a totem has saved the player.
func (p *Player) useTotem() {
	p.ClearEffects()
	p.AddEffect(effect.Effect{Type: effect.Regeneration, Duration: 800, Amplifier: 1})
	p.AddEffect(effect.Effect{Type: effect.FireResistance, Duration: 800, Amplifier: 1})
	p.AddEffect(effect.Effect{Type: effect.Absorption, Duration: 100, Amplifier: 1})
	p.s.send(append(p.Viewers(), p), packet.ActorEventPacket_Create(p.id, types.ActorEvent_CONSUME_TOTEM, 0, nil),
		packet.LevelEventPacket_Create(types.LevelEvent_SOUND_TOTEM, 0, new(p.loc.Pos)))
	if s := p.HeldItem(); isTotem(s) {
		p.SetHeldItem(s.WithCount(s.Count - 1))
	} else if s := p.offHand.Item(0); isTotem(s) {
		p.offHand.SetItem(0, s.WithCount(s.Count-1))
	}
}

func (p *Player) wearArmor(amount int) {
	for i, s := range p.armor.Items() {
		if s.ArmorPoints() > 0 {
			p.wearPiece(i, s, amount)
		}
	}
}

func (p *Player) wearPiece(slot int, s item.Stack, amount int) {
	worn := s.Wear(amount)
	if worn.Equal(s) {
		return
	}
	p.armor.SetItem(slot, worn)
	if worn.Empty() {
		p.sound(types.LevelSoundEvent_BREAK, -1)
	}
}

// sting is the enchantment Thorns.
func (p *Player) sting(attacker *Player) {
	damage := 0
	for i, s := range p.armor.Items() {
		l := s.Enchantment(item.Thorns)
		if l == 0 || s.ArmorPoints() == 0 {
			continue
		}
		wear := 1
		if rand.IntN(100) < l*15 {
			if wear = 3; l > 10 {
				damage += l - 10
			} else {
				damage += 1 + rand.IntN(4)
			}
		}
		p.wearPiece(i, s, wear)
	}
	if damage > 0 && attacker.Alive() {
		e := attacker.hitBy(p, float64(damage), ByMagic)
		attacker.hurt(e)
	}
}

// sound is a sound from the player that everyone nearby hears.
func (p *Player) sound(name string, extra int64) {
	at := Vec3{X: p.loc.Pos.X, Y: p.loc.Pos.Y + 0.9, Z: p.loc.Pos.Z}
	p.s.send(append(p.Viewers(), p), packet.LevelSoundEventPacket_NonActorSound(name, at, false, extra))
}

// ---- motion

// push throws the player in a direction, like a hit does.
func (p *Player) push(x, z, force, limit float64) {
	d := math.Sqrt(x*x + z*z)
	if d == 0 || force == 0 {
		return
	}
	p.SetMotion(Vec3{X: p.motion.X/2 + x/d*force, Y: math.Min(p.motion.Y/2+force, limit), Z: p.motion.Z/2 + z/d*force})
}

// Knock pushes the player away from a point. The force of a normal hit is 0.4.
func (p *Player) Knock(from Vec3, force float64) {
	p.push(p.loc.Pos.X-from.X, p.loc.Pos.Z-from.Z, force, knockback)
}

// SetMotion gives the player a speed in blocks per tick.
func (p *Player) SetMotion(v Vec3) {
	if !finite(v.X, v.Y, v.Z) || p.dead {
		return
	}
	e := emit(p, &PlayerMotionEvent{Player: p, Motion: v})
	if e.Cancelled() {
		return
	}
	p.motion = e.Motion
	p.s.send(append(p.Viewers(), p), packet.SetActorMotionPacket_Create(p.id, e.Motion, 0))
}

// ---- fighting

func (p *Player) clickEntity(d *types.UseItemOnEntityTransactionData) {
	var target *Player
	for o := range p.seen {
		if o.id == d.ActorRuntimeId {
			target = o
		}
	}
	if e := p.loc.World.entities[d.ActorRuntimeId]; e != nil {
		if d.ActionType != types.UseItemOnEntityTransactionData_ACTION_ATTACK && d.ActionType != types.UseItemOnEntityTransactionData_ACTION_INTERACT {
			return
		}
		p.touchEntity(e, d.ActionType == types.UseItemOnEntityTransactionData_ACTION_ATTACK)
		return
	}
	if target == nil || !target.Online() || target.loc.World != p.loc.World {
		return
	}
	switch d.ActionType {
	case types.UseItemOnEntityTransactionData_ACTION_INTERACT:
		if p.mode != Spectator && p.canReach(target.loc.Pos) {
			emit(p, &PlayerInteractPlayerEvent{Player: p, Target: target, Item: p.HeldItem()})
		}
	case types.UseItemOnEntityTransactionData_ACTION_ATTACK:
		p.Attack(target)
	}
}

// touchEntity is a click on something that isn't a player.
func (p *Player) touchEntity(e Entity, attack bool) {
	b := e.get()
	if _, ok := b.col.viewers[p]; !ok || p.dead || p.mode == Spectator || !p.canReach(b.pos) && !p.canReach(Vec3{X: b.pos.X, Y: b.pos.Y + b.height, Z: b.pos.Z}) {
		return
	}
	n, _ := e.(*NPC)
	if n != nil {
		// Some clients send both a click and a hit, and go on while the button is down.
		if p.lastTouched == b.id && p.now-p.touchedAt < 5 {
			p.touchedAt = p.now
			return
		}
		p.lastTouched, p.touchedAt = b.id, p.now
	}
	if emit(p, &PlayerClickEntityEvent{Player: p, Entity: e, Attack: attack, Item: p.HeldItem()}).Cancelled() || b.removed || p.closed.Load() {
		return
	}
	if n != nil && n.OnClick != nil {
		p.s.callback("click on an NPC", n.OnClick, func() { n.OnClick(p) })
	}
	switch e := e.(type) {
	case *Mob:
		if attack {
			p.AttackMob(e)
		} else {
			p.nameEntity(e)
		}
	case strikable:
		if attack && p.mode != Adventure {
			e.struck(p)
		}
	}
}

// canReach tells whether someone at a place is near enough and not behind the player.
func (p *Player) canReach(v Vec3) bool {
	eye := offset(p.loc.Pos)
	if Distance(eye, v) > 8 {
		return false
	}
	yaw, pitch := p.loc.Yaw*math.Pi/180, p.loc.Pitch*math.Pi/180
	x, y, z := -math.Sin(yaw)*math.Cos(pitch), -math.Sin(pitch), math.Cos(yaw)*math.Cos(pitch)
	return x*(v.X-eye.X)+y*(v.Y-eye.Y)+z*(v.Z-eye.Z) >= -math.Sqrt(3)/2
}

// Attack hits another player with the item in the hand.
func (p *Player) Attack(target *Player) bool {
	if target == p || target.dead || p.dead || p.mode == Spectator {
		return false
	}
	held := p.HeldItem()
	e := target.hitBy(p, held.AttackDamage(), ByAttack)
	if !p.s.Conf.PvP || !p.canReach(target.loc.Pos) {
		e.Cancel()
	}
	if l := held.Enchantment(item.Sharpness); l > 0 {
		e.Modifiers[ModWeapon] = 0.5 * float64(l+1)
	}
	smash := p.smashDamage(held)
	if smash > 0 {
		e.Base += smash
	} else if p.criticalHit() {
		e.Modifiers[ModCritical] = e.Final() / 2
	}
	hit := target.hurt(e)
	p.swing()
	if !hit {
		target.sound(types.LevelSoundEvent_ATTACK_NODAMAGE, -1)
		return false
	}
	if smash > 0 {
		p.smash(held, target.loc.Pos, target.onGround, target.id)
	} else {
		target.sound(types.LevelSoundEvent_ATTACK_STRONG, -1)
	}
	show := append(target.Viewers(), target)
	if e.Modifiers[ModCritical] > 0 {
		p.s.send(show, packet.AnimatePacket_Create(target.id, packet.AnimatePacket_ACTION_CRITICAL_HIT, 55, nil, types.HandSlot_MAINHAND))
	}
	if e.Modifiers[ModWeapon] > 0 {
		p.s.send(show, packet.AnimatePacket_Create(target.id, packet.AnimatePacket_ACTION_MAGICAL_CRITICAL_HIT, 15, nil, types.HandSlot_MAINHAND))
	}
	if l := held.Enchantment(item.FireAspect); l > 0 && target.Alive() {
		target.SetOnFire(l * 4)
	}
	if l := held.Enchantment(item.Knockback); l > 0 && target.Alive() {
		target.Knock(p.loc.Pos, float64(l)*0.5)
	}
	if p.Alive() && p.HeldItem().Equal(held) && p.mode != Creative { // thorns may have killed the player, or a plugin has changed the item
		if worn := held.WearByAttack(); !worn.Equal(held) {
			p.wearHeld(worn)
		}
	}
	p.exhaust(0.1, ExhaustAttack)
	return true
}

// criticalHit tells whether a hit now is stronger because the player is falling.
func (p *Player) criticalHit() bool {
	return !p.sprinting && !p.flying && p.fallen > 0 && !p.has(effect.Blindness) && !p.underwater()
}

// ---- death

func (p *Player) die() {
	p.windLift = false
	p.dead, p.deadAt, p.health = true, p.now, 0
	p.loc.World.onEffectDeath(p.loc.Pos, p.effects)
	p.stopBreaking()
	p.stopUsing()
	p.view.close()
	p.emptyHands()
	e := &PlayerDeathEvent{Player: p, XP: min(100, 7*p.level), Message: p.deathMessage()}
	if d := p.lastDamage; d != nil {
		e.Cause, e.Killer = d.Cause, d.Attacker
	}
	e.ScreenMessage = e.Message
	bags := []*Inventory{p.inv, p.armor, p.offHand}
	for _, inv := range bags {
		for _, s := range inv.Items() {
			if !s.Empty() && !s.KeptOnDeath() && s.Enchantment(item.Vanishing) == 0 {
				e.Drops = append(e.Drops, s)
			}
		}
	}
	emit(p, e)
	if !e.KeepInventory {
		for _, inv := range bags {
			for i, s := range inv.Items() {
				if !s.Empty() && !s.KeptOnDeath() {
					inv.SetItem(i, item.Stack{})
				}
			}
		}
		for _, s := range e.Drops {
			p.loc.World.DropItem(Vec3{X: p.loc.Pos.X, Y: p.loc.Pos.Y + 0.5, Z: p.loc.Pos.Z}, s, nil)
		}
		p.exchange(p.loc.World.chunks[blockAt(p.loc.Pos).Chunk()])
	}
	if !e.KeepXP {
		p.loc.World.DropXP(p.loc.Pos, e.XP)
		p.setXP(0, 0)
	}
	if e.Message != "" {
		p.s.Broadcast(e.Message)
	}
	p.s.send(append(p.Viewers(), p), packet.ActorEventPacket_Create(p.id, types.ActorEvent_DEATH_ANIMATION, 0, nil))
	p.sendAttributes()
	if p.closed.Load() {
		return
	}
	p.Send(packet.RespawnPacket_Create(offset(p.spawnPos()), packet.RespawnPacket_SEARCHING_FOR_SPAWN, p.id),
		packet.DeathInfoPacket_Create(e.ScreenMessage, nil))
}

func (p *Player) deathMessage() string {
	d := p.lastDamage
	text := "died"
	if d != nil {
		if d.Attacker != nil && (d.Cause == ByAttack || d.Cause == ByProjectile || d.Cause == ByExplosion) {
			how := map[Cause]string{ByAttack: "was slain by ", ByProjectile: "was shot by ", ByExplosion: "was blown up by "}[d.Cause]
			return p.DisplayName() + " " + how + d.Attacker.DisplayName()
		}
		switch d.Cause {
		case ByVoid:
			text = "fell out of the world"
		case ByFall:
			if text = "hit the ground too hard"; d.Final() > 2 {
				text = "fell from a high place"
			}
		case BySuffocation:
			text = "suffocated in a wall"
		case ByLava:
			text = "tried to swim in lava"
		case ByFire:
			text = "went up in flames"
		case ByFireTick:
			text = "burned to death"
		case ByDrowning:
			text = "drowned"
		case ByExplosion:
			text = "blew up"
		case ByMagic:
			text = "was killed by magic"
		case ByStarvation:
			text = "starved to death"
		case ByContact:
			text = "was pricked to death"
		case ByFallingBlock:
			text = "was squashed by a falling block"
		}
	}
	return p.DisplayName() + " " + text
}

func (p *Player) spawnPoint() Location {
	if p.respawnAt != nil && p.respawnAt.World != nil && !p.respawnAt.World.closed.Load() {
		return *p.respawnAt
	}
	return p.s.defaultWorld.SpawnLocation()
}

// spawnPos is where the client may already show the spawn. If that's in another world, it's here.
func (p *Player) spawnPos() Vec3 {
	switch l := p.spawnPoint(); {
	case l.World != p.loc.World:
		return p.loc.Pos
	case l.spawn:
		return l.World.SafeSpawn().Pos
	default:
		return l.Pos
	}
}

// SetSpawn changes where the player comes back after death. With nil it's the spawn of the first world.
func (p *Player) SetSpawn(l *Location) { p.respawnAt = l }

// Respawn brings a dead player back.
func (p *Player) Respawn() {
	if !p.dead || p.closed.Load() {
		return
	}
	e := emit(p, &PlayerRespawnEvent{Player: p, To: p.spawnPoint()})
	if p.closed.Load() || !p.dead {
		return
	}
	for _, o := range p.Viewers() { // they see a body, if anything
		o.unsee(p)
		o.Send(packet.RemoveActorPacket_Create(p.id))
	}
	p.dead, p.lastDamage = false, nil
	p.sneaking, p.sprinting, p.swimming, p.gliding, p.crawling = false, false, false, false, false
	p.flying = p.mode == Spectator
	p.fire, p.air, p.safeTicks, p.hurtTicks, p.motion = 0, fullAir, 60, 0, Vec3{}
	p.ClearEffects()
	p.absorption, p.food, p.saturation, p.exhaustion, p.foodTicks = 0, 20, 20, 0, 0
	p.health = p.maxHealth
	if !p.teleport(e.To, true) {
		p.teleport(p.s.defaultWorld.SpawnLocation(), true)
	}
	p.sendAttributes()
	p.sendMetadata()
	p.sendAbilities()
	p.view.sendAll = true
	p.s.send(append(p.Viewers(), p), packet.ActorEventPacket_Create(p.id, types.ActorEvent_RESPAWN, 0, nil))
	p.updateSeen()
}

// handleDead deals with the packets of a player on the death screen.
func (p *Player) handleDead(pk packet.Packet) {
	switch pk := pk.(type) {
	case *packet.PlayerActionPacket:
		if pk.Action == types.PlayerAction_RESPAWN {
			p.Respawn()
		}
	case *packet.RespawnPacket:
		if pk.RespawnState == packet.RespawnPacket_CLIENT_READY_TO_SPAWN {
			p.Send(packet.RespawnPacket_Create(offset(p.spawnPos()), packet.RespawnPacket_READY_TO_SPAWN, p.id))
		}
	case *packet.ContainerClosePacket:
		p.view.clientClosed(pk.WindowId)
	case *packet.ModalFormResponsePacket:
		p.formResponse(pk)
	case *packet.ItemStackRequestPacket:
		var out []*types.ItemStackResponse
		for _, r := range pk.Requests {
			if r != nil && len(out) < maxRequests {
				out = append(out, types.NewItemStackResponse(types.ItemStackResponse_RESULT_ERROR, r.RequestId, nil))
			}
		}
		p.Send(packet.ItemStackResponsePacket_Create(out))
	}
}

// ---- falling

// fall is called for every move. The landing is only certain when the player doesn't go down any more.
func (p *Player) fall(from, to Vec3) {
	dy := to.Y - from.Y
	w := p.loc.World
	switch {
	case p.flying || p.gliding || p.mode == Creative || p.mode == Spectator || p.softly():
		p.fallen = 0
		p.windLift = false
	case dy < -0.001:
		p.fallen -= dy
	case p.fallen > 0 && w.carries(from):
		p.land(from)
		p.fallen = 0
	default:
		p.fallen = math.Max(0, p.fallen-dy)
	}
}

// softly tells whether something slows the fall: an effect, water, a ladder, a cobweb.
func (p *Player) softly() bool {
	if p.has(effect.Levitation) || p.has(effect.SlowFalling) {
		return true
	}
	at := blockAt(p.loc.Pos)
	id := p.loc.World.loaded(at)
	if id.Liquid() || p.loc.World.water(at) {
		return true
	}
	switch id.Vanilla() {
	case "ladder", "vine", "twisting_vines", "weeping_vines", "cave_vines", "cave_vines_body_with_berries", "cave_vines_head_with_berries", "scaffolding", "web",
		"powder_snow", "sweet_berry_bush":
		return true
	}
	return false
}

func (p *Player) land(at Vec3) {
	w := p.loc.World
	pos := blockAt(Vec3{X: at.X, Y: at.Y - 0.01, Z: at.Z})
	id := w.loaded(pos)
	far := p.fallen
	if p.windLift {
		far = min(far, max(0, p.windY-at.Y))
		p.windLift = false
	}
	switch n := id.Name(); {
	case n == "minecraft:slime" && !p.sneaking:
		return
	case n == "minecraft:hay_block":
		far *= 0.2
	case n == "minecraft:bed" && !p.sneaking:
		far *= 0.5
	case n == "minecraft:farmland" && rand.Float64() < far-0.5:
		if !emit(p, &FarmlandTrampleEvent{Player: p, World: w, Pos: pos}).Cancelled() {
			w.SetBlock(pos, block.Of("dirt"))
			w.Update(pos)
		}
	}
	far -= 3
	if e, ok := p.effects[effect.JumpBoost]; ok {
		far -= float64(e.Level())
	}
	damage := math.Ceil(far - 0.01)
	switch {
	case damage > 0:
		if p.Damage(damage, ByFall) {
			if damage > 4 {
				p.sound(types.LevelSoundEvent_FALL_BIG, -1)
			} else {
				p.sound(types.LevelSoundEvent_FALL_SMALL, -1)
			}
		}
	case p.fallen > 0.5 && id != block.Air() && id != block.Missing:
		w.blockSound(pos, types.LevelSoundEvent_LAND, id)
	}
}

// ---- blocks that hurt

// water tells whether there's water at a place, also around another block.
func (w *World) water(p world.BlockPos) bool {
	c := w.chunks[p.Chunk()]
	if c == nil || p.Y < world.MinY || p.Y >= world.MaxY {
		return false
	}
	x, z := uint8(p.X&15), uint8(p.Z&15)
	return c.Block(x, p.Y, z, 0).Water() || c.Block(x, p.Y, z, 1).Water()
}

func (p *Player) eyes() Vec3 {
	v := p.loc.Pos
	switch {
	case p.asleep != nil:
		v.Y += 0.2
	case p.swimming, p.gliding, p.crawling:
		v.Y += 0.4
	case p.sneaking:
		v.Y += 1.27
	default:
		v.Y += eyeHeight
	}
	return v
}

func (p *Player) underwater() bool { return p.loc.World.water(blockAt(p.eyes())) }

func (p *Player) height() float64 {
	switch {
	case p.asleep != nil:
		return 0.2
	case p.swimming, p.gliding, p.crawling:
		return 0.6
	case p.sneaking:
		return 1.5
	}
	return 1.8
}

// touchBlocks hurts the player by the blocks they are in.
func (p *Player) touchBlocks() {
	if p.mode != Spectator {
		p.loc.World.press(p.box())
	}
	if p.mode == Creative || p.mode == Spectator {
		return
	}
	w, v := p.loc.World, p.loc.Pos
	lo := blockAt(Vec3{X: v.X - 0.299, Y: v.Y + 0.001, Z: v.Z - 0.299})
	hi := blockAt(Vec3{X: v.X + 0.299, Y: v.Y + p.height() - 0.001, Z: v.Z + 0.299})
	wet := false
	for x := lo.X; x <= hi.X; x++ {
		for y := lo.Y; y <= hi.Y; y++ {
			for z := lo.Z; z <= hi.Z; z++ {
				at := world.BlockPos{X: x, Y: y, Z: z}
				id := w.loaded(at)
				if id == block.Missing || id == block.Air() {
					continue
				}
				if w.water(at) {
					wet = true
				}
				p.touch(at, id)
				if p.dead || p.closed.Load() || p.loc.World != w {
					return
				}
			}
		}
	}
	if wet {
		p.Extinguish()
	}
	if under := w.loaded(blockAt(Vec3{X: v.X, Y: v.Y - 0.01, Z: v.Z})); under.Name() == "minecraft:magma" && !p.sneaking {
		p.Damage(1, ByFire)
	}
}

func (p *Player) touch(at world.BlockPos, id block.ID) {
	switch id.Vanilla() {
	case "lava", "flowing_lava":
		p.Damage(4, ByLava)
		p.SetOnFire(8)
		p.fallen = 0
	case "fire":
		p.Damage(1, ByFire)
		p.SetOnFire(8)
	case "soul_fire":
		p.Damage(2, ByFire)
		p.SetOnFire(8)
	case "cauldron":
		if level := id.Int("fill_level"); level > 0 && id.Text("cauldron_liquid") == "lava" {
			p.Damage(4, ByLava)
			p.SetOnFire(8)
		} else if level > 0 && p.fire > 0 {
			p.Extinguish()
			p.loc.World.fillCauldron(at, id, id.Text("cauldron_liquid"), level-1)
		}
	case "campfire", "soul_campfire":
		if !id.Bit("extinguished") {
			n := 1.0
			if strings.Contains(id.Name(), "soul") {
				n = 2
			}
			p.Damage(n, ByFire)
		}
	case "cactus":
		p.Damage(1, ByContact)
	case "sweet_berry_bush":
		if id.Int("growth") >= 1 {
			p.Damage(1, ByContact)
		}
	case "wither_rose":
		if !p.has(effect.Wither) {
			p.AddEffect(effect.Effect{Type: effect.Wither, Duration: 40})
		}
	}
}

// SetOnFire makes the player burn for some seconds, or longer if they already do.
func (p *Player) SetOnFire(seconds int) {
	most := 0
	for _, s := range p.armor.Items() {
		most = max(most, s.Enchantment(item.FireProtection))
	}
	seconds -= int(math.Min(float64(seconds), float64(seconds*most)*0.15))
	if p.dead || p.mode == Creative || p.mode == Spectator || seconds*TicksPerSecond <= p.fire {
		return
	}
	e := emit(p, &PlayerIgniteEvent{Player: p, Seconds: seconds})
	if e.Cancelled() || e.Seconds <= 0 {
		return
	}
	if p.fire == 0 {
		p.dirtyMetadata = true
	}
	p.fire = e.Seconds * TicksPerSecond
}

// Burning tells whether the player is on fire.
func (p *Player) Burning() bool { return p.fire > 0 }

// Extinguish stops the player from burning.
func (p *Player) Extinguish() {
	if p.fire > 0 {
		p.fire, p.dirtyMetadata = 0, true
	}
}

// ---- every tick

func (p *Player) live() {
	p.mine()
	p.now++
	defer p.flushState()
	if p.dead {
		if p.gone() {
			for _, o := range p.Viewers() {
				o.updateOne(p)
			}
		}
		return
	}
	p.motion = Vec3{}
	if p.loc.Pos.Y <= p.loc.World.VoidY {
		if p.mode == Creative || p.mode == Spectator {
			p.teleport(p.loc.World.SafeSpawn(), true)
		} else {
			p.Damage(10, ByVoid)
		}
	}
	steps := []func(){p.touchBlocks, p.burn, p.tickEffects, p.wearing, p.suffocate, p.breathe, p.tickHunger, p.tickUsing, p.tickMaps}
	for _, f := range steps {
		if p.dead || p.closed.Load() {
			return
		}
		f()
	}
	if p.safeTicks > 0 {
		p.safeTicks--
	}
	if p.hurtTicks > 0 {
		p.hurtTicks--
	}
}

func (p *Player) burn() {
	if p.fire == 0 {
		return
	}
	if p.mode == Creative || p.mode == Spectator || p.has(effect.FireResistance) {
		p.Extinguish()
		return
	}
	if p.fire--; p.fire%20 == 0 {
		p.Damage(1, ByFireTick)
	}
	if p.fire == 0 {
		p.dirtyMetadata = true
	}
}

func (p *Player) suffocate() {
	if p.mode == Creative || p.mode == Spectator {
		return
	}
	at := blockAt(p.eyes())
	if id := p.loc.World.loaded(at); id != block.Missing && id != block.Air() && id.Solid() && !id.Transparent() && id.Height() >= 1 {
		p.Damage(1, BySuffocation)
	}
}

func (p *Player) breathe() {
	before := p.air
	if p.mode == Creative || p.mode == Spectator || p.has(effect.WaterBreathing) || p.has(effect.ConduitPower) || !p.underwater() {
		p.air = min(fullAir, p.air+5)
	} else if l := p.armor.Item(0).Enchantment(item.Respiration); l == 0 || rand.IntN(l+1) == 0 {
		if p.air--; p.air <= -20 {
			p.air = 0
			p.Damage(2, ByDrowning)
		}
	}
	if p.air != before && (p.air == fullAir || before == fullAir || p.now%5 == 0) {
		p.dirtyMetadata = true
	}
}

// flushState sends what has changed in this tick.
func (p *Player) flushState() {
	if p.dirtyAttributes {
		p.sendAttributes()
	}
	if p.dirtyMetadata {
		p.sendMetadata()
	}
}
