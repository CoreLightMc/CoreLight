package server

import (
	"math"
	"math/rand/v2"
	"strings"

	"corelight/block"
	"corelight/item"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

const (
	orbLife  = 5 * 60 * TicksPerSecond
	orbSight = 8.0
)

// orbSizes are the amounts that one orb can hold.
var orbSizes = [...]int{2477, 1237, 617, 307, 149, 73, 37, 17, 7, 3, 1}

// Orb is a ball of experience. It flies to players and gives them its points.
type Orb struct {
	body
	points int
	life   int
	age    int
	target *Player
}

// DropXP lets experience fall out, as several orbs.
func (w *World) DropXP(at Vec3, points int) {
	points = min(points, 100_000)
	for _, n := range orbSizes {
		for ; points >= n; points -= n {
			o := w.newOrb(at, n)
			o.motion = Vec3{X: (rand.Float64()*0.2 - 0.1) * 2, Y: rand.Float64() * 0.4, Z: (rand.Float64()*0.2 - 0.1) * 2}
			w.spawn(o)
		}
	}
}

func (w *World) newOrb(at Vec3, points int) *Orb {
	return &Orb{body: w.newBody("minecraft:xp_orb", "XPOrb", Location{Pos: at}, 0.25, 0.25, 0.04, 0.02), points: points, life: orbLife}
}

// Points is how much experience is in it.
func (o *Orb) Points() int { return o.points }

func (o *Orb) metadata(proto int64) map[int64]types.MetadataProperty {
	m := o.body.metadata(proto)
	m[types.EntityMetadataProperties_EXPERIENCE_VALUE] = types.NewIntMetadataProperty(int64(o.points))
	return m
}

func (o *Orb) tick() {
	o.age++
	if o.life--; o.life <= 0 {
		o.Remove()
		return
	}
	middle := func(p *Player) Vec3 { return Vec3{X: p.loc.Pos.X, Y: p.loc.Pos.Y + eyeHeight/2, Z: p.loc.Pos.Z} }
	if t := o.target; t != nil && (!t.touchable(o.w) || dist2(t.loc.Pos, o.pos) > orbSight*orbSight) {
		o.target = nil
	}
	if o.age%20 == 1 {
		best := orbSight * orbSight
		if o.target != nil {
			best = dist2(o.target.loc.Pos, o.pos)
		}
		o.w.playersNear(o.pos, orbSight, func(p *Player) bool {
			if p.touchable(o.w) {
				if d := dist2(p.loc.Pos, o.pos); d < best {
					o.target, best = p, d
				}
			}
			return true
		})
	}
	if o.target != nil {
		to := middle(o.target)
		v := Vec3{X: (to.X - o.pos.X) / orbSight, Y: (to.Y - o.pos.Y) / orbSight, Z: (to.Z - o.pos.Z) / orbSight}
		if d := math.Sqrt(dist2(v, Vec3{})); d > 0 && d < 1 {
			f := 0.2 * (1 - d) * (1 - d) / d
			o.motion = Vec3{X: o.motion.X + v.X*f, Y: o.motion.Y + v.Y*f, Z: o.motion.Z + v.Z*f}
		}
	}
	if _, ok := o.fly(); !ok {
		return
	}
	if p := o.target; p != nil && p.now >= p.nextOrb && p.box().grow(0.2, 0.5, 0.2).touches(o.box()) {
		points := o.points
		p.s.send(o.col.watching(), packet.TakeItemActorPacket_Create(p.id, o.id))
		o.Remove()
		p.nextOrb = p.now + 2
		p.takeXP(points)
		return
	}
	o.broadcast()
}

// takeXP is AddXP, but the enchantment Mending repairs something first.
func (p *Player) takeXP(points int) {
	type piece struct {
		in   *Inventory
		slot int
	}
	var broken []piece
	look := func(in *Inventory, slot int) {
		if s := in.Item(slot); s.Enchantment(item.Mending) > 0 && s.Damage() > 0 {
			broken = append(broken, piece{in, slot})
		}
	}
	look(p.inv, p.held)
	look(p.offHand, 0)
	for i := range p.armor.Items() {
		look(p.armor, i)
	}
	if len(broken) > 0 {
		x := broken[rand.IntN(len(broken))]
		s := x.in.Item(x.slot)
		n := min(s.Damage(), points*2)
		x.in.SetItem(x.slot, s.WithDamage(s.Damage()-n))
		points -= (n + 1) / 2
	}
	if points > 0 {
		p.AddXP(points)
	}
}

func loadOrb(w *World, t *nbt.Compound, at Location) Entity {
	n := int(t.GetInt("experience value", t.GetShort("Value")))
	if n <= 0 {
		return nil
	}
	o := w.newOrb(at.Pos, n)
	o.motion, _ = vecTag(t, "Motion")
	o.life = max(1, orbLife-int(t.GetShort("Age")))
	return o
}

func (o *Orb) save() *nbt.Compound {
	return o.body.save().SetShort("Age", int64(orbLife-o.life)).SetInt("experience value", int64(o.points)).SetShort("Value", int64(min(o.points, math.MaxInt16)))
}

// blockXP is the experience that comes out of a block when it's mined with this tool.
func blockXP(id block.ID, tool item.Stack) int {
	if tool.Enchantment(item.SilkTouch) > 0 || len(item.Drops(id, tool)) == 0 && id.Name() != "minecraft:mob_spawner" {
		return 0
	}
	between := func(a, b int) int { return a + rand.IntN(b-a+1) }
	switch n := id.Vanilla(); strings.TrimPrefix(strings.TrimPrefix(n, "lit_"), "deepslate_") {
	case "coal_ore":
		return between(0, 2)
	case "diamond_ore", "emerald_ore":
		return between(3, 7)
	case "lapis_ore", "quartz_ore":
		return between(2, 5)
	case "redstone_ore":
		return between(1, 5)
	case "nether_gold_ore":
		return between(0, 1)
	case "mob_spawner":
		if k, _ := tool.Tool(); k == block.Pickaxe {
			return between(15, 43)
		}
	case "sculk":
		return 1
	case "sculk_sensor", "sculk_shrieker", "sculk_catalyst":
		return 5
	}
	return 0
}
