package server

import (
	"math"
	"slices"
	"strings"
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

// ticks lets time go by for a world and its players.
func (w *World) ticks(n int) {
	for range n {
		w.now++
		for _, p := range w.players {
			p.live()
		}
		w.tickSleep()
		w.tickScheduled()
		w.tickEntities()
	}
}

func each[E Entity](w *World) (out []E) {
	for _, e := range w.Entities() {
		if x, ok := e.(E); ok {
			out = append(out, x)
		}
	}
	return out
}

func count[P packet.Packet](sent []packet.Packet) (n int) {
	for _, pk := range sent {
		if _, ok := pk.(P); ok {
			n++
		}
	}
	return n
}

func potion(name string, kind int) item.Stack {
	s := item.Must(name, 1)
	s.Meta = kind
	return s
}

// shootingRange is a duel on flat stone at y 64, far from anything else, 10 blocks apart, looking at each other along z.
func shootingRange(t *testing.T, proto int64) (s *Server, w *World, a, b *Player, sent *[]packet.Packet) {
	s, a, b, sent = duel(t, proto)
	w = s.defaultWorld
	w.Wait(func() {
		for x := int32(0); x < 16; x++ {
			for z := int32(0); z < 32; z++ {
				w.set(pos(x, 63, z), block.Of("stone"))
			}
		}
		a.loc.Pos, b.loc.Pos = Vec3{X: 8.5, Y: 64, Z: 4.5}, Vec3{X: 8.5, Y: 64, Z: 14.5}
		a.loc.Yaw, a.loc.Pitch = 0, 0
		a.mode, b.mode = Survival, Survival
		for _, p := range []*Player{a, b} {
			p.safeTicks = 0
			for z := int32(0); z < 2; z++ {
				w.column(world.ChunkPos{Z: z}).viewers[p] = struct{}{}
				p.known[world.ChunkPos{Z: z}] = struct{}{}
			}
		}
	})
	return
}

func shoot(p *Player, w *World, ticks int) {
	p.useHeld()
	w.ticks(ticks)
	p.handle(&packet.InventoryTransactionPacket{TrData: &types.ReleaseItemTransactionData{HotbarSlot: int64(p.held)}})
}

func TestBow(t *testing.T) {
	for _, proto := range []int64{protocol.PROTOCOL_1_21_40, protocol.PROTOCOL_1_26_70} {
		s, w, a, b, sent := shootingRange(t, proto)
		w.Wait(func() {
			a.SetHeldItem(item.Must("bow", 1))
			if a.useHeld(); a.using {
				t.Error("a bow without arrows")
			}
			a.inv.SetItem(20, item.Must("arrow", 3))
			if shoot(a, w, 3); len(each[*Projectile](w)) != 0 || a.inv.Count(item.Must("arrow", 1)) != 3 {
				t.Error("shot too early")
			}
			var hit *ProjectileHitEvent
			ctx := &Context{Server: s}
			On(ctx, Normal, func(e *ProjectileHitEvent) { hit = e })
			shoot(a, w, 25)
			arrows := each[*Projectile](w)
			if len(arrows) != 1 || !arrows[0].Critical || a.inv.Count(item.Must("arrow", 1)) != 2 || a.HeldItem().Damage() != 1 || a.using {
				t.Errorf("arrows %v, %d left, bow %v", arrows, a.inv.Count(item.Must("arrow", 1)), a.HeldItem())
				return
			}
			w.ticks(6)
			if hit == nil || hit.Player != b || b.health > 14 || b.health < 10 || b.motion.Z < 0 || !arrows[0].Removed() || b.lastDamage.Attacker != a {
				t.Errorf("hit %+v, health %v", hit, b.health)
			}
			// The pushing stands in the packets, as the player's own motion is forgotten after a tick.
			pushed := false
			for _, pk := range *sent {
				if m, ok := pk.(*packet.SetActorMotionPacket); ok && m.ActorRuntimeId == b.id {
					pushed = m.Motion.Z > 0.3
				}
			}
			if !pushed {
				t.Error("the arrow didn't push")
			}

			// Into a wall, and back out of it.
			for y := int32(64); y < 68; y++ {
				w.set(pos(8, y, 9), block.Of("dirt"))
			}
			hit = nil
			shoot(a, w, 25)
			w.ticks(5)
			arrow := each[*Projectile](w)[0]
			if hit == nil || hit.Block == nil || hit.Block.Pos.Z != 9 || hit.Block.Face != block.North || !arrow.InBlock() || !near(arrow.pos.Z, 9) || arrow.Critical {
				t.Errorf("hit %+v, arrow at %v", hit, arrow.pos)
				return
			}
			saved := arrow.save()
			a.loc.Pos.Z = 7.8
			w.ticks(1)
			if !arrow.Removed() || a.inv.Count(item.Must("arrow", 1)) != 2 {
				t.Errorf("not picked up; %d arrows", a.inv.Count(item.Must("arrow", 1)))
			}
			a.loc.Pos.Z = 1.5
			c := w.column(world.ChunkPos{})
			c.Entities = append(c.Entities, saved)
			if w.takeEntities(c); len(c.Entities) != 0 || len(each[*Projectile](w)) != 1 {
				t.Errorf("%d saved entities left", len(c.Entities))
				return
			}
			arrow = each[*Projectile](w)[0]
			if w.ticks(3); !arrow.InBlock() {
				t.Error("the loaded arrow isn't in the wall")
			}
			for y := int32(64); y < 68; y++ {
				w.set(pos(8, y, 9), block.Air())
			}
			if w.ticks(40); !arrow.InBlock() || !near(arrow.pos.Y, 64) {
				t.Errorf("the arrow should have fallen: %v", arrow.pos)
			}
			arrow.stuck = arrowLife
			if w.ticks(1); !arrow.Removed() {
				t.Error("the arrow stays for ever")
			}

			s.Conf.PvP = false
			b.health, b.hurtTicks = 20, 0
			shoot(a, w, 25)
			if w.ticks(10); b.health != 20 {
				t.Error("hurt without PvP")
			}
			s.Conf.PvP = true
			// Infinity and creative cost nothing.
			a.SetHeldItem(item.Must("bow", 1).WithEnchantment(item.Infinity, 1).WithEnchantment(item.Power, 5))
			n := a.inv.Count(item.Must("arrow", 1))
			shoot(a, w, 25)
			if x := each[*Projectile](w); a.inv.Count(item.Must("arrow", 1)) != n || len(x) != 1 || x[0].Pickup != PickupCreative || x[0].Damage != 5 {
				t.Errorf("infinity: %v", x)
			}
		})
		stop(t, s)
	}
}

func TestThrowing(t *testing.T) {
	s, w, a, b, sent := shootingRange(t, protocol.PROTOCOL_1_21_50)
	defer stop(t, s)
	w.Wait(func() {
		a.SetHeldItem(item.Must("snowball", 3))
		a.useHeld()
		w.ticks(10)
		if b.health != 20 || b.lastDamage == nil || b.lastDamage.Projectile == nil || a.HeldItem().Count != 2 || len(each[*Projectile](w)) != 0 {
			t.Errorf("snowball: health %v, %v, %d in the air", b.health, a.HeldItem(), len(each[*Projectile](w)))
		}

		b.loc.Pos = Vec3{X: 2, Y: 64, Z: 30}
		for y := int32(64); y < 68; y++ {
			w.set(pos(8, y, 12), block.Of("stone"))
		}
		a.SetHeldItem(item.Must("ender_pearl", 5))
		a.useHeld()
		if a.useHeld(); a.HeldItem().Count != 4 {
			t.Error("no cooldown for pearls")
		}
		w.ticks(20)
		if v := a.loc.Pos; a.health != 15 || v.Z < 10 || v.Z > 11.75 || v.Y < 64 {
			t.Errorf("pearl: at %v with %v", v, a.health)
		}
		for y := int32(64); y < 68; y++ {
			w.set(pos(8, y, 12), block.Air())
		}

		// A splash potion of healing (25) helps the thrower at their feet; one of poison (26) lasts shorter from afar.
		a.loc.Pitch, a.health = 90, 5
		a.SetHeldItem(potion("splash_potion", 21))
		a.useHeld()
		w.ticks(20)
		if a.health <= 5 || a.HeldItem().Count != 0 {
			t.Errorf("healing: %v, %v", a.health, a.HeldItem())
		}
		a.SetHeldItem(potion("splash_potion", 14)) // speed
		a.useHeld()
		w.ticks(20)
		if e, ok := a.effects[effect.Speed]; !ok || e.Duration >= 3600*3/4 || e.Duration < 600 {
			t.Errorf("speed: %+v", a.effects)
		}

		a.ClearEffects()
		a.loc.Pos.Y = 64
		a.SetHeldItem(potion("lingering_potion", 14))
		a.useHeld()
		w.ticks(40)
		if len(each[*Cloud](w)) != 1 || !a.has(effect.Speed) {
			t.Errorf("%d clouds, effects %v", len(each[*Cloud](w)), a.effects)
		}
		if w.ticks(700); len(each[*Cloud](w)) != 0 {
			t.Error("the cloud stays")
		}

		a.setXP(0, 0)
		a.SetHeldItem(item.Must("experience_bottle", 1))
		a.useHeld()
		if w.ticks(100); a.XP() < 3 || a.XP() > 11 || len(each[*Orb](w)) != 0 {
			t.Errorf("bottle: %d points, %d orbs left", a.XP(), len(each[*Orb](w)))
		}

		// A trident comes back into the hand.
		a.loc.Pitch = 20
		trident := item.Must("trident", 1)
		a.SetHeldItem(trident)
		shoot(a, w, 25)
		if w.ticks(20); !a.HeldItem().Empty() || len(each[*Projectile](w)) != 1 || !each[*Projectile](w)[0].InBlock() {
			t.Errorf("trident: %v", a.HeldItem())
			return
		}
		a.loc.Pos = each[*Projectile](w)[0].pos
		if w.ticks(1); a.inv.Count(trident.WithDamage(1)) != 1 {
			t.Errorf("trident not back: %v", a.inv.Items())
		}
		if count[*packet.TakeItemActorPacket](*sent) == 0 {
			t.Error("nobody saw it being picked up")
		}
	})
}

func TestRay(t *testing.T) {
	s, w, _, _, _ := shootingRange(t, protocol.PROTOCOL_1_21_50)
	defer stop(t, s)
	w.Wait(func() {
		w.set(pos(4, 65, 4), block.Of("stone"))
		for _, x := range []struct {
			from, to Vec3
			ok       bool
			face     block.Face
			at       Vec3
		}{
			{Vec3{X: 1.5, Y: 65.5, Z: 4.5}, Vec3{X: 9.5, Y: 65.5, Z: 4.5}, true, block.West, Vec3{X: 4, Y: 65.5, Z: 4.5}},
			{Vec3{X: 9.5, Y: 65.5, Z: 4.5}, Vec3{X: 1.5, Y: 65.5, Z: 4.5}, true, block.East, Vec3{X: 5, Y: 65.5, Z: 4.5}},
			{Vec3{X: 4.5, Y: 70, Z: 4.5}, Vec3{X: 4.5, Y: 60, Z: 4.5}, true, block.Up, Vec3{X: 4.5, Y: 66, Z: 4.5}},
			{Vec3{X: 1.5, Y: 65.5, Z: 4.5}, Vec3{X: 3.9, Y: 65.5, Z: 4.5}, false, 0, Vec3{}},
			{Vec3{X: 1.5, Y: 67.5, Z: 4.5}, Vec3{X: 9.5, Y: 67.5, Z: 4.5}, false, 0, Vec3{}},
			{Vec3{X: 1.5, Y: 62.5, Z: 1.5}, Vec3{X: 7.5, Y: 68.5, Z: 7.5}, true, block.Down, Vec3{X: 2, Y: 63, Z: 2}},
		} {
			h, ok := w.RayBlock(x.from, x.to)
			if ok != x.ok || ok && (dist2(h.At, x.at) > 1e-9) || ok && x.face != block.Down && h.Face != x.face {
				t.Errorf("%v to %v: %v %+v", x.from, x.to, ok, h)
			}
		}
	})
}

func TestOrbs(t *testing.T) {
	s, w, a, b, _ := shootingRange(t, protocol.PROTOCOL_1_21_50)
	defer stop(t, s)
	w.Wait(func() {
		b.loc.Pos = Vec3{X: 2, Y: 64, Z: 30}
		w.DropXP(Vec3{X: 8.5, Y: 65, Z: 7}, 1000)
		sum := 0
		for _, o := range each[*Orb](w) {
			sum += o.Points()
		}
		if sum != 1000 {
			t.Errorf("%d points in orbs", sum)
		}
		a.setXP(0, 0)
		if w.ticks(200); a.XP() != 1000 || len(each[*Orb](w)) != 0 {
			t.Errorf("%d points, %d orbs left", a.XP(), len(each[*Orb](w)))
		}
		// Mending comes first.
		a.SetHeldItem(item.Must("diamond_pickaxe", 1).WithEnchantment(item.Mending, 1).WithDamage(30))
		if a.takeXP(20); a.HeldItem().Damage() != 0 || a.XP() != 1005 {
			t.Errorf("mending: %v, %d points", a.HeldItem(), a.XP())
		}
		// Ores, but not with silk touch.
		w.set(pos(7, 64, 5), block.Of("diamond_ore"))
		a.SetHeldItem(item.Must("diamond_pickaxe", 1))
		a.setXP(0, 0)
		if x := blockXP(block.Of("diamond_ore"), a.HeldItem()); x < 3 || x > 7 {
			t.Errorf("diamond ore gives %d", x)
		}
		if blockXP(block.Of("diamond_ore"), a.HeldItem().WithEnchantment(item.SilkTouch, 1)) != 0 || blockXP(block.Of("diamond_ore"), item.Stack{}) != 0 || blockXP(block.Of("stone"), a.HeldItem()) != 0 {
			t.Error("experience from nothing")
		}
		// What a dead player had.
		b.setXP(5, 0)
		b.Kill()
		sum = 0
		for _, o := range each[*Orb](w) {
			sum += o.Points()
		}
		if sum != 35 || b.XP() != 0 {
			t.Errorf("a dead player leaves %d points", sum)
		}
	})
}

func TestMobs(t *testing.T) {
	s, w, a, b, sent := shootingRange(t, protocol.PROTOCOL_1_26_70)
	defer stop(t, s)
	w.Wait(func() {
		b.loc.Pos = Vec3{X: 2, Y: 64, Z: 30}
		if w.SpawnMob("nothing_like_this", a.loc) != nil {
			t.Error("there's a mob that doesn't exist")
		}
		z := w.SpawnMob("zombie", Location{Pos: Vec3{X: 8.5, Y: 66, Z: 6.5}})
		if w.ticks(20); !near(z.pos.Y, 64) || !z.onGround || z.health != 20 {
			t.Errorf("zombie at %v with %v", z.pos, z.health)
			return
		}
		touch := func(e Entity, action int64) {
			a.handle(&packet.InventoryTransactionPacket{TrData: &types.UseItemOnEntityTransactionData{ActorRuntimeId: e.ID(), HotbarSlot: int64(a.held), ActionType: action}})
		}
		attack := func() { touch(z, types.UseItemOnEntityTransactionData_ACTION_ATTACK) }
		a.SetHeldItem(item.Must("diamond_sword", 1))
		attack()
		attack() // too soon
		if z.health != 12 || a.HeldItem().Damage() != 1 {
			t.Errorf("a diamond sword leaves %v; %v", z.health, a.HeldItem())
		}
		if w.ticks(12); z.pos.Z < 6.9 || !near(z.pos.Y, 64) {
			t.Errorf("not pushed: %v", z.pos)
		}
		z.SetNameTag("Bob")
		saved := z.save()
		var death *MobDeathEvent
		On(&Context{Server: s}, Normal, func(e *MobDeathEvent) { death = e; e.Drops = []item.Stack{item.Must("emerald", 2)}; e.XP = 10 })
		attack()
		w.ticks(12)
		z.Teleport(Location{Pos: Vec3{X: 8.5, Y: 64, Z: 6.5}})
		if attack(); z.Alive() || death == nil || death.Killer != a || z.save() != nil {
			t.Errorf("still alive with %v", z.health)
			return
		}
		if w.ticks(30); !z.Removed() {
			t.Error("the body stays")
		}
		w.ticks(100)
		if a.inv.Count(item.Must("emerald", 1)) != 2 && len(w.items()) != 1 || a.XP() == 0 && len(each[*Orb](w)) == 0 {
			t.Error("nothing fell out")
		}
		c := w.column(world.ChunkPos{})
		odd := nbt.NewCompound().SetString("identifier", "SomePlugin").SetTag("Pos", vecList(Vec3{X: 1, Y: 64, Z: 1}))
		c.Entities = append(c.Entities, saved, odd)
		w.takeEntities(c)
		if m := each[*Mob](w); len(m) != 1 || m[0].health != 12 || m[0].NameTag() != "Bob" || len(c.Entities) != 1 || c.Entities[0] != odd {
			t.Errorf("loaded %v, %d left", m, len(c.Entities))
			return
		}
		z = each[*Mob](w)[0]
		z.hurtTicks = 0
		w.Launch(ArrowProjectile, a, Vec3{X: z.pos.X, Y: 65.5, Z: z.pos.Z - 2}, Vec3{Z: 2}, item.Stack{})
		if w.ticks(3); z.health != 8 {
			t.Errorf("an arrow leaves %v", z.health)
		}
		if w.removeKind("mobs") != 1 || len(each[*Mob](w)) != 0 {
			t.Error("mobs not removed")
		}

		// A fall, and a spawn egg.
		v := w.SpawnMob("cow", Location{Pos: Vec3{X: 4.5, Y: 72, Z: 4.5}})
		if w.ticks(40); v.health != 5 {
			t.Errorf("after falling 8 blocks the cow has %v", v.health)
		}
		w.ticks(100)
		v.Teleport(Location{Pos: Vec3{X: 5.5, Y: 67, Z: 4.5}})
		if w.ticks(30); !near(v.pos.Y, 64) || !v.onGround {
			t.Errorf("after a teleport the cow hangs at %v", v.pos)
		}
		a.SetHeldItem(item.Must("villager_spawn_egg", 2).WithCustomName("Seller"))
		a.handle(&packet.InventoryTransactionPacket{TrData: &types.UseItemTransactionData{ActionType: types.UseItemTransactionData_ACTION_CLICK_BLOCK,
			BlockPosition: netPos(pos(9, 63, 6)), Face: 1, HotbarSlot: int64(a.held), ClickPosition: Vec3{X: 0.5, Y: 1, Z: 0.5}}})
		found := false
		for _, m := range each[*Mob](w) {
			found = found || strings.Contains(m.Kind(), "villager") && m.NameTag() == "Seller" && near(m.pos.Y, 64)
		}
		if !found || a.HeldItem().Count != 1 {
			t.Errorf("the egg gave %v", each[*Mob](w))
		}
		if count[*packet.AddActorPacket](*sent) == 0 {
			t.Error("nobody saw the mobs")
		}
	})
}

func testSkin(t *testing.T) *Skin {
	s, err := NewSkin("test", 64, 64, make([]byte, 64*64*4), "", "")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNPCsAndTexts(t *testing.T) {
	s, w, a, b, sent := shootingRange(t, protocol.PROTOCOL_1_21_40)
	defer stop(t, s)
	w.Wait(func() {
		if _, err := NewSkin("x", 64, 64, make([]byte, 5), "", ""); err == nil {
			t.Error("a skin of 5 bytes")
		}
		clicks := 0
		n := w.SpawnNPC(Location{Pos: Vec3{X: 8.5, Y: 64, Z: 7.5}}, "§aShop\n§7Click", testSkin(t))
		n.OnClick = func(p *Player) {
			if p == a {
				clicks++
			}
		}
		n.SetHeldItem(item.Must("diamond", 1))
		n.SetArmor(item.Must("iron_helmet", 1), item.Stack{}, item.Stack{}, item.Must("iron_boots", 1))
		if n.save() != nil {
			t.Error("it's saved without Keep")
		}
		touch := func(action int64) {
			a.handle(&packet.InventoryTransactionPacket{TrData: &types.UseItemOnEntityTransactionData{ActorRuntimeId: n.id, HotbarSlot: int64(a.held), ActionType: action}})
		}
		touch(types.UseItemOnEntityTransactionData_ACTION_INTERACT)
		if touch(types.UseItemOnEntityTransactionData_ACTION_ATTACK); clicks != 1 {
			t.Errorf("%d clicks", clicks)
		}
		w.ticks(6)
		if touch(types.UseItemOnEntityTransactionData_ACTION_ATTACK); clicks != 2 {
			t.Errorf("%d clicks", clicks)
		}
		*sent = nil
		n.Watches = 5
		w.ticks(4)
		turned := false
		for _, pk := range *sent {
			if m, ok := pk.(*packet.MoveActorAbsolutePacket); ok && m.ActorRuntimeId == n.id {
				turned = math.Abs(math.Abs(m.Yaw)-180) < 1
			}
		}
		if !turned || n.yaw != 0 {
			t.Error("the NPC doesn't look at the player")
		}

		x := w.SpawnText(Vec3{X: 5, Y: 66, Z: 5}, "Hello")
		a.ViewEntity(x, View{NameTag: "Hello Alex"})
		*sent = nil
		a.hideEntities(x.col)
		a.showEntities(x.col)
		last := ""
		for _, pk := range *sent {
			if d, ok := pk.(*packet.SetActorDataPacket); ok && d.ActorRuntimeId == x.id {
				last = d.Metadata[types.EntityMetadataProperties_NAMETAG].(*types.StringMetadataProperty).Value
			}
		}
		if last != "Hello Alex" {
			t.Errorf("the player reads %q", last)
		}
		n.Keep()
		x.Keep()
		tags := []*nbt.Compound{n.save(), x.save()}
		n.Remove()
		x.Remove()
		c := w.column(world.ChunkPos{})
		c.Entities = append(c.Entities, tags...)
		w.takeEntities(c)
		npcs, texts := each[*NPC](w), each[*FloatingText](w)
		if len(npcs) != 1 || npcs[0].name != "§aShop\n§7Click" || npcs[0].held.Name != "minecraft:diamond" || npcs[0].armor[3].Name != "minecraft:iron_boots" || npcs[0].Watches != 5 {
			t.Errorf("NPC %+v", npcs)
			return
		}
		if len(texts) != 1 || texts[0].Text() != "Hello" || texts[0].pos.Y != 66 {
			t.Errorf("text %+v", texts)
		}
		if w.removeKind("all"); len(w.entities) != 2 {
			t.Error("all takes NPCs and texts away as well")
		}
		b.loc.Pos.X++
	})
}

// TestEntityPackets sends every kind of entity to every version.
func TestEntityPackets(t *testing.T) {
	s, w, a, _, _ := shootingRange(t, protocol.PROTOCOL_1_21_50)
	defer stop(t, s)
	w.Wait(func() {
		at := Location{Pos: Vec3{X: 3, Y: 70, Z: 3}}
		for k := range projectileKinds {
			w.Launch(k, a, at.Pos, Vec3{Y: 1}, item.Must("trident", 1))
		}
		for _, k := range []string{"zombie", "villager", "squid", "happy_ghast"} {
			if m := w.SpawnMob(k, at); m == nil {
				t.Errorf("no %s", k)
			} else {
				m.SetBaby(true)
			}
		}
		w.SpawnNPC(at, "N", testSkin(t))
		w.SpawnText(at.Pos, "T")
		w.SpawnCloud(at.Pos, []effect.Effect{{Type: effect.Speed, Duration: 100}}, 3, 100)
		w.DropXP(at.Pos, 11)
		w.DropItem(at.Pos, item.Must("stone", 1), nil)
		for _, proto := range protocol.ACCEPTED_PROTOCOL {
			for _, e := range w.Entities() {
				for _, pk := range append(e.addPackets(proto), packet.SetActorDataPacket_Create(e.ID(), e.metadata(proto), types.NewPropertySyncData(nil, nil), 0)) {
					pk.EncodePayload(protocol.NewWriter(), proto)
					if m, ok := pk.(*packet.AddActorPacket); ok && proto == protocol.PROTOCOL_1_21_40 && m.Type == "minecraft:happy_ghast" {
						t.Error("1.21.40 gets a mob that it doesn't know")
					}
				}
			}
		}
	})
}

func TestSummon(t *testing.T) {
	s, w, a, _, _ := shootingRange(t, protocol.PROTOCOL_1_21_50)
	defer stop(t, s)
	w.Wait(func() {
		a.login.Skin = testSkin(t)
		s.SetOp(a.Name(), true)
		for _, l := range []string{"summon zombie Bob", "summon npc §aShop", `summon text one\ntwo`, "summon xp 50"} {
			s.Execute(a, l)
		}
		if m, n, x, o := each[*Mob](w), each[*NPC](w), each[*FloatingText](w), each[*Orb](w); len(m) != 1 || m[0].name != "Bob" || len(n) != 1 || n[0].name != "§aShop" ||
			len(x) != 1 || x[0].name != "one\ntwo" || len(o) == 0 {
			t.Errorf("%v %v %v %v", m, n, x, o)
		}
		s.Execute(a, "clearentities all")
	})
	w.Wait(func() {
		if len(w.entities) != 2 {
			t.Errorf("%d entities left", len(w.entities))
		}
	})
}

// The list of those who see a chunk is kept, and must follow everyone who comes, joins and goes.
func TestWatchingFollows(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := s.defaultWorld
	w.Wait(func() {
		c := w.column(world.ChunkPos{X: 5})
		check := func(when string, want ...*Player) {
			t.Helper()
			got := c.watching()
			if len(got) != len(want) {
				t.Fatalf("%s: %d players", when, len(got))
			}
			for _, p := range want {
				if !slices.Contains(got, p) {
					t.Errorf("%s: %s is missing", when, p.Name())
				}
			}
		}
		see := func(p *Player) {
			p.setViewDistance(8)
			p.center = c.at
			p.sendChunk(w, world.ChunkPos{X: 5}, c, nil)
		}
		a, b, d := ghost(s, 766, nil), ghost(s, 766, nil), ghost(s, 766, nil)
		check("at first")
		see(a)
		check("one", a)
		b.joined.Store(false)
		b.sentChunks = 1000
		see(b)
		check("one who is loading", a)
		b.joined.Store(true)
		b.relist(w)
		check("joined", a, b)
		a.forget(world.ChunkPos{X: 5})
		see(d)
		check("one for another", b, d)
		b.forget(world.ChunkPos{X: 5})
		d.forget(world.ChunkPos{X: 5})
		check("at the end")
	})
}
