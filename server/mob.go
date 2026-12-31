package server

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"

	"corelight/effect"
	"corelight/item"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

type mobDrop struct {
	item     string
	min, max int
	chance   float64
}

type mobKind struct {
	width, height, health float64
	xp                    int
	drops                 []mobDrop
}

func some(name string, min, max int) mobDrop { return mobDrop{name, min, max, 1} }

// mobKinds has the size and life of the usual mobs. All others are as big as a player.
var mobKinds = map[string]mobKind{
	"zombie": {0.6, 1.9, 20, 5, []mobDrop{some("rotten_flesh", 0, 2), {"iron_ingot", 1, 1, 0.008}, {"carrot", 1, 1, 0.008}, {"potato", 1, 1, 0.008}}},
	"husk":   {0.6, 1.9, 20, 5, []mobDrop{some("rotten_flesh", 0, 2)}}, "drowned": {0.6, 1.9, 20, 5, []mobDrop{some("rotten_flesh", 0, 2)}},
	"zombie_villager_v2": {0.6, 1.9, 20, 5, []mobDrop{some("rotten_flesh", 0, 2)}}, "villager": {0.6, 1.9, 20, 0, nil}, "villager_v2": {0.6, 1.9, 20, 0, nil},
	"squid": {0.95, 0.95, 10, 2, []mobDrop{some("ink_sac", 1, 3)}}, "glow_squid": {0.95, 0.95, 10, 2, []mobDrop{some("glow_ink_sac", 1, 3)}},
	"cow":      {0.9, 1.3, 10, 2, []mobDrop{some("beef", 1, 3), some("leather", 0, 2)}},
	"pig":      {0.9, 0.9, 10, 2, []mobDrop{some("porkchop", 1, 3)}},
	"sheep":    {0.9, 1.3, 8, 2, []mobDrop{some("mutton", 1, 2), some("white_wool", 1, 1)}},
	"chicken":  {0.6, 0.8, 4, 2, []mobDrop{some("chicken", 1, 1), some("feather", 0, 2)}},
	"rabbit":   {0.67, 0.67, 3, 2, []mobDrop{some("rabbit", 0, 1), some("rabbit_hide", 0, 1)}},
	"skeleton": {0.6, 1.9, 20, 5, []mobDrop{some("bone", 0, 2), some("arrow", 0, 2)}}, "stray": {0.6, 1.9, 20, 5, []mobDrop{some("bone", 0, 2), some("arrow", 0, 2)}},
	"creeper": {0.6, 1.8, 20, 5, []mobDrop{some("gunpowder", 0, 2)}}, "spider": {1.4, 0.9, 16, 5, []mobDrop{some("string", 0, 2)}},
	"cave_spider": {0.7, 0.5, 12, 5, []mobDrop{some("string", 0, 2)}}, "enderman": {0.6, 2.9, 40, 5, []mobDrop{some("ender_pearl", 0, 1)}},
	"witch": {0.6, 1.9, 26, 5, nil}, "blaze": {0.5, 1.8, 20, 10, []mobDrop{some("blaze_rod", 0, 1)}}, "wither_skeleton": {0.72, 2.01, 20, 5, []mobDrop{some("bone", 0, 2), some("coal", 0, 1)}},
	"zombie_pigman": {0.6, 1.9, 20, 5, []mobDrop{some("rotten_flesh", 0, 1), some("gold_nugget", 0, 1)}}, "piglin": {0.6, 1.9, 16, 5, nil},
	"iron_golem": {1.4, 2.9, 100, 0, []mobDrop{some("iron_ingot", 3, 5), some("poppy", 0, 2)}}, "snow_golem": {0.4, 1.8, 4, 0, []mobDrop{some("snowball", 0, 15)}},
	"horse": {1.4, 1.6, 20, 2, []mobDrop{some("leather", 0, 2)}}, "wolf": {0.6, 0.8, 8, 2, nil}, "cat": {0.6, 0.7, 10, 2, nil}, "ocelot": {0.6, 0.7, 10, 2, nil},
	"fox": {0.6, 0.7, 10, 2, nil}, "parrot": {0.5, 1, 6, 2, []mobDrop{some("feather", 1, 2)}}, "bee": {0.55, 0.5, 10, 2, nil}, "goat": {0.9, 1.3, 10, 2, nil},
	"mooshroom": {0.9, 1.3, 10, 2, []mobDrop{some("beef", 1, 3), some("leather", 0, 2)}}, "silverfish": {0.4, 0.3, 8, 5, nil}, "bat": {0.5, 0.9, 6, 0, nil},
	"turtle": {1.2, 0.4, 30, 2, nil}, "panda": {1.7, 1.5, 20, 2, nil}, "polar_bear": {1.3, 1.4, 30, 2, nil}, "llama": {0.9, 1.87, 20, 2, []mobDrop{some("leather", 0, 2)}},
	"cod": {0.6, 0.3, 3, 2, []mobDrop{some("cod", 1, 1)}}, "salmon": {0.5, 0.5, 6, 2, []mobDrop{some("salmon", 1, 1)}}, "axolotl": {0.75, 0.42, 14, 2, nil},
	"slime": {2.08, 2.08, 16, 4, []mobDrop{some("slime_ball", 0, 2)}}, "ghast": {4, 4, 10, 5, []mobDrop{some("gunpowder", 0, 2)}}, "allay": {0.6, 0.6, 20, 0, nil},
	"vindicator": {0.6, 1.9, 24, 5, nil}, "pillager": {0.6, 1.9, 24, 5, nil}, "evocation_illager": {0.6, 1.9, 24, 10, nil}, "ravager": {1.95, 2.2, 100, 20, nil},
	"warden": {0.9, 2.9, 500, 5, nil}, "wither": {1, 3, 600, 50, []mobDrop{some("nether_star", 1, 1)}},
}

