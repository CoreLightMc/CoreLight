package server

import (
	"math/rand/v2"
	"strings"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
)

func (p *Player) freeze() {
	for _, s := range p.armor.slots {
		if strings.HasPrefix(s.Name, "minecraft:leather_") {
			if p.freezeTicks != 0 {
				p.freezeTicks = 0
				p.dirtyAttributes = true
			}
			return
		}
	}
	p.freezeTicks++
	if p.freezeTicks <= 140 && p.freezeTicks%5 == 0 {
		p.dirtyAttributes = true
	}
	if p.freezeTicks >= 140 && (p.freezeTicks-140)%40 == 0 {
		p.Damage(1.5, ByMagic)
	}
}

func (w *World) infest(at Vec3) {
	if rand.IntN(10) != 0 {
		return
	}
	for range 1 + rand.IntN(2) {
		w.SpawnMob("silverfish", Location{Pos: at})
	}
}

func (w *World) onEffectDeath(at Vec3, effects map[effect.Type]effect.Effect) {
	if len(effects) == 0 {
		return
	}
	if _, ok := effects[effect.WindCharged]; ok {
		center := at
		center.Y += 0.8
		a := w.newProjectile(WindChargeProjectile, nil, center, Vec3{}, item.Stack{})
		a.windBurst(nil)
	}
	if _, ok := effects[effect.Oozing]; ok {
		for range 2 {
			if m := w.SpawnMob("slime", Location{Pos: at}); m != nil {
				m.SetScale(0.5)
			}
		}
	}
	if _, ok := effects[effect.Weaving]; ok {
		origin := blockAt(at)
		remaining := 2 + rand.IntN(2)
		for range 15 {
			pos := origin.Add(int32(rand.IntN(3)-1), int32(rand.IntN(2)), int32(rand.IntN(3)-1))
			below := w.loaded(pos.Add(0, -1, 0))
			if w.loaded(pos) == block.Air() && below != block.Missing && below.Height() >= 1 && w.form(pos, block.Of("web"), origin) {
				remaining--
				if remaining == 0 {
					break
				}
			}
		}
	}
}
