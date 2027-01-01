package server

import (
	"math"
	"testing"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// duel makes two players next to each other. sent gets the packets of both.
func duel(t *testing.T, proto int64) (s *Server, a, b *Player, sent *[]packet.Packet) {
	sent = &[]packet.Packet{}
	s, c := setup(t, proto)
	s.defaultWorld.Wait(func() {
		a = c.p
		b = second(s, proto)
		w := s.DefaultWorld()
		at := w.SafeSpawn()
		at.Yaw, at.Pitch = 0, 0
		w.column(at.Block().Chunk())
		a.loc = at
		at.Pos.Z += 2
		b.loc = at
		b.mode = Survival
		a.see(b)
		b.see(a)
		a.known[a.loc.Block().Chunk()], b.known[a.loc.Block().Chunk()] = struct{}{}, struct{}{}
		collect(s, Monitor, sent)
	})
	return s, a, b, sent
}

// collect keeps what is sent from the loop that calls it. What other loops send meanwhile isn't part of a test.
func collect(s *Server, p Priority, sent *[]packet.Packet) {
	here := goroutine()
	On(&Context{Server: s}, p, func(e *PacketSendEvent) {
		if goroutine() == here {
			*sent = append(*sent, e.Packet)
		}
	})
}

func second(s *Server, proto int64) *Player {
	p := ghost(s, proto, nil)
	p.login.Name, p.nameTag = "Bea", "Bea"
	p.SetDisplayName("Bea")
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.players, "alex")
	s.players["bea"] = p
	for _, o := range s.online {
		if o != p {
			s.players["alex"] = o
		}
	}
	return p
}

// pass lets some ticks go by for players only.
func pass(ticks int, ps ...*Player) {
	for range ticks {
		for _, p := range ps {
			p.live()
		}
	}
}