// classicMobs are the legacy mobs, with their names in the files of a world.
var classicMobs = map[string]string{"Zombie": "zombie", "Villager": "villager", "Squid": "squid"}

// Mob is a living thing that isn't a player. It doesn't think: it stands where it is, falls, can be hurt and dies.
// Plugins can move it.
type Mob struct {
	body
	// XP and Drops are what falls out when it dies. Without Drops it's what the game gives.
	XP    int
	Drops []item.Stack
	// Invulnerable mobs can't be hurt.
	Invulnerable bool

	health, maxHealth float64
	hurtTicks         int
	last              float64 // the strength of the last hit
	fallen            float64
	dying             int
	baby              bool
	job               int
	swim              Vec3
	swimSpeed         float64
}

// MobDamageEvent is called before a mob loses health.
type MobDamageEvent struct {
	Cancellable
	Mob        *Mob
	Cause      Cause
	Attacker   *Player     // nil if nobody did it
	Projectile *Projectile // what has hit it, or nil
	Amount     float64
	Knockback  float64
}

// MobDeathEvent is called when a mob has died. Plugins may change what falls out.
type MobDeathEvent struct {
	Mob    *Mob
	Killer *Player // nil if nobody did it
	Cause  Cause
	Drops  []item.Stack
	XP     int
}

// SpawnMob puts a mob in the world, such as "zombie". It's nil if a plugin prevents it or if there's no such mob.
func (w *World) SpawnMob(kind string, at Location) *Mob {
	kind = strings.TrimPrefix(strings.ToLower(kind), "minecraft:")
	if !knownMob(kind) {
		return nil
	}
	m := w.newMob(kind, at)
	if emit(w, &MobSpawnEvent{Mob: m, World: w}).Cancelled() || !w.spawn(m) {
		return nil
	}
	return m
}

// knownMob tells whether there's something to spawn with this name.
func knownMob(kind string) bool {
	if _, ok := mobKinds[kind]; ok {
		return true
	}
	_, ok := item.New(kind+"_spawn_egg", 1)
	return ok
}

