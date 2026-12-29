package server

import (
	"errors"
	"slices"
	"strings"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

const stationBeacon = "beacon"

// BeaconActivateEvent is called before a beacon gives its effects to the players around it, every four seconds.
type BeaconActivateEvent struct {
	Cancellable
	World   *World
	Pos     world.BlockPos
	Level   int // of the pyramid, from 1 to 4
	Range   int // plugins may change it
	Effects []effect.Effect
}

// the level of the pyramid that an effect needs
var beaconPowers = map[effect.Type]int{effect.Speed: 1, effect.Haste: 1, effect.Resistance: 2, effect.JumpBoost: 2, effect.Strength: 3}

func beaconBase(id block.ID) bool {
	switch id.Vanilla() {
	case "iron_block", "gold_block", "diamond_block", "emerald_block", "netherite_block":
		return true
	}
	return false
}

// pyramid counts the layers below a beacon that are complete.
func (w *World) pyramid(p world.BlockPos) int {
	for l := int32(1); l <= 4; l++ {
		for x := -l; x <= l; x++ {
			for z := -l; z <= l; z++ {
				if id := w.loaded(p.Add(x, -l, z)); id == block.Missing || !beaconBase(id) {
					return int(l) - 1
				}
			}
		}
	}
	return 4
}

func beaconEffects(t *nbt.Compound, level int) (out []effect.Effect) {
	first, second := effect.Type(t.GetInt("primary")), effect.Type(t.GetInt("secondary"))
	if need, ok := beaconPowers[first]; !ok || need > level {
		return nil
	}
	e := effect.Effect{Type: first, Duration: (9 + 2*level) * TicksPerSecond, Ambient: true}
	if level == 4 {
		switch second {
		case first:
			e.Amplifier = 1
		case effect.Regeneration:
			out = append(out, effect.Effect{Type: second, Duration: e.Duration, Ambient: true})
		}
	}
	return append(out, e)
}

// beacon is what a beacon does every four seconds.
func (w *World) beacon(p world.BlockPos, id block.ID) {
	w.Schedule(p, 80)
	level := w.pyramid(p)
	if level == 0 || w.lightAt(side(p, block.Up), false, true, 15) < 15 {
		return
	}
	list := beaconEffects(w.Tile(p), level)
	if len(list) == 0 {
		return
	}
	e := Call(w.s, &BeaconActivateEvent{World: w, Pos: p, Level: level, Range: 10 + 10*level, Effects: list})
	if e.Cancelled() {
		return
	}
	r := float64(e.Range) + 0.5
	for _, o := range slices.Clone(w.here()) {
		at := o.loc.Pos
		if dx, dz := at.X-float64(p.X)-0.5, at.Z-float64(p.Z)-0.5; o.mode == Spectator || dx > r || dx < -r || dz > r || dz < -r || at.Y < float64(p.Y)-r {
			continue
		}
		for _, f := range e.Effects {
			o.AddEffect(f)
		}
	}
	w.Sound(p, types.LevelSoundEvent_BEACON_AMBIENT)
}

func beaconPayment(s item.Stack) bool {
	return !s.Empty() && slices.Contains(strings.Fields("iron_ingot gold_ingot emerald diamond netherite_ingot"), s.Vanilla())
}

// payBeacon sets the effects of a beacon for one ingot.
func (t *transaction) payBeacon(first, second int64) error {
	p := t.p
	if p.station() != stationBeacon || t.paying {
		return errors.New("not at a beacon")
	}
	table := p.view.table
	c := t.change(table.Inventory, 0)
	if !beaconPayment(c.After) {
		return errors.New("a beacon wants an ingot or a gem")
	}
	w, pos := table.w, table.pos
	level := w.pyramid(pos)
	need, ok := beaconPowers[effect.Type(first)]
	switch {
	case w.loaded(pos).Vanilla() != "beacon" || level == 0:
		return errors.New("the beacon isn't on a pyramid")
	case !ok || need > level:
		return errors.New("the beacon can't do that")
	case second > 0 && (level < 4 || second != first && effect.Type(second) != effect.Regeneration):
		return errors.New("the beacon can't do that as well")
	}
	if c.After.Count--; c.After.Empty() {
		c.After = item.Stack{}
	}
	t.touched = append(t.touched, touchedSlot{types.ContainerUIIds_BEACON_PAYMENT, types.UIInventorySlotOffset_BEACON_PAYMENT})
	t.paying = true
	t.paid = append(t.paid, func() {
		tile := w.tileOf(pos, w.loaded(pos)).SetInt("primary", first).SetInt("secondary", max(0, second))
		w.SetTile(pos, tile)
		w.Schedule(pos, 1)
		w.Sound(pos, types.LevelSoundEvent_BEACON_POWER)
	})
	return nil
}