func hit(a, b *Player) {
	a.handle(&packet.InventoryTransactionPacket{TrData: &types.UseItemOnEntityTransactionData{ActorRuntimeId: b.id, HotbarSlot: int64(a.held),
		ActionType: types.UseItemOnEntityTransactionData_ACTION_ATTACK}})
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestFight(t *testing.T) {
	for _, proto := range []int64{protocol.PROTOCOL_1_21_40, protocol.PROTOCOL_1_21_50, protocol.CURRENT_PROTOCOL} {
		s, a, b, sent := duel(t, proto)
		s.defaultWorld.Wait(func() {
			hit(a, b)
			if b.health != 19 || b.motion.Z <= 0 || !near(b.motion.Y, 0.4) {
				t.Errorf("a fist leaves %v, motion %v", b.health, b.motion)
			}
			hit(a, b) // too early
			if b.health != 19 {
				t.Errorf("no cooldown: %v", b.health)
			}
			a.SetHeldItem(item.Must("diamond_sword", 1))
			hit(a, b) // stronger, so what is more than the first hit counts
			if b.health != 12 {
				t.Errorf("a stronger hit leaves %v", b.health)
			}
			if a.HeldItem().Damage() != 1 {
				t.Errorf("the sword is worn by %d", a.HeldItem().Damage())
			}
			pass(hurtCooldown, a, b)
			b.health = 20
			for i, n := range []string{"diamond_helmet", "diamond_chestplate", "diamond_leggings", "diamond_boots"} {
				b.armor.SetItem(i, item.Must(n, 1))
			}
			hit(a, b)
			if !near(b.health, 20-8*0.2) || b.armor.Item(1).Damage() != 2 {
				t.Errorf("with armour: %v, worn by %d", b.health, b.armor.Item(1).Damage())
			}
			pass(hurtCooldown, a, b)
			b.health, a.fallen = 20, 0.5
			*sent = nil
			hit(a, b)
			if !near(b.health, 20-12*0.2) {
				t.Errorf("a critical hit leaves %v", b.health)
			}
			crit := false
			for _, pk := range *sent {
				if x, ok := pk.(*packet.AnimatePacket); ok && x.Action == packet.AnimatePacket_ACTION_CRITICAL_HIT && x.ActorRuntimeId == b.id {
					crit = true
				}
			}
			if !crit {
				t.Error("nobody sees the critical hit")
			}
			a.fallen = 0

			// What isn't allowed.
			nothing := func(why string) {
				t.Helper()
				pass(hurtCooldown+1, a, b)
				b.health = 20
				if hit(a, b); b.health != 20 {
					t.Errorf("%s: %v", why, b.health)
				}
			}
			s.Conf.PvP = false
			nothing("without pvp")
			s.Conf.PvP = true
			b.mode = Creative
			nothing("creative")
			b.mode, a.mode = Survival, Spectator
			nothing("by a spectator")
			a.mode = Survival
			b.loc.Pos.Z += 10
			nothing("from far away")
			b.loc.Pos.Z -= 10
			a.loc.Yaw = 180
			nothing("behind the back")
			a.loc.Yaw = 0
			a.unsee(b)
			nothing("someone invisible")
			a.see(b)

			// Thorns, and a fire sword.
			pass(hurtCooldown+1, a, b)
			b.health = 20
			b.armor.SetItem(1, item.Must("diamond_chestplate", 1).WithEnchantment(item.Thorns, 20))
			a.SetHeldItem(item.Must("iron_sword", 1).WithEnchantment(item.FireAspect, 2))
			hit(a, b)
			if a.health != 10 || b.fire != 160 {
				t.Errorf("thorns leave %v, fire for %d", a.health, b.fire)
			}
		})
		stop(t, s)
	}
}

func TestDeath(t *testing.T) {
	s, a, b, sent := duel(t, protocol.PROTOCOL_1_21_50)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := b.loc.World
		var message string
		On(&Context{Server: s}, Normal, func(e *PlayerDeathEvent) { message = e.Message })
		b.inv.SetItem(3, item.Must("dirt", 1).WithCount(40))
		b.inv.SetItem(4, item.Must("dirt", 1).WithCount(2).WithTag("minecraft:keep_on_death", nbt.Byte(1)))
		b.cursor.SetItem(0, item.Must("dirt", 1).WithCount(10))
		b.armor.SetItem(0, item.Must("iron_helmet", 1))
		b.offHand.SetItem(0, item.Must("shield", 1))
		b.AddXP(500)
		b.health = 0.5
		*sent = nil
		hit(a, b)
		if b.Alive() || b.health != 0 || message != "Bea was slain by Alex" {
			t.Errorf("alive with %v, %q", b.health, message)
			return
		}
		count := func() (n int) {
			for _, c := range w.chunks {
				for d := range c.items() {
					n += d.stack.Count
				}
			}
			return n
		}
		if n := count(); n != 52 || b.inv.Count(item.Must("dirt", 1).WithTag("minecraft:keep_on_death", nbt.Byte(1))) != 2 || !b.armor.Item(0).Empty() || b.level != 0 {
			t.Errorf("%d items on the ground, inventory %v", n, b.inv.Items())
		}
		var died, screen bool
		for _, pk := range *sent {
			switch pk := pk.(type) {
			case *packet.ActorEventPacket:
				died = died || pk.EventId == types.ActorEvent_DEATH_ANIMATION
			case *packet.RespawnPacket:
				screen = pk.RespawnState == packet.RespawnPacket_SEARCHING_FOR_SPAWN
			}
		}
		if !died || !screen {
			t.Error("the client doesn't know about the death")
		}

		// A dead player can't do anything, and dies only once.
		before := b.loc
		b.handle(&packet.PlayerAuthInputPacket{Position: Vec3{X: before.Pos.X + 1, Y: before.Pos.Y + eyeHeight, Z: before.Pos.Z}})
		hit(b, a)
		b.Damage(5, ByFire)
		b.SetHealth(20)
		b.Heal(5, HealCustom)
		if b.loc != before || a.health != 20 || b.health != 0 || count() != 52 || b.AddEffect(effect.Effect{Type: effect.Speed, Duration: 20}) {
			t.Error("the dead player acts")
		}
		w.SetTime(0)
		pass(19, a, b)
		if _, ok := a.seen[b]; !ok {
			t.Error("the body disappeared at once")
		}
		if pass(1, a, b); len(b.Viewers()) != 0 {
			t.Error("the body doesn't disappear")
		}
		a.updateSeen()
		if len(b.Viewers()) != 0 {
			t.Error("the body came back")
		}

		*sent = nil
		b.handle(&packet.RespawnPacket{RespawnState: packet.RespawnPacket_CLIENT_READY_TO_SPAWN})
		if r, ok := (*sent)[0].(*packet.RespawnPacket); !ok || r.RespawnState != packet.RespawnPacket_READY_TO_SPAWN {
			t.Error("no answer to the respawn packet")
		}
		b.handle(&packet.PlayerActionPacket{Action: types.PlayerAction_RESPAWN})
		if !b.Alive() || b.health != 20 || b.food != 20 || len(b.Viewers()) != 1 {
			t.Errorf("came back with %v, %d; seen by %d", b.health, b.food, len(b.Viewers()))
		}
		if hit(a, b); b.health != 20 {
			t.Error("not safe after the respawn")
		}
		pass(61, a, b)
		if hit(a, b); b.health >= 20 {
			t.Error("safe for too long")
		}

		// A totem saves once, and not from /kill.
		pass(20, a, b)
		b.offHand.SetItem(0, item.Must("totem_of_undying", 1))
		if b.Damage(100, ByAttack); b.health != 1 || !b.offHand.Item(0).Empty() || !b.has(effect.Regeneration) {
			t.Errorf("the totem leaves %v", b.health)
		}
		b.offHand.SetItem(0, item.Must("totem_of_undying", 1))
		b.mode = Creative
		if b.Kill(); b.Alive() {
			t.Error("/kill doesn't kill")
		}
	})
}

