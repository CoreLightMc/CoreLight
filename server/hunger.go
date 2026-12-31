package server

import (
	"math"
	"math/rand/v2"
	"slices"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// ExhaustCause is why a player gets hungry.
type ExhaustCause int

const (
	ExhaustCustom ExhaustCause = iota
	ExhaustAttack
	ExhaustDamage
	ExhaustMining
	ExhaustHealing
	ExhaustSprinting
	ExhaustJumping
	ExhaustEffect
)

// ---- hunger

// Hunger is how much the player has eaten, from 0 to 20.
func (p *Player) Hunger() int { return p.food }

// SetHunger changes how much the player has eaten.
func (p *Player) SetHunger(n int) {
	n = max(0, min(n, 20))
	for _, bound := range [3]int{17, 6, 0} {
		if (p.food > bound) != (n > bound) {
			p.foodTicks = 0
		}
	}
	p.food, p.dirtyAttributes = n, true
}

// Saturation is how long the player stays without hunger.
func (p *Player) Saturation() float64 { return p.saturation }

// SetSaturation changes how long the player stays without hunger; the most is 20.
func (p *Player) SetSaturation(v float64) {
	p.saturation, p.dirtyAttributes = math.Max(0, math.Min(v, 20)), true
}

func (p *Player) exhaust(amount float64, cause ExhaustCause) {
	if p.mode == Creative || p.mode == Spectator || p.dead {
		return
	}
	if hasHandlers[PlayerExhaustEvent](p.s) {
		e := emit(p, &PlayerExhaustEvent{Player: p, Amount: amount, Cause: cause})
		if e.Cancelled() {
			return
		}
		amount = e.Amount
	}
	for p.exhaustion += amount; p.exhaustion >= 4; p.exhaustion -= 4 {
		if p.saturation > 0 {
			p.SetSaturation(p.saturation - 1)
		} else if p.food > 0 {
			p.SetHunger(p.food - 1)
		}
	}
}

func (p *Player) tickHunger() {
	if p.mode == Creative || p.mode == Spectator {
		return
	}
	level := p.loc.World.Difficulty()
	p.foodTicks = (p.foodTicks + 1) % 80
	if level == 0 && p.foodTicks%10 == 0 {
		if p.food < 20 {
			p.SetHunger(p.food + 1)
		}
		if p.foodTicks%20 == 0 {
			p.Heal(1, HealFull)
		}
	}
	if p.foodTicks == 0 {
		switch {
		case p.food >= 18:
			if p.Heal(1, HealFull) {
				p.exhaust(6, ExhaustHealing)
			}
		case p.food <= 0:
			if level == 1 && p.health > 10 || level == 2 && p.health > 1 || level >= 3 {
				p.Damage(1, ByStarvation)
			}
		}
	}
	if p.food <= 6 && p.sprinting {
		p.sprinting, p.dirtyAttributes, p.dirtyMetadata = false, true, true
	}
}

// ---- eating

func (p *Player) canEat(f item.Food) bool {
	return f.Always || p.mode == Creative || p.food < 20 || p.loc.World.Difficulty() == 0
}

// startUsing begins to eat or drink what is in the hand.
func (p *Player) startUsing() {
	if p.Cooldown(p.HeldItem().Name) > 0 {
		return
	}
	if s := p.HeldItem(); drawn(s) {
		if p.canDraw(s) {
			p.using, p.usingSince, p.usingItem, p.dirtyMetadata = true, p.now, s, true
			if s.Name == "minecraft:crossbow" {
				p.chargeSound(s, 0)
			}
		}
		return
	}
	if f, ok := p.HeldItem().Food(); ok && p.canEat(f) {
		p.using, p.usingSince, p.usingItem, p.dirtyMetadata = true, p.now, p.HeldItem(), true
	} else if ok {
		p.dirtyAttributes = true // the client thinks to be hungry
	}
}

func (p *Player) stopUsing() {
	if p.using {
		p.using, p.dirtyMetadata = false, true
	}
}

func (p *Player) tickUsing() {
	if !p.using {
		return
	}
	s := p.HeldItem()
	if drawn(p.usingItem) {
		if !s.SameType(p.usingItem) {
			p.stopUsing()
		} else if s.Name == "minecraft:crossbow" && p.now-p.usingSince == chargeTicks(s)/2 {
			p.chargeSound(s, 1)
		}
		return
	}
	f, ok := s.Food()
	n := p.now - p.usingSince
	if !ok || !s.SameType(p.usingItem) || n > int64(f.Ticks)+100 {
		p.stopUsing()
		return
	}
	if n%4 == 0 {
		p.s.sendFor(append(p.Viewers(), p), func(proto int64) []packet.Packet {
			i := networkItem(proto, s)
			return []packet.Packet{packet.ActorEventPacket_Create(p.id, types.ActorEvent_EATING_ITEM, i.Id<<16|i.Meta, nil)}
		})
	}
}

// finishUsing eats what is in the hand, if the player has taken the time for it.
func (p *Player) finishUsing() {
	s := p.HeldItem()
	f, ok := s.Food()
	if !ok || !s.SameType(p.usingItem) {
		p.stopUsing()
		return
	}
	if p.now-p.usingSince < int64(f.Ticks)*3/4 { // packets don't arrive evenly
		p.dirtyAttributes = true
		p.view.correctHand()
		return
	}
	p.stopUsing()
	if c := s.Custom(); c != nil && c.Cooldown > 0 {
		p.SetCooldown(s.Name, c.Cooldown)
	}
	left := item.Stack{}
	if f.Leaves != "" {
		left = item.Must(f.Leaves, 1)
	}
	e := &PlayerItemConsumeEvent{Player: p, Item: s, Leaves: left}
	if !p.canEat(f) {
		e.Cancel()
	}
	if emit(p, e).Cancelled() || !p.HeldItem().Equal(s) || p.dead {
		p.dirtyAttributes = true
		p.view.correctHand()
		return
	}
	if p.mode != Creative {
		if s = s.WithCount(s.Count - 1); s.Empty() {
			p.SetHeldItem(e.Leaves)
		} else {
			p.SetHeldItem(s)
			if !e.Leaves.Empty() {
				p.Give(e.Leaves)
			}
		}
	}
	if f.Milk {
		p.ClearEffects()
	}
	if f.Hunger > 0 {
		p.SetHunger(p.food + f.Hunger)
		p.SetSaturation(p.saturation + f.Saturation)
		p.sound(types.LevelSoundEvent_BURP, -1)
	}
	for _, x := range f.Effects() {
		p.AddEffect(x)
	}
	if f.Teleports {
		p.hop()
	}
}

// hop is what chorus fruit does: the player appears somewhere near.
func (p *Player) hop() {
	w, at := p.loc.World, p.loc.Block()
	for range 16 {
		to := world.BlockPos{X: at.X + rand.Int32N(17) - 8, Y: min(world.MaxY-3, at.Y+rand.Int32N(17)-8), Z: at.Z + rand.Int32N(17) - 8}
		for to.Y >= world.MinY && w.loaded(to) != block.Missing && !w.loaded(to).Solid() {
			to.Y--
		}
		free := func(b world.BlockPos) bool { return !w.loaded(b).Solid() && !w.loaded(b).Liquid() }
		if to.Y < world.MinY || w.loaded(to) == block.Missing || !free(to.Add(0, 1, 0)) || !free(to.Add(0, 2, 0)) {
			continue
		}
		w.Sound(at, types.LevelSoundEvent_TELEPORT)
		p.Teleport(Location{World: w, Pos: Vec3{X: float64(to.X) + 0.5, Y: float64(to.Y + 1), Z: float64(to.Z) + 0.5}, Yaw: p.loc.Yaw, Pitch: p.loc.Pitch})
		w.Sound(to, types.LevelSoundEvent_TELEPORT)
		return
	}
}

// ---- effects

func (p *Player) has(t effect.Type) bool { _, ok := p.effects[t]; return ok }

// Effect returns an effect that the player has.
func (p *Player) Effect(t effect.Type) (e effect.Effect, ok bool) {
	e, ok = p.effects[t]
	return e, ok
}

// Effects returns all effects of the player.
func (p *Player) Effects() []effect.Effect {
	out := mapValues(p.effects)
	slices.SortFunc(out, func(a, b effect.Effect) int { return int(a.Type - b.Type) })
	return out
}

// AddEffect gives the player an effect. It returns false if there is already a stronger one, or a plugin prevented it.
func (p *Player) AddEffect(e effect.Effect) bool {
	if !e.Type.Known() || e.Duration == 0 || p.dead {
		return false
	}
	e.Amplifier = max(0, min(e.Amplifier, 255))
	old, had := p.effects[e.Type]
	ev := &PlayerEffectAddEvent{Player: p, Effect: e}
	if had && (e.Amplifier < old.Amplifier || e.Amplifier == old.Amplifier && e.Duration != effect.Forever && (old.Duration == effect.Forever || e.Duration < old.Duration)) {
		ev.Cancel()
	}
	if emit(p, ev).Cancelled() || p.dead {
		return false
	}
	e = ev.Effect
	if e.Type.Instant() {
		p.apply(e)
		return true
	}
	p.effects[e.Type] = e
	switch e.Type {
	case effect.Absorption:
		p.SetAbsorption(math.Max(p.absorption, float64(4*e.Level())))
	case effect.HealthBoost:
		more := e.Level()
		if had {
			more -= old.Level()
		}
		p.SetMaxHealth(p.maxHealth + float64(4*more))
	}
	p.dirtyAttributes, p.dirtyMetadata = true, true
	p.sendEffect(e, had)
	return true
}

func (p *Player) knowsEffect(t effect.Type) bool {
	if t == effect.Freezing {
		return p.Protocol() >= protocol.PROTOCOL_1_26_70
	}
	return t < effect.WindCharged || p.Protocol() >= protocol.PROTOCOL_1_21_0
}

func (p *Player) sendEffect(e effect.Effect, replaces bool) {
	if !p.knowsEffect(e.Type) {
		return
	}
	p.Send(packet.MobEffectPacket_Add(p.id, replaces, int64(e.Type), int64(e.Amplifier), !e.Hidden, int64(e.Duration), 0, e.Ambient))
}

func (p *Player) endEffect(e effect.Effect) {
	delete(p.effects, e.Type)
	switch e.Type {
	case effect.Freezing:
		p.freezeTicks = 0
	case effect.Absorption:
		p.SetAbsorption(0)
	case effect.HealthBoost:
		p.SetMaxHealth(p.maxHealth - float64(4*e.Level()))
	}
	p.dirtyAttributes, p.dirtyMetadata = true, true
}

// RemoveEffect ends an effect.
func (p *Player) RemoveEffect(t effect.Type) bool {
	e, ok := p.effects[t]
	if !ok {
		return false
	}
	if emit(p, &PlayerEffectRemoveEvent{Player: p, Effect: e}).Cancelled() {
		if e.Duration != effect.Forever && e.Duration < 1 { // it would have ended by itself
			e.Duration = 1
			p.effects[t] = e
		}
		return false
	}
	p.endEffect(e)
	if p.knowsEffect(t) {
		p.Send(packet.MobEffectPacket_Remove(p.id, int64(t), 0))
	}
	return true
}

// ClearEffects ends all effects.
func (p *Player) ClearEffects() {
	for _, e := range p.Effects() {
		p.RemoveEffect(e.Type)
	}
}

func (p *Player) tickEffects() {
	if len(p.effects) == 0 {
		return
	}
	for _, e := range p.Effects() {
		every := 0
		switch e.Type {
		case effect.Freezing:
			every = 1
		case effect.Hunger:
			every = 1
		case effect.Poison, effect.FatalPoison:
			every = max(1, 25>>e.Amplifier)
		case effect.Wither:
			every = max(1, 40>>e.Amplifier)
		case effect.Regeneration:
			every = max(1, 50>>e.Amplifier)
		}
		left := int64(e.Duration)
		if e.Duration == effect.Forever {
			left = p.now
		}
		if every > 0 && left%int64(every) == 0 {
			if p.apply(e); p.dead || p.closed.Load() {
				return
			}
		}
		now, ok := p.effects[e.Type]
		if !ok || now != e || e.Duration == effect.Forever {
			continue
		}
		e.Duration--
		p.effects[e.Type] = e
		if e.Duration <= 0 {
			p.RemoveEffect(e.Type)
		}
	}
}

func (p *Player) apply(e effect.Effect) {
	switch e.Type {
	case effect.Freezing:
		p.freeze()
	case effect.Hunger:
		p.exhaust(0.1*float64(e.Level()), ExhaustEffect)
	case effect.Poison:
		if p.health > 1 {
			p.Damage(1, ByMagic)
		}
	case effect.FatalPoison, effect.Wither:
		p.Damage(1, ByMagic)
	case effect.Regeneration:
		p.Heal(1, HealEffect)
	case effect.InstantHealth:
		p.Heal(float64(int(4)<<min(e.Amplifier, 16)), HealEffect)
	case effect.InstantDamage:
		p.Damage(float64(int(6)<<min(e.Amplifier, 16)), ByMagic)
	case effect.Saturation:
		p.SetHunger(p.food + e.Level())
		p.SetSaturation(p.saturation + float64(2*e.Level()))
	}
}

// walkSpeed is the player's speed with the effects.
func (p *Player) walkSpeed() float64 {
	v := p.speed
	if p.freezeTicks > 0 {
		v *= 1 - 0.5*min(1, float64(p.freezeTicks)/140)
	}
	if e, ok := p.effects[effect.Speed]; ok {
		v *= 1 + 0.2*float64(e.Level())
	}
	if e, ok := p.effects[effect.Slowness]; ok {
		v *= math.Max(0, 1-0.15*float64(e.Level()))
	}
	if p.sprinting {
		v *= 1.3
	}
	return v
}

// bubbles is what others see of the effects: a colour for the old clients, and the effects themselves for the new ones.
func (p *Player) bubbles() (color int32, ambient bool, visible int64) {
	var r, g, b, n uint32
	ambient = true
	shown := 0
	for _, e := range p.Effects() {
		if e.Hidden || e.Type == effect.Darkness {
			continue
		}
		l, c := uint32(e.Level()), e.Type.Color()
		r, g, b, n = r+l*(c>>16&255), g+l*(c>>8&255), b+l*(c&255), n+l
		ambient = ambient && e.Ambient
		if shown < 8 {
			shown++
			if visible = visible<<7 | int64(e.Type&0x3f)<<1; e.Ambient {
				visible |= 1
			}
		}
	}
	if n == 0 {
		return 0, false, 0
	}
	return int32(255<<24 | r/n<<16 | g/n<<8 | b/n), ambient, visible
}

// ---- experience

func xpToReach(level int) int {
	l := float64(level)
	switch {
	case level <= 16:
		return level*level + 6*level
	case level <= 31:
		return int(2.5*l*l - 40.5*l + 360)
	}
	return int(4.5*l*l - 162.5*l + 2220)
}

func xpToComplete(level int) int {
	switch {
	case level <= 15:
		return 2*level + 7
	case level <= 30:
		return 5*level - 38
	}
	return 9*level - 158
}

const maxLevel = 24791

// Level is the player's experience level.
func (p *Player) Level() int { return p.level }

// SetLevel changes the level and keeps the way to the next one.
func (p *Player) SetLevel(n int) bool { return p.setXP(n, p.progress) }

// XP is all experience the player has, in points.
func (p *Player) XP() int {
	return xpToReach(p.level) + int(math.Round(p.progress*float64(xpToComplete(p.level))))
}

// AddXP gives experience points, or takes them.
func (p *Player) AddXP(points int) bool {
	total := max(0, min(p.XP()+points, xpToReach(maxLevel)))
	level := p.level
	for level > 0 && xpToReach(level) > total {
		level--
	}
	for level < maxLevel && xpToReach(level+1) <= total {
		level++
	}
	before := p.level
	if !p.setXP(level, float64(total-xpToReach(level))/float64(xpToComplete(level))) {
		return false
	}
	switch {
	case p.level/5 > before/5:
		p.sound(types.LevelSoundEvent_LEVELUP, 0x10000000*int64(min(30, p.level)/5))
	case points > 0:
		p.s.send(append(p.Viewers(), p), packet.LevelEventPacket_Create(types.LevelEvent_SOUND_ORB, 0, new(p.loc.Pos)))
	}
	return true
}

func (p *Player) setXP(level int, progress float64) bool {
	e := emit(p, &PlayerExperienceChangeEvent{Player: p, Level: max(0, min(level, maxLevel)), Progress: progress})
	if e.Cancelled() {
		return false
	}
	p.level, p.progress, p.dirtyAttributes = max(0, min(e.Level, maxLevel)), math.Max(0, math.Min(e.Progress, 1)), true
	return true
}