// MobKinds lists the names for SpawnMob whose size and life are known.
func MobKinds() []string { return sorted(mobKinds) }

func (w *World) newMob(kind string, at Location) *Mob {
	k, ok := mobKinds[kind]
	if !ok {
		k = mobKind{0.6, 1.8, 20, 1, nil}
	}
	saveAs := "CoreLight:Mob"
	for name, n := range classicMobs {
		if n == kind {
			saveAs = name
		}
	}
	m := &Mob{body: w.newBody("minecraft:"+kind, saveAs, at, k.width, k.height, 0.08, 0.02), XP: k.xp, health: k.health, maxHealth: k.health}
	m.gravityFirst = true
	return m
}

func (m *Mob) short() string { return strings.TrimPrefix(m.kind, "minecraft:") }

// Alive tells whether it isn't dead or dying.
func (m *Mob) Alive() bool { return m.health > 0 && !m.removed }

func (m *Mob) Health() float64    { return m.health }
func (m *Mob) MaxHealth() float64 { return m.maxHealth }

// SetHealth changes the health at once. With 0 the mob dies.
func (m *Mob) SetHealth(v float64) {
	if !m.Alive() || math.IsNaN(v) {
		return
	}
	m.health = math.Min(v, m.maxHealth)
	m.changed()
	if m.health <= 0 {
		m.die(ByCustom, nil)
	}
}

// SetMaxHealth changes how much health it can have, and heals it.
func (m *Mob) SetMaxHealth(v float64) {
	if v > 0 && finite(v) && m.Alive() {
		m.health, m.maxHealth = v, v
		m.changed()
	}
}

// SetBaby makes it a child, if there are children of its kind.
func (m *Mob) SetBaby(on bool) {
	if on == m.baby {
		return
	}
	m.baby, m.dirty = on, true
	if m.scale *= 2; on {
		m.scale /= 4
	}
	m.changed()
}

// SetProfession changes the work of a villager.
func (m *Mob) SetProfession(n int) { m.job, m.dirty = n, true; m.changed() }

// LookAt turns it to a point.
func (m *Mob) LookAt(at Vec3) {
	m.yaw, m.pitch = lookAt(Vec3{X: m.pos.X, Y: m.pos.Y + m.height*0.85, Z: m.pos.Z}, at)
}

func lookAt(from, to Vec3) (yaw, pitch float64) {
	x, y, z := to.X-from.X, to.Y-from.Y, to.Z-from.Z
	return math.Atan2(-x, z) * 180 / math.Pi, -math.Atan2(y, math.Hypot(x, z)) * 180 / math.Pi
}

func (m *Mob) metadata(proto int64) map[int64]types.MetadataProperty {
	d := m.body.metadata(proto)
	f := m.flags() | number(m.baby)<<types.EntityMetadataFlags_BABY
	d[types.EntityMetadataProperties_FLAGS] = types.NewLongMetadataProperty(f)
	d[types.EntityMetadataProperties_VARIANT] = types.NewIntMetadataProperty(int64(m.job))
	return d
}

// addPackets shows a cow to clients that don't know the mob yet.
func (m *Mob) addPackets(proto int64) []packet.Packet {
	out := m.body.addPackets(proto)
	if _, ok := mobKinds[m.short()]; !ok {
		if egg, isEgg := item.New(m.short()+"_spawn_egg", 1); isEgg && !item.ForProtocol(int32(proto)).InMenu(egg) {
			out[0].(*packet.AddActorPacket).Type = "minecraft:cow"
		}
	}
	return out
}

func (m *Mob) tick() {
	if m.dying > 0 {
		if m.dying++; m.dying > 25 {
			m.w.Particle(Vec3{X: m.pos.X, Y: m.pos.Y + m.height/2, Z: m.pos.Z}, "minecraft:explosion_particle")
			m.Remove()
			return
		}
	} else if m.kind == "minecraft:squid" || m.kind == "minecraft:glow_squid" {
		m.paddle()
	}
	before := m.pos.Y
	if _, ok := m.fly(); !ok {
		return
	}
	if m.dying == 0 {
		m.surroundings(before)
	}
	if m.hurtTicks > 0 {
		m.hurtTicks--
	}
	m.broadcast()
}