func TestFalling(t *testing.T) {
	s, a, _, _ := duel(t, protocol.PROTOCOL_1_21_50)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := a.loc.World
		floor := a.loc.Pos
		ground := blockAt(Vec3{X: floor.X, Y: floor.Y - 0.5, Z: floor.Z})
		drop := func(height float64) float64 {
			a.health, a.hurtTicks, a.fallen, a.food = 20, 0, 0, 20
			a.loc.Pos = Vec3{X: floor.X, Y: floor.Y + height, Z: floor.Z}
			for y := height; y > 0; y -= 0.9 {
				a.move(offset(Vec3{X: floor.X, Y: floor.Y + y, Z: floor.Z}), 0, 0, 0)
			}
			a.move(offset(floor), 0, 0, 0)
			a.move(offset(floor), 0, 0, 0)
			return 20 - a.health
		}
		for _, x := range []struct{ height, damage float64 }{{1.25, 0}, {3, 0}, {4, 1}, {10, 7}, {22, 19}} {
			if got := drop(x.height); got != x.damage {
				t.Errorf("%v blocks hurt %v", x.height, got)
			}
		}
		w.SetBlock(ground, block.Of("hay_block"))
		if got := drop(20); got != 1 {
			t.Errorf("hay: %v", got)
		}
		w.SetBlock(ground, block.Of("slime"))
		if got := drop(20); got != 0 {
			t.Errorf("slime: %v", got)
		}
		w.SetBlock(ground, block.Of("stone"))
		w.SetBlock(side(ground, block.Up), block.Of("water"))
		if got := drop(20); got != 0 {
			t.Errorf("water: %v", got)
		}
		w.SetBlock(side(ground, block.Up), block.Air())
		a.AddEffect(effect.Effect{Type: effect.JumpBoost, Duration: 1000, Amplifier: 1})
		if got := drop(10); got != 5 {
			t.Errorf("with jump boost: %v", got)
		}
		a.ClearEffects()
		a.allowFlight = true
		if got := drop(10); got != 0 {
			t.Errorf("a flying player: %v", got)
		}
		a.allowFlight = false
		a.fallen = 50
		a.Teleport(Location{World: w, Pos: floor})
		a.move(offset(floor), 0, 0, 0)
		if a.move(offset(floor), 0, 0, 0); a.health != 13 && a.health != 20 {
			t.Errorf("a teleport hurts: %v", a.health)
		}
		if drop(40); a.Alive() {
			t.Error("40 blocks don't kill")
		}
	})
}

