package server

import (
	"fmt"
	"strings"
	"testing"

	"corelight/block"
	"corelight/effect"
	"corelight/item"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

func useAir(p *Player) {
	p.handle(&packet.InventoryTransactionPacket{TrData: &types.UseItemTransactionData{ActionType: types.UseItemTransactionData_ACTION_CLICK_AIR, HotbarSlot: int64(p.held)}})
}

func TestCrossbowPlainArrows(t *testing.T) {
	for _, proto := range []int64{589, protocol.PROTOCOL_1_21_0, protocol.PROTOCOL_1_26_70} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) {
			s, w, p, target, sent := shootingRange(t, proto)
			defer stop(t, s)
			w.Wait(func() {
				cross := item.Must("crossbow", 1).WithEnchantment(item.QuickCharge, 3).WithEnchantment(item.Piercing, 1)
				p.SetHeldItem(cross)
				useAir(p)
				if p.using {
					t.Error("started charging without ammunition")
				}
				p.inv.SetItem(10, item.Must("arrow", 3))
				plain := item.Must("arrow", 1).WithCount(2)
				p.offHand.SetItem(0, plain)
				shoot(p, w, 9)
				if p.HeldItem().NBT.Has("chargedItem") || p.offHand.Item(0).Count != 2 {
					t.Error("short charge consumed ammo")
				}
				useAir(p)
				w.ticks(10)
				useAir(p)
				loaded := p.HeldItem()
				ammo, _, err := item.Load(loaded.NBT.GetCompoundTag("chargedItem"))
				if err != nil || !ammo.Equal(plain.WithCount(1)) || p.offHand.Item(0).Count != 1 || p.inv.Item(10).Count != 3 {
					t.Errorf("charge: %v %v", ammo, err)
					return
				}
				restored, _, err := item.Load(loaded.Save(-1))
				if err != nil || !restored.Equal(loaded) {
					t.Error("lost charged NBT")
				}
				p.SetHeldItem(restored)
				p.view.flush()
				*sent = nil
				useAir(p)
				p.view.flush()
				if count[*packet.InventoryContentPacket](*sent) > 0 {
					t.Error("shot refreshed inventory")
				}
				arrows := each[*Projectile](w)
				if len(arrows) != 1 || arrows[0].item.Meta != 0 || p.HeldItem().Damage() != 1 || p.HeldItem().NBT.Has("chargedItem") {
					t.Errorf("crossbow shot %v %v", arrows, p.HeldItem())
					return
				}
				a := arrows[0]
				if restored := loadArrow(w, a.save(), a.Location()).(*Projectile); restored.piercing != 1 || restored.item.Meta != 0 {
					t.Error("lost piercing on reload")
				}
				w.ticks(5)
				if target.health >= 20 || a.piercing != 0 || a.Removed() {
					t.Error("plain piercing arrow did not pass through the target")
				}
			})
		})
	}
}

func TestCrossbowRocket(t *testing.T) {
	s, w, p, target, _ := shootingRange(t, 2259)
	defer stop(t, s)
	w.Wait(func() {
		p.SetHeldItem(item.Must("crossbow", 1))
		works := nbt.NewCompound().SetByte("Flight", 1).SetTag("Explosions", nbt.NewList(nbt.NewCompound().SetByte("FireworkType", 1)))
		p.offHand.SetItem(0, item.Must("firework_rocket", 2).WithTag("Fireworks", works))
		p.inv.SetItem(9, item.Must("arrow", 5))
		shoot(p, w, 25)
		useAir(p)
		rockets := each[*Rocket](w)
		if len(rockets) != 1 || rockets[0].motion.Z < 1 || p.offHand.Item(0).Count != 1 || p.inv.Item(9).Count != 5 || p.HeldItem().Damage() != 3 {
			t.Errorf("rocket %v hand %v", rockets, p.HeldItem())
			return
		}
		w.ticks(8)
		if !rockets[0].Removed() || target.health >= 20 {
			t.Errorf("missed direct hit %v %v", rockets[0].pos, target.health)
		}
		p.SetHeldItem(item.Must("crossbow", 1).WithEnchantment(item.Multishot, 1))
		p.offHand.Clear()
		shoot(p, w, 25)
		useAir(p)
		if len(each[*Projectile](w)) != 3 || p.inv.Item(9).Count != 4 {
			t.Error("multishot did not use one arrow")
		}
	})
}

func TestWindAndMace(t *testing.T) {
	s, w, p, target, _ := shootingRange(t, 2259)
	defer stop(t, s)
	w.Wait(func() {
		p.SetHeldItem(item.Must("wind_charge", 3))
		p.loc.Pitch = 90
		useAir(p)
		useAir(p)
		if p.Cooldown("minecraft:wind_charge") != 10 || p.HeldItem().Count != 2 || len(each[*Projectile](w)) != 1 {
			t.Error("wind charge cooldown")
		}
		w.ticks(2)
		if p.motion.Y <= 0 || !p.windLift || len(each[*Projectile](w)) != 0 {
			t.Errorf("wind impulse %v %t", p.motion, p.windLift)
		}
		p.fallen = 8
		p.land(p.loc.Pos)
		if p.health != 20 || p.windLift {
			t.Error("wind landing")
		}
		mace := item.Must("mace", 1)
		p.SetHeldItem(mace)
		for _, test := range []struct{ height, damage float64 }{{1.5, 0}, {2, 8}, {5, 16}, {9, 23}} {
			p.fallen = test.height
			if got := p.smashDamage(mace); got != test.damage {
				t.Errorf("smash from %.1f: %v", test.height, got)
			}
		}
		p.fallen = 2
		if p.Attack(target) || p.fallen != 2 {
			t.Error("missed smash cancelled fall")
		}
		target.loc.Pos.Z = p.loc.Pos.Z + 1
		p.SetHeldItem(mace.WithEnchantment(item.Density, 1).WithEnchantment(item.WindBurst, 1))
		p.motion = Vec3{}
		if !p.Attack(target) || target.health != 5 || p.fallen != 0 || p.motion.Y <= 0 || p.HeldItem().Damage() != 1 {
			t.Errorf("smash health %v, motion %v, fall %v", target.health, p.motion, p.fallen)
		}
		m := w.SpawnMob("cow", Location{Pos: target.loc.Pos})
		p.fallen = 3
		if !p.AttackMob(m) || m.Alive() || p.fallen != 0 {
			t.Error("mob smash")
		}
	})
}