// surroundings is what the world does to it.
func (m *Mob) surroundings(before float64) {
	w := m.w
	at := blockAt(Vec3{X: m.pos.X, Y: m.pos.Y + 0.1, Z: m.pos.Z})
	wet := w.water(at)
	switch dy := m.pos.Y - before; {
	case wet:
		m.fallen = 0
	case dy < 0:
		m.fallen -= dy
	}
	if m.onGround && m.fallen > 0 {
		far := m.fallen
		m.fallen = 0
		if n := math.Ceil(far - 3.01); n > 0 {
			m.Damage(n, ByFall)
		}
	}
	if m.pos.Y < w.VoidY && m.Alive() {
		m.Damage(10, ByVoid)
	}
	if !m.Alive() {
		return
	}
	switch id := w.loaded(at); id.Vanilla() {
	case "lava", "flowing_lava":
		m.Damage(4, ByLava)
		m.SetOnFire(8)
	case "fire", "soul_fire":
		m.Damage(1, ByFire)
		m.SetOnFire(8)
	case "cactus":
		m.Damage(1, ByContact)
	}
	if m.fire > 0 {
		if m.fire--; wet {
			m.fire = 0
		}
		if m.fire%20 == 0 && m.fire > 0 {
			m.Damage(1, ByFireTick)
		}
		if m.fire == 0 {
			m.dirty = true
		}
	}
}

// paddle is how squids swim.
func (m *Mob) paddle() {
	if !m.w.water(blockAt(Vec3{X: m.pos.X, Y: m.pos.Y + m.height/2, Z: m.pos.Z})) {
		m.gravity, m.swim = 0.08, Vec3{}
		return
	}
	m.gravity = 0
	if m.w.now%100 == m.id%100 && rand.IntN(2) == 0 || m.swim == (Vec3{}) {
		m.swim = Vec3{X: rand.Float64()*2 - 1, Y: rand.Float64() - 0.5, Z: rand.Float64()*2 - 1}
		m.swimSpeed = 0.025 + rand.Float64()*0.025
	}
	if !m.w.water(blockAt(Vec3{X: m.pos.X, Y: m.pos.Y + m.height + 0.3, Z: m.pos.Z})) {
		m.swim.Y = -0.5
	}
	if dist2(m.motion, Vec3{}) <= dist2(m.swim, Vec3{})*m.swimSpeed*m.swimSpeed {
		m.motion = along(Vec3{}, m.swim, m.swimSpeed)
	}
	m.yaw = -math.Atan2(m.motion.X, m.motion.Z) * 180 / math.Pi
}

// SetOnFire makes it burn for some seconds.
func (m *Mob) SetOnFire(seconds int) {
	if n := seconds * TicksPerSecond; m.Alive() && n > m.fire {
		m.dirty = m.dirty || m.fire == 0
		m.fire = n
	}
}

// Damage hurts it. It returns whether it had any effect.
func (m *Mob) Damage(amount float64, cause Cause) bool {
	return m.hurt(&MobDamageEvent{Mob: m, Cause: cause, Amount: amount})
}

// DamageBy is Damage by a player.
func (m *Mob) DamageBy(p *Player, amount float64, cause Cause) bool {
	return m.hurt(&MobDamageEvent{Mob: m, Cause: cause, Attacker: p, Amount: amount, Knockback: knockback})
}