func TestPlaces(t *testing.T) {
	s, a, _, _ := duel(t, protocol.PROTOCOL_1_21_50)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := a.loc.World
		feet := a.loc.Block()
		head := side(feet, block.Up)
		reset := func() {
			for _, at := range []world.BlockPos{feet, head} {
				w.SetBlock(at, block.Air())
			}
			a.health, a.hurtTicks, a.fire, a.air, a.food, a.saturation, a.foodTicks = 20, 0, 0, fullAir, 10, 0, 1
			a.loc.Pos = Vec3{X: float64(feet.X) + 0.5, Y: float64(feet.Y), Z: float64(feet.Z) + 0.5}
		}
		reset()
		w.SetBlock(feet, block.Of("lava"))
		if pass(1, a); a.health != 16 || !a.Burning() {
			t.Errorf("lava leaves %v", a.health)
		}
		w.SetBlock(feet, block.Of("water"))
		if pass(1, a); a.Burning() {
			t.Error("water doesn't put out the fire")
		}
		reset()
		a.SetOnFire(2)
		if pass(41, a); a.health != 18 || a.Burning() {
			t.Errorf("2 seconds of fire leave %v", a.health)
		}
		reset()
		a.AddEffect(effect.Effect{Type: effect.FireResistance, Duration: 100})
		w.SetBlock(feet, block.Of("lava"))
		if pass(20, a); a.health != 20 {
			t.Errorf("fire resistance: %v", a.health)
		}
		a.ClearEffects()
		reset()
		w.SetBlock(head, block.Of("stone"))
		if pass(1, a); a.health != 19 {
			t.Errorf("inside a stone: %v", a.health)
		}
		reset()
		w.SetBlock(head, block.Of("glass"))
		if pass(1, a); a.health != 20 {
			t.Errorf("inside glass: %v", a.health)
		}
		reset()
		w.SetBlock(feet, block.Of("water"))
		w.SetBlock(head, block.Of("water"))
		if pass(319, a); a.health != 20 {
			t.Errorf("drowns too early: %v", a.health)
		}
		if pass(1, a); a.health != 18 {
			t.Errorf("doesn't drown: %v", a.health)
		}
		reset()
		a.loc.Pos.Y = w.VoidY - 1
		if pass(11, a); a.Alive() {
			t.Error("the void doesn't kill")
		}
	})
}

