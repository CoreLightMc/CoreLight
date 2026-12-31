package server

import (
	"math/rand/v2"
	"strings"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/types"
)

// useBlock is a right click on a block that does something by itself: a door opens, a chest shows what is in it.
// done is false for all other blocks.
func (p *Player) useBlock(pos world.BlockPos, id block.ID) (done bool) {
	if p.mode == Spectator {
		return false
	}
	w := p.loc.World
	n := id.Vanilla()
	sound := func(open bool, on, off string) {
		if !open {
			on = off
		}
		w.blockSound(pos, on, w.loaded(pos))
	}
	if n == "redstone_ore" || n == "deepslate_redstone_ore" {
		w.change(pos, block.Of("lit_"+n))
	}
	switch {
	case strings.HasSuffix(n, "trapdoor"):
		w.change(pos, id.WithBit("open_bit", !id.Open()))
		sound(!id.Open(), types.LevelSoundEvent_TRAPDOOR_OPEN, types.LevelSoundEvent_TRAPDOOR_CLOSE)
	case strings.HasSuffix(n, "_door"):
		open := !id.Open()
		w.change(pos, id.WithBit("open_bit", open))
		if f, ok := id.OtherHalf(); ok {
			if o := side(pos, f); w.loaded(o).Is(id) {
				w.change(o, w.loaded(o).WithBit("open_bit", open))
			}
		}
		sound(open, types.LevelSoundEvent_DOOR_OPEN, types.LevelSoundEvent_DOOR_CLOSE)
	case strings.HasSuffix(n, "fence_gate"):
		open := !id.Open()
		me := block.Click{Yaw: p.loc.Yaw}.Facing()
		if f, _ := id.Facing(); open && f == me.Opposite() { // it opens away from the player
			id = id.WithFacing(me)
		}
		w.change(pos, id.WithBit("open_bit", open))
		sound(open, types.LevelSoundEvent_FENCE_GATE_OPEN, types.LevelSoundEvent_FENCE_GATE_CLOSE)
	case strings.HasSuffix(n, "_button"):
		if id.Bit("button_pressed_bit") && w.pressed[pos] > w.now {
			return true
		}
		wait := int64(30)
		if strings.Contains(n, "stone") {
			wait = 20
		}
		if w.pressed == nil {
			w.pressed = map[world.BlockPos]int64{}
		}
		w.pressed[pos] = w.now + wait
		w.change(pos, id.WithBit("button_pressed_bit", true))
		w.blockSound(pos, types.LevelSoundEvent_BUTTON_CLICK_ON, w.loaded(pos))
		w.later(wait, func() {
			delete(w.pressed, pos)
			if now := w.loaded(pos); now != block.Missing && now.Is(id) && now.Bit("button_pressed_bit") {
				w.change(pos, now.WithBit("button_pressed_bit", false))
				w.blockSound(pos, types.LevelSoundEvent_BUTTON_CLICK_OFF, w.loaded(pos))
			}
		})
	case isSign(id):
		return p.useSign(pos, id)
	case n == "bed":
		p.useBed(pos, id)
	case n == "respawn_anchor":
		return p.useAnchor(pos, id)
	case n == "lever":
		w.change(pos, id.WithBit("open_bit", !id.Open()))
		if id.Open() {
			w.Sound(pos, types.LevelSoundEvent_POWER_OFF)
		} else {
			w.Sound(pos, types.LevelSoundEvent_POWER_ON)
		}
	case id.Name() == "minecraft:sweet_berry_bush" && id.Age() >= 2 && (id.Age() >= 3 || p.HeldItem().Name != "minecraft:bone_meal"):
		count := id.Age() - 1 + rand.IntN(2)
		w.change(pos, id.Grown(1))
		w.spill(pos, []item.Stack{item.Must("sweet_berries", count)})
		w.Sound(pos, types.LevelSoundEvent_BLOCK_SWEET_BERRY_BUSH_PICK)
	case strings.HasPrefix(n, "cave_vines_"):
		w.SetBlock(pos, block.Of("cave_vines").Grown(id.Age()))
		w.spill(pos, []item.Stack{item.Must("glow_berries", 1)})
		w.Sound(pos, types.LevelSoundEvent_PICK_BERRIES_CAVE_VINES)
	default:
		return p.useDecoration(pos, id) || p.useSmall(pos, id) || p.openTable(pos, id) || p.openBlock(pos, id)
	}
	return true
}

var tills = map[string]string{"dirt": "farmland", "grass_block": "farmland", "grass_path": "farmland", "coarse_dirt": "dirt", "dirt_with_roots": "dirt"}
var paths = map[string]bool{"dirt": true, "grass_block": true, "coarse_dirt": true, "podzol": true, "mycelium": true, "dirt_with_roots": true}

// useOn is a tool that changes a block: a hoe makes farmland, a shovel makes a path, an axe takes the bark off.
func (p *Player) useOn(pos world.BlockPos, id block.ID, face block.Face) (done bool) {
	w, held := p.loc.World, p.HeldItem()
	kind, _ := held.Tool()
	n := id.Vanilla()
	open := face != block.Down && w.Block(side(pos, block.Up)) == block.Air()
	to := ""
	switch {
	case kind == block.Hoe && open:
		to = tills[n]
	case kind == block.Shovel && open && paths[n]:
		to = "grass_path"
	case kind == block.Axe && (strings.HasSuffix(n, "_log") || strings.HasSuffix(n, "_wood") || strings.HasSuffix(n, "_stem") || strings.HasSuffix(n, "_hyphae") ||
		n == "bamboo_block") && !strings.HasPrefix(n, "stripped_") && id.Property("pillar_axis") != nil:
		to = "stripped_" + n
	}
	t, ok := block.Lookup(to)
	if to == "" || !ok {
		return false
	}
	now := t.States[0].With("pillar_axis", id.Property("pillar_axis"))
	e := emit(p, &BlockPlaceEvent{Player: p, World: w, Pos: pos, Block: now, Item: held, Against: pos})
	if e.Cancelled() || w.Block(pos) != id || !p.HeldItem().Equal(held) {
		return true
	}
	w.SetBlock(pos, e.Block)
	w.Update(pos)
	w.blockSound(pos, types.LevelSoundEvent_ITEM_USE_ON, e.Block)
	if n == "dirt_with_roots" && to == "dirt" {
		w.spill(side(pos, block.Up), []item.Stack{item.Must("hanging_roots", 1)})
	}
	if p.mode != Creative {
		p.wearHeld(held.Wear(1))
	}
	return true
}