func (m *Mob) hurt(e *MobDamageEvent) bool {
	m.w.mine()
	if !m.Alive() || math.IsNaN(e.Amount) {
		return false
	}
	base := e.Amount
	cooling := m.hurtTicks > 0
	if cooling {
		e.Amount -= m.last
	}
	if cooling && m.last >= base || m.Invulnerable && e.Cause != BySuicide {
		e.Cancel()
	}
	if emit(m.w, e).Cancelled() || !m.Alive() {
		return false
	}
	m.last = base
	if !cooling {
		m.hurtTicks = hurtCooldown
		var x, z float64
		if a := e.Projectile; a != nil {
			x, z = a.motion.X, a.motion.Z
		} else if a := e.Attacker; a != nil {
			x, z = m.pos.X-a.loc.Pos.X, m.pos.Z-a.loc.Pos.Z
		}
		m.push(x, z, e.Knockback)
	}
	m.health = math.Min(m.maxHealth, m.health-math.Max(0, e.Amount))
	m.changed()
	if m.health <= 0 {
		m.die(e.Cause, e.Attacker)
		return true
	}
	if !cooling {
		m.w.s.send(m.col.watching(), packet.ActorEventPacket_Create(m.id, types.ActorEvent_HURT_ANIMATION, 0, nil))
	}
	return true
}

func (m *Mob) push(x, z, force float64) {
	if d := math.Hypot(x, z); d > 0 && force > 0 {
		m.SetMotion(Vec3{X: m.motion.X/2 + x/d*force, Y: math.Min(m.motion.Y/2+force, knockback), Z: m.motion.Z/2 + z/d*force})
	}
}

// Knock pushes it away from a point. The force of a normal hit is 0.4.
func (m *Mob) Knock(from Vec3, force float64) { m.push(m.pos.X-from.X, m.pos.Z-from.Z, force) }

// Kill ends its life.
func (m *Mob) Kill() bool { return m.Damage(m.maxHealth+1000, BySuicide) }

// applyPart gives it the instant effects of a potion. Mobs don't keep other effects yet.
func (m *Mob) applyPart(effects []effect.Effect, f float64, by *Player) {
	for _, x := range effects {
		if !m.Alive() {
			return
		}
		switch x.Type {
		case effect.InstantHealth:
			m.SetHealth(m.health + float64(int(4)<<min(x.Amplifier, 16))*f)
		case effect.InstantDamage:
			m.hurt(&MobDamageEvent{Mob: m, Cause: ByMagic, Attacker: by, Amount: float64(int(6)<<min(x.Amplifier, 16)) * f})
		}
	}
}

func (m *Mob) die(cause Cause, by *Player) {
	m.health, m.dying = 0, 1
	e := &MobDeathEvent{Mob: m, Killer: by, Cause: cause, XP: m.XP, Drops: slices.Clone(m.Drops)}
	if m.Drops == nil && !m.baby {
		for _, d := range mobKinds[m.short()].drops {
			if n := d.min + rand.IntN(d.max-d.min+1); n > 0 && (d.chance >= 1 || rand.Float64() < d.chance) {
				if s, ok := item.New(d.item, n); ok {
					e.Drops = append(e.Drops, s)
				}
			}
		}
	}
	emit(m.w, e)
	if m.removed {
		return
	}
	for _, s := range e.Drops {
		m.w.DropItem(m.pos, s, nil)
	}
	m.w.DropXP(m.pos, e.XP)
	m.w.s.send(m.col.watching(), packet.ActorEventPacket_Create(m.id, types.ActorEvent_DEATH_ANIMATION, 0, nil))
}

func loadMob(w *World, t *nbt.Compound, at Location) Entity {
	kind := t.GetString("Mob")
	if kind == "" {
		name := strings.TrimPrefix(t.GetString("identifier"), "minecraft:")
		if name == "" {
			name = strings.TrimPrefix(t.GetString("id"), "minecraft:")
		}
		kind = strings.ToLower(name)
	}
	if !knownMob(kind) {
		return nil
	}
	m := w.newMob(kind, at)
	m.motion, _ = vecTag(t, "Motion")
	m.maxHealth = math.Max(1, t.GetFloat("MaxHealth", m.maxHealth))
	m.health = math.Min(t.GetFloat("Health", m.maxHealth), m.maxHealth)
	if !(m.health > 0) {
		return nil
	}
	m.baby, m.job, m.fallen = t.GetByte("IsBaby") != 0, int(t.GetInt("Profession")), t.GetFloat("FallDistance")
	m.Invulnerable = t.GetByte("Invulnerable") != 0
	return m
}