func TestHungerAndEffects(t *testing.T) {
	s, a, _, _ := duel(t, protocol.PROTOCOL_1_21_50)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		a.loc.World.SetDifficulty(2)
		use := func() {
			a.handle(&packet.InventoryTransactionPacket{TrData: &types.UseItemTransactionData{ActionType: types.UseItemTransactionData_ACTION_CLICK_AIR,
				HotbarSlot: int64(a.held)}})
		}
		a.food, a.saturation = 10, 0
		a.SetHeldItem(item.Must("bread", 1).WithCount(3))
		use()
		pass(5, a)
		if use(); a.food != 10 || a.HeldItem().Count != 3 {
			t.Error("eaten too fast")
		}
		pass(27, a)
		if use(); a.food != 15 || !near(a.saturation, 6) || a.HeldItem().Count != 2 || a.using {
			t.Errorf("bread gives %d and %v, %v left", a.food, a.saturation, a.HeldItem())
		}
		// Changing the food while eating starts anew.
		use()
		pass(30, a)
		a.SetHeldItem(item.Must("cooked_beef", 1))
		if use(); a.food != 15 {
			t.Error("another food was eaten")
		}
		a.SetHeldItem(item.Must("mushroom_stew", 1))
		use()
		pass(32, a)
		if use(); a.food != 20 || a.HeldItem().Name != "minecraft:bowl" {
			t.Errorf("stew: %d, %v", a.food, a.HeldItem())
		}
		a.SetHeldItem(item.Must("bread", 1))
		if use(); a.using {
			t.Error("eats without hunger")
		}
		a.SetHeldItem(item.Must("golden_apple", 1))
		use()
		pass(32, a)
		if use(); a.absorption != 4 || !a.has(effect.Regeneration) {
			t.Errorf("golden apple: %v %v", a.absorption, a.Effects())
		}
		if a.Damage(3, ByCustom); a.absorption != 1 || a.health != 20 {
			t.Errorf("absorption %v, health %v", a.absorption, a.health)
		}
		a.SetHeldItem(item.Must("milk_bucket", 1))
		use()
		pass(32, a)
		if use(); len(a.effects) != 0 || a.absorption != 0 || a.HeldItem().Name != "minecraft:bucket" {
			t.Errorf("milk: %v, %v, %v", a.Effects(), a.absorption, a.HeldItem())
		}

		// Healing by food, starving, and exhaustion.
		a.health, a.food, a.saturation, a.foodTicks, a.exhaustion = 10, 20, 5, 0, 0
		if pass(80, a); a.health != 11 || a.saturation != 4 {
			t.Errorf("healed to %v, saturation %v", a.health, a.saturation)
		}
		a.health, a.food, a.saturation, a.foodTicks, a.exhaustion = 2, 0, 0, 0, 0
		if pass(400, a); a.health != 1 {
			t.Errorf("starved to %v", a.health)
		}

		// Effects.
		a.health, a.food = 20, 10
		if !a.AddEffect(effect.Effect{Type: effect.Speed, Duration: 100, Amplifier: 1}) || a.AddEffect(effect.Effect{Type: effect.Speed, Duration: 1000}) {
			t.Error("a weaker effect replaced a stronger one")
		}
		if !near(a.walkSpeed(), 0.14) {
			t.Errorf("speed %v", a.walkSpeed())
		}
		if pass(100, a); a.has(effect.Speed) || !near(a.walkSpeed(), 0.1) {
			t.Error("the effect doesn't end")
		}
		a.AddEffect(effect.Effect{Type: effect.Poison, Duration: 2000, Amplifier: 1})
		if pass(1000, a); a.health != 1 {
			t.Errorf("poison leaves %v", a.health)
		}
		a.ClearEffects()
		a.AddEffect(effect.Effect{Type: effect.HealthBoost, Duration: 100})
		a.AddEffect(effect.Effect{Type: effect.InstantHealth, Duration: 1, Amplifier: 3})
		a.AddEffect(effect.Effect{Type: effect.HealthBoost, Duration: 100, Amplifier: 1})
		if a.maxHealth != 28 || a.health != 24 {
			t.Errorf("health boost: %v of %v", a.health, a.maxHealth)
		}
		if a.ClearEffects(); a.maxHealth != 20 || a.health != 20 {
			t.Errorf("after the health boost: %v of %v", a.health, a.maxHealth)
		}

		// Experience.
		for _, x := range [][3]int{{7, 1, 0}, {345, 15, 30}, {1395, 30, 0}, {1395 + 112 + 50, 31, 50}} {
			a.setXP(0, 0)
			if a.AddXP(x[0]); a.level != x[1] || a.XP() != x[0] || int(math.Round(a.progress*float64(xpToComplete(a.level)))) != x[2] {
				t.Errorf("%d points: level %d + %v", x[0], a.level, a.progress)
			}
		}
		if a.AddXP(-1557); a.level != 0 || a.XP() != 0 {
			t.Errorf("level %d", a.level)
		}
	})
}