func TestCancelledShots(t *testing.T) {
	s, w, p, target, _ := shootingRange(t, 2259)
	defer stop(t, s)
	w.Wait(func() {
		p.SetHeldItem(item.Must("crossbow", 1))
		p.inv.SetItem(9, item.Must("arrow", 1))
		shoot(p, w, 25)
		loaded := p.HeldItem()
		ctx := &Context{Server: s}
		cancel := true
		On(ctx, Normal, func(e *ProjectileLaunchEvent) {
			if cancel {
				e.Cancel()
			}
		})
		useAir(p)
		if !loaded.Equal(p.HeldItem()) || len(each[*Projectile](w)) != 0 {
			t.Error("cancelled shot lost its charge")
		}
		cancel = false
		useAir(p)
		if len(each[*Projectile](w)) != 1 || p.HeldItem().NBT.Has("chargedItem") {
			t.Error("retry failed")
		}
		p.SetHeldItem(item.Must("wind_charge", 2))
		cancel = true
		useAir(p)
		if p.HeldItem().Count != 2 || p.Cooldown("minecraft:wind_charge") != 0 {
			t.Error("cancelled wind charge was consumed")
		}
		p.SetHeldItem(item.Must("mace", 1))
		target.loc.Pos.Z = p.loc.Pos.Z + 1
		p.fallen = 5
		On(ctx, Normal, func(e *PlayerDamageEvent) { e.Cancel() })
		if p.Attack(target) || p.fallen != 5 || p.HeldItem().Damage() != 0 {
			t.Error("cancelled smash changed fall or durability")
		}
	})
}

func TestNoEffectArrowMechanics(t *testing.T) {
	s, w, p, target, _ := shootingRange(t, 2259)
	defer stop(t, s)
	w.Wait(func() {
		for _, weapon := range []string{"bow", "crossbow"} {
			p.SetHeldItem(item.Must(weapon, 1))
			for meta := 1; meta <= 49; meta++ {
				special := potion("arrow", meta)
				p.offHand.SetItem(0, special)
				if p.canDraw(p.HeldItem()) || crossbowAmmo(special) {
					t.Errorf("accepted %s ammunition %d", weapon, meta)
				}
			}
		}
		poison := potion("arrow", 26)
		loaded := item.Must("crossbow", 1).WithTag("chargedItem", poison.Save(-1))
		p.SetHeldItem(loaded)
		useAir(p)
		if len(each[*Projectile](w)) != 0 || !p.HeldItem().Equal(loaded) || networkNBT(item.ForProtocol(2259), loaded.NBT).Has("chargedItem") {
			t.Error("fired or exposed a loaded effect arrow")
		}
		p.SetHeldItem(item.Must("crossbow", 1))
		p.offHand.SetItem(0, poison)
		p.inv.SetItem(9, item.Must("arrow", 1))
		shoot(p, w, 25)
		useAir(p)
		w.ticks(6)
		if _, ok := target.Effect(effect.Poison); ok || target.health >= 20 || !p.offHand.Item(0).Equal(poison) || !p.inv.Item(9).Empty() {
			t.Error("wrong ammunition or effect")
		}
		at := pos(8, 64, 10)
		w.set(at, block.Of("cauldron"))
		w.setCauldron(at, w.Block(at), "water", 6, func(tag *nbt.Compound) { tag.SetShort("PotionId", 25).SetShort("PotionType", 0) })
		p.SetHeldItem(item.Must("arrow", 16))
		p.useCauldron(at, w.Block(at))
		if !p.HeldItem().Equal(item.Must("arrow", 16)) || w.Block(at).Int("fill_level") != 6 {
			t.Error("cauldron converted arrows")
		}
	})
}

func TestBoatItemsRemainInert(t *testing.T) {
	s, c := setup(t, 2259)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		w := field(p)
		at := pos(8, 63, 10)
		w.set(at, block.Of("water"))
		if loaders["CoreLight:Boat"] != nil {
			t.Error("boat loader registered")
		}
		names := map[string]bool{"minecraft:oak_boat": true, "minecraft:oak_chest_boat": true, "minecraft:bamboo_raft": true, "minecraft:bamboo_chest_raft": true}
		for _, entry := range item.ForProtocol(2259).Entries {
			if strings.HasSuffix(entry.Name, "_boat") || strings.HasSuffix(entry.Name, "_raft") {
				names[entry.Name] = true
			}
		}
		t.Logf("Checking %d boat and raft items", len(names))
		for name := range names {
			hull := item.Must(name, 1)
			p.SetHeldItem(hull)
			before := len(w.entities)
			c.click(at, block.Up, Vec3{X: 0.5, Y: 1, Z: 0.5})
			useAir(p)
			if !p.HeldItem().Equal(hull) || len(w.entities) != before {
				t.Errorf("placed %s", name)
			}
		}
	})
}