func (m *Mob) save() *nbt.Compound {
	if !m.Alive() {
		return nil
	}
	t := m.body.save()
	if t == nil {
		return nil
	}
	if m.saveAs == "CoreLight:Mob" {
		t.SetString("Mob", m.short())
	}
	return t.SetFloat("Health", m.health).SetFloat("MaxHealth", m.maxHealth).SetByte("IsBaby", number(m.baby)).SetInt("Profession", int64(m.job)).
		SetFloat("FallDistance", m.fallen).SetByte("Invulnerable", number(m.Invulnerable))
}

// AttackMob hits a mob with the item in the hand.
func (p *Player) AttackMob(m *Mob) bool {
	if !m.Alive() || p.dead || p.mode == Spectator {
		return false
	}
	held := p.HeldItem()
	n := held.AttackDamage()
	base := n
	if x, ok := p.effects[effect.Strength]; ok {
		n += base * 0.3 * float64(x.Level())
	}
	if x, ok := p.effects[effect.Weakness]; ok {
		n -= base * 0.2 * float64(x.Level())
	}
	sharp := held.Enchantment(item.Sharpness)
	if sharp > 0 {
		n += 0.5 * float64(sharp+1)
	}
	smash := p.smashDamage(held)
	n += smash
	critical := smash == 0 && p.criticalHit()
	if critical {
		n *= 1.5
	}
	e := &MobDamageEvent{Mob: m, Cause: ByAttack, Attacker: p, Amount: math.Max(0, n), Knockback: knockback}
	if !p.canReach(m.pos) {
		e.Cancel()
	}
	hit := m.hurt(e)
	p.swing()
	near := m.w.watching(blockAt(m.pos))
	sound := types.LevelSoundEvent_ATTACK_STRONG
	if !hit {
		sound = types.LevelSoundEvent_ATTACK_NODAMAGE
	}
	p.s.send(near, packet.LevelSoundEventPacket_NonActorSound(sound, m.pos, false, -1))
	if !hit {
		return false
	}
	if smash > 0 {
		p.smash(held, m.pos, m.onGround, m.id)
	}
	if critical {
		p.s.send(near, packet.AnimatePacket_Create(m.id, packet.AnimatePacket_ACTION_CRITICAL_HIT, 55, nil, types.HandSlot_MAINHAND))
	}
	if sharp > 0 {
		p.s.send(near, packet.AnimatePacket_Create(m.id, packet.AnimatePacket_ACTION_MAGICAL_CRITICAL_HIT, 15, nil, types.HandSlot_MAINHAND))
	}
	if l := held.Enchantment(item.FireAspect); l > 0 {
		m.SetOnFire(l * 4)
	}
	if l := held.Enchantment(item.Knockback); l > 0 && m.Alive() {
		m.Knock(p.loc.Pos, float64(l)*0.5)
	}
	if p.HeldItem().Equal(held) && p.mode != Creative {
		if worn := held.WearByAttack(); !worn.Equal(held) {
			p.wearHeld(worn)
		}
	}
	p.exhaust(0.1, ExhaustAttack)
	return true
}

// removeKind takes away the entities of a sort and returns how many.
func (w *World) removeKind(sort string) (n int) {
	for _, e := range w.Entities() {
		is := ""
		switch e.(type) {
		case *DroppedItem:
			is = "items"
		case *Orb:
			is = "xp"
		case *Projectile, *Cloud:
			is = "projectiles"
		case *Mob:
			is = "mobs"
		case *NPC:
			is = "npcs"
		case *FloatingText:
			is = "texts"
		}
		if is == sort || sort == "all" && is != "npcs" && is != "texts" {
			e.Remove()
			n++
		}
	}
	return n
}