func TestLifeIsSaved(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		dir := t.TempDir()
		d, _ := loadPlayerData(dir, "Steve")
		p := fake(s, "Steve")
		p.joined.Store(true)
		p.home.Store(s.defaultWorld)
		p.loc = s.DefaultWorld().SafeSpawn()
		p.AddEffect(effect.Effect{Type: effect.HealthBoost, Duration: effect.Forever, Amplifier: 1, Hidden: true})
		p.AddEffect(effect.Effect{Type: effect.Slowness, Duration: 777, Amplifier: 200, Ambient: true})
		p.SetHealth(23.5)
		p.SetAbsorption(3)
		p.SetHunger(7)
		p.SetSaturation(1.5)
		p.setXP(12, 0.25)
		p.exhaustion, p.air, p.fire = 2.5, 120, 60
		p.SetSpawn(&Location{World: p.loc.World, Pos: Vec3{X: 5.5, Y: 60, Z: -7.5}})
		load := func() *Player {
			d.set(p)
			if err := d.save(); err != nil {
				t.Error(err)
			}
			e, err := loadPlayerData(dir, "Steve")
			if err != nil {
				t.Fatal(err)
			}
			q := fake(s, "Steve")
			q.home.Store(s.defaultWorld)
			e.loadLife(q)
			return q
		}
		q := load()
		if q.health != 23.5 || q.maxHealth != 28 || q.absorption != 3 || q.food != 7 || q.saturation != 1.5 || q.level != 12 || q.progress != 0.25 ||
			q.exhaustion != 2.5 || q.air != 120 || q.fire != 60 || q.respawnAt == nil || *q.respawnAt != *p.respawnAt {
			t.Errorf("%+v", q)
		}
		if len(q.effects) != 2 || q.effects[effect.Slowness] != p.effects[effect.Slowness] || q.effects[effect.HealthBoost] != p.effects[effect.HealthBoost] {
			t.Errorf("effects %v", q.Effects())
		}
		p.SetHealth(0)
		if q = load(); q.health != 20 || q.dead || q.loc != *p.respawnAt || len(q.effects) != 0 {
			t.Errorf("a dead player comes back with %v at %v", q.health, q.loc)
		}
	})
}

func TestLifeCommands(t *testing.T) {
	s, a, b, _ := duel(t, protocol.PROTOCOL_1_21_50)
	defer stop(t, s)
	run := func(line string) {
		s.Wait(func() { s.Execute(s.Console(), line) })
		s.defaultWorld.Wait(func() {}) // the command goes on there
	}
	func() {
		run("effect Alex speed 10 2")
		if e, _ := a.Effect(effect.Speed); e.Duration != 200 || e.Amplifier != 2 {
			t.Errorf("%+v", e)
		}
		run("effect Alex speed 0")
		run("effect Alex minecraft:night_vision infinite 0 true")
		if e, _ := a.Effect(effect.NightVision); e.Duration != effect.Forever || !e.Hidden || a.has(effect.Speed) {
			t.Errorf("%+v", a.Effects())
		}
		run("effect Alex clear")
		run("xp 5L Alex")
		run("xp 3 Alex")
		if a.level != 5 || a.XP() != xpToReach(5)+3 || len(a.effects) != 0 {
			t.Errorf("level %d, %d points", a.level, a.XP())
		}
		s.defaultWorld.Wait(func() { a.SetHeldItem(item.Must("diamond_sword", 1)) })
		run("enchant Alex sharpness 3")
		run("enchant Alex sharpness 9")
		if l := a.HeldItem().Enchantment(item.Sharpness); l != 3 {
			t.Errorf("sharpness %d", l)
		}
		run("kill Bea")
		if b.Alive() || !a.Alive() {
			t.Error("the wrong one died")
		}
	}()
}
