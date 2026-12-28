package block

import (
	"math"
	"math/rand/v2"
	"strings"
)

// Click is how a player puts down a block.
type Click struct {
	Face    Face    // the side of the clicked block
	X, Y, Z float64 // where on the clicked block, 0 to 1
	Yaw     float64
	Pitch   float64
	Sneak   bool
	Eye     float64 // how high the player's eyes are above the new block's floor
	Close   bool    // the player stands within two blocks of it
	Inside  bool    // the new block goes into the clicked one, such as tall grass
}

// Facing is the horizontal direction the player looks in.
func (c Click) Facing() Face {
	return [4]Face{South, West, North, East}[int(math.Floor(math.Mod(math.Mod(c.Yaw, 360)+360, 360)/90+0.5))&3]
}

// sixteenth is the direction of the player in steps of 22.5 degrees.
func (c Click) sixteenth(turn float64) int { return int(math.Floor((c.Yaw+turn)*16/360+0.5)) & 15 }

// toPlayer is the face that looks at the player, up and down included.
func (c Click) toPlayer() Face {
	if c.Close {
		if c.Eye > 2 {
			return Up
		} else if c.Eye < 0 {
			return Down
		}
	}
	return c.Facing().Opposite()
}

// Change is a block to set, at an offset from the place where the new one goes.
type Change struct {
	X, Y, Z int32
	Block   ID
}

// Fits tells whether the new block can go where the block old is now.
func (id ID) Fits(old ID, c Click) bool {
	t, was := id.traits(), old.traits()
	n := id.short()
	switch {
	case t.kind == slab && was.kind == slab && old.Type() == id.Type():
		if old.Text("minecraft:vertical_half") == "top" {
			return c.Y <= 0.5 && c.Face != Up || !c.Inside && c.Face == Up
		}
		return c.Y >= 0.5 && c.Face != Down || !c.Inside && c.Face == Down
	case t.kind == candle && old.Type() == id.Type():
		return old.Int("candles") < 3
	case n == "sea_pickle" && old.Type() == id.Type():
		return old.Int("cluster_count") < 3
	case (n == "pink_petals" || n == "wildflowers" || n == "leaf_litter") && old.Type() == id.Type():
		return old.Int("growth") < 3
	case n == "turtle_egg" && old.Type() == id.Type():
		return old.Text("turtle_egg_count") != "four_egg"
	case n == "vine" && old.Type() == id.Type(), n == "glow_lichen" && old.Type() == id.Type():
		return true
	case n == "light_block" || strings.HasPrefix(n, "light_block_"):
		return old.Replaceable() && !strings.HasPrefix(old.short(), "light_block")
	case n == "waterlily" && old.Liquid():
		return false
	case t.flowable && old.Liquid() && n != "waterlily":
		return false
	}
	return old.Replaceable() && !(old.Type() == id.Type() && old.traits().replaceable)
}

// Place works out what to put down for a block: turned the right way, on a wall or on the floor, with its other half.
// near looks from the place where it goes. It returns nothing if the block can't be there.
func (id ID) Place(near Near, c Click) []Change {
	old := near(0, 0, 0)
	t, n, me := id.traits(), id.short(), c.Facing()
	face, back := c.Face, c.Face.Opposite()
	high := face == Down || face != Up && c.Y > 0.5
	one := func(b ID) []Change {
		b = b.Join(near)
		if !b.Stays(near) {
			return nil
		}
		return []Change{{Block: b}}
	}
	two := func(b ID, f Face, other ID) []Change {
		x, y, z := f.Offset()
		return []Change{{Block: b}, {x, y, z, other}}
	}
	other := func(name string) ID { // the same block in another form, such as on a wall
		if t, ok := Lookup(name); ok {
			return t.States[0]
		}
		return id
	}
	switch t.kind {
	case stairs:
		return one(id.WithFacing(me).WithBit("upside_down_bit", high))
	case slab:
		if old.Type() == id.Type() {
			if d, ok := old.doubled(); ok {
				return one(d)
			}
			return nil
		}
		half := "bottom"
		if high {
			half = "top"
		}
		return one(id.WithText("minecraft:vertical_half", half))
	case gate:
		return one(id.WithFacing(me).WithBit("open_bit", false))
	case door:
		above := near.To(Up)
		if face != Up && !c.Inside || !above.Replaceable() || !near.holds(Down).edge() {
			return nil
		}
		left, right := near.To(me.Left()), near.To(me.Right())
		hinge := left.Type() == id.Type() || !right.Transparent() && left.Transparent()
		id = id.WithFacing(me).WithBit("door_hinge_bit", hinge).WithBit("open_bit", false).WithBit("upper_block_bit", false)
		return two(id, Up, id.WithBit("upper_block_bit", true))
	case trapdoor:
		return one(id.WithFacing(me.Opposite()).WithBit("upside_down_bit", high).WithBit("open_bit", false))
	case torch:
		if face != Down && !c.Inside {
			if out := one(id.WithFacing(face)); out != nil {
				return out
			}
		}
		for _, side := range [...]Face{South, West, North, East, Down} {
			if out := one(id.WithFacing(side.Opposite())); out != nil {
				return out
			}
		}
		return nil
	case floorSign:
		switch {
		case face == Down:
			return nil
		case face == Up:
			return one(id.WithInt("ground_sign_direction", c.sixteenth(180)))
		}
		return one(other(strings.Replace(n, "standing_", "wall_", 1)).WithFacing(face))
	case wallSign:
		if face.Vertical() {
			return nil
		}
		return one(id.WithFacing(face))
	case hangingSign:
		return id.placeHangingSign(near, c, one)
	case button:
		return one(id.WithFacing(face).WithBit("button_pressed_bit", false))
	case head:
		if face == Down {
			return nil
		}
		return one(id.WithFacing(face))
	case bud:
		return one(id.WithFacing(face))
	case coralFan:
		if !face.Vertical() {
			return one(other(strings.Replace(n, "_coral_fan", "_coral_wall_fan", 1)).WithFacing(face))
		}
		axis := 0
		if me.Axis() == "x" {
			axis = 1
		}
		return one(id.WithInt("coral_fan_direction", axis))
	case bed:
		next := near.To(me)
		if !next.Replaceable() || near.holds(Down) == HoldsNothing || near.From(me).holds(Down) == HoldsNothing {
			return nil
		}
		id = id.WithFacing(me).WithBit("head_piece_bit", false).WithBit("occupied_bit", false)
		return two(id, me, id.WithBit("head_piece_bit", true))
	case doublePlant:
		if !near.To(Up).Replaceable() || !growsPlants(near.To(Down)) {
			return nil
		}
		return two(id.WithBit("upper_block_bit", false), Up, id.WithBit("upper_block_bit", true))
	case candle:
		if old.Type() == id.Type() {
			return one(old.WithInt("candles", old.Int("candles")+1))
		}
		return one(id)
	case lantern:
		id = id.WithBit("hanging", face == Down)
		if out := one(id); out != nil {
			return out
		}
		return one(id.WithBit("hanging", !id.Bit("hanging")))
	case campfire:
		if near.To(Down).traits().kind == campfire {
			return nil
		}
		return one(id.WithFacing(me).WithBit("extinguished", false))
	case pillar:
		return one(id.WithText("pillar_axis", face.Axis()))
	case anvil:
		return one(id.WithFacing(me.Left()))
	case leaves:
		return one(id.WithBit("persistent_bit", true))
	case rail:
		return one(id.placeRail(near, me))
	case chest:
		return one(id.WithFacing(me.Opposite()))
	}
	switch n {
	case "ladder":
		if face.Vertical() {
			return nil
		}
		return one(id.WithFacing(face))
	case "tripwire_hook", "cocoa":
		if face.Vertical() {
			return nil
		}
		return one(id.WithFacing(face))
	case "frame", "glow_frame":
		return one(id.WithFacing(face))
	case "lever":
		dir := face.String()
		if face.Vertical() {
			if me.Axis() == "x" {
				dir += "_east_west"
			} else {
				dir += "_north_south"
			}
		}
		return one(id.WithText("lever_direction", dir).WithBit("open_bit", false))
	case "end_rod":
		if clicked := near.To(back); clicked.Type() == id.Type() && !c.Inside {
			if f, _ := clicked.Facing(); f == face {
				return one(id.WithFacing(back))
			}
		}
		return one(id.WithFacing(face))
	case "hopper":
		if face == Down {
			return one(id.WithFacing(Down))
		}
		return one(id.WithFacing(back))
	case "barrel", "dispenser", "dropper", "piston", "sticky_piston", "command_block", "chain_command_block", "repeating_command_block":
		return one(id.WithFacing(c.toPlayer()).WithBit("open_bit", false))
	case "observer":
		return one(id.WithFacing(c.toPlayer().Opposite()))
	case "bell", "grindstone":
		how := "side"
		switch face {
		case Up:
			how, id = "standing", id.WithFacing(me.Opposite())
		case Down:
			how, id = "hanging", id.WithFacing(me.Opposite())
		default:
			id = id.WithFacing(face)
			if n == "bell" && near.holds(face) != HoldsNothing {
				how = "multiple"
			}
		}
		if n == "bell" && near.holds(back) == HoldsNothing {
			return nil
		}
		return one(id.WithText("attachment", how))
	case "snow_layer":
		if old.Type() == id.Type() {
			return one(old.WithInt("height", min(7, old.Int("height")+1)))
		}
	case "sea_pickle":
		if old.Type() == id.Type() {
			return one(old.WithInt("cluster_count", old.Int("cluster_count")+1))
		}
		return one(id.WithBit("dead_bit", !old.Water()))
	case "pink_petals", "wildflowers", "leaf_litter":
		if old.Type() == id.Type() {
			return one(old.WithInt("growth", old.Int("growth")+1))
		}
		return one(id.WithFacing(me.Opposite()))
	case "turtle_egg":
		if old.Type() == id.Type() {
			next := map[string]string{"one_egg": "two_egg", "two_egg": "three_egg", "three_egg": "four_egg"}
			return one(old.WithText("turtle_egg_count", next[old.Text("turtle_egg_count")]))
		}
	case "vine":
		if face.Vertical() || near.holds(back) != HoldsAll {
			return nil
		}
		return one(id.WithInt("vine_direction_bits", old.Int("vine_direction_bits")|vineBits[back]))
	case "glow_lichen", "sculk_vein", "resin_clump":
		if near.holds(back) != HoldsAll {
			return nil
		}
		bits := 0
		if old.Type() == id.Type() {
			bits = old.Int("multi_face_direction_bits")
		}
		return one(id.WithInt("multi_face_direction_bits", bits|faceBits[back]))
	case "reeds":
		if below := near.To(Down); below != Missing && below.short() != "reeds" {
			wet := false
			for _, f := range Horizontal {
				s := near.From(Down).To(f)
				wet = wet || s.Water() || s.short() == "frosted_ice"
			}
			if !wet {
				return nil
			}
		}
	case "small_dripleaf_block":
		if near.To(Up) != Air() {
			return nil
		}
		id = id.WithFacing(me.Opposite()).WithBit("upper_block_bit", false)
		if !id.Stays(near) {
			return nil
		}
		return two(id, Up, id.WithBit("upper_block_bit", true))
	case "big_dripleaf":
		below := near.To(Down)
		id = id.WithFacing(me.Opposite()).WithBit("big_dripleaf_head", true)
		if below.Type() == id.Type() {
			if f, ok := below.Facing(); ok {
				id = id.WithFacing(f)
			}
			if out := one(id); out != nil {
				return append(out, Change{0, -1, 0, below.WithBit("big_dripleaf_head", false)})
			}
			return nil
		}
		return one(id)
	case "cave_vines", "twisting_vines", "weeping_vines", "kelp":
		for _, p := range []string{"growing_plant_age", "twisting_vines_age", "weeping_vines_age", "kelp_age"} {
			id = id.WithInt(p, rand.IntN(25))
		}
	case "pointed_dripstone", "sulfur_spike":
		return one(id.WithBit("hanging", face == Down))
	}
	// Everything else that has a front turns it to the player.
	return one(id.WithFacing(me.Opposite()))
}

func (id ID) placeHangingSign(near Near, c Click, one func(ID) []Change) []Change {
	me := c.Facing()
	id = id.WithBit("hanging", false).WithBit("attached_bit", false).WithInt("ground_sign_direction", 0)
	if c.Face == Down {
		up := near.To(Up)
		along := up.traits().kind == hangingSign && !up.Bit("attached_bit")
		if f, ok := up.Facing(); along && ok {
			along = f.Axis() == me.Axis()
		}
		id = id.WithBit("hanging", true)
		if !c.Sneak && (near.holds(Up) == HoldsAll || along) {
			return one(id.WithFacing(me.Opposite()))
		}
		return one(id.WithBit("attached_bit", true).WithFacing(North).WithInt("ground_sign_direction", c.sixteenth(180)))
	}
	attach := c.Face.Opposite()
	if c.Face.Vertical() {
		attach = me.Right()
	}
	if !wallHolds(near, attach) {
		if attach = attach.Opposite(); !wallHolds(near, attach) {
			return nil
		}
	}
	f := attach.Opposite().Right()
	if f == me {
		f = f.Opposite() // the front looks at the player if it can
	}
	return one(id.WithFacing(f))
}

func (id ID) placeRail(near Near, me Face) ID {
	is := func(f Face) bool {
		n := near.From(f)
		return n(0, 0, 0).traits().kind == rail || n.To(Down).traits().kind == rail || n.To(Up).traits().kind == rail
	}
	n, s, w, e := is(North), is(South), is(West), is(East)
	dir := 0
	if me.Axis() == "x" {
		dir = 1
	}
	switch {
	case id.short() == "rail" && s && e && !n && !w:
		dir = 6
	case id.short() == "rail" && s && w && !n && !e:
		dir = 7
	case id.short() == "rail" && n && w && !s && !e:
		dir = 8
	case id.short() == "rail" && n && e && !s && !w:
		dir = 9
	case (n || s) && !w && !e:
		dir = 0
	case (w || e) && !n && !s:
		dir = 1
	}
	climbs := func(f Face) bool { return near.From(f).To(Up).traits().kind == rail }
	switch {
	case dir == 1 && climbs(East):
		dir = 2
	case dir == 1 && climbs(West):
		dir = 3
	case dir == 0 && climbs(North):
		dir = 4
	case dir == 0 && climbs(South):
		dir = 5
	}
	return id.WithInt("rail_direction", dir)
}

// OtherHalf is where the other part of a door, a bed or a tall plant is. ok is false for blocks that aren't in two.
func (id ID) OtherHalf() (f Face, ok bool) {
	t := id.traits()
	switch {
	case t.kind == bed:
		f, ok = id.Facing()
		if id.Bit("head_piece_bit") {
			f = f.Opposite()
		}
		return f, ok
	case t.kind == door, t.kind == doublePlant, id.short() == "small_dripleaf_block", id.short() == "pitcher_crop":
		if id.Bit("upper_block_bit") {
			return Down, true
		}
		return Up, true
	}
	return 0, false
}

// Is tells whether other is the same kind of block, whatever its state.
func (id ID) Is(other ID) bool { return id.Type() == other.Type() }

// Box is the part of the block that can't be walked through, from 0 to 1. ok is false if there is none.
func (id ID) Box() (low, high [3]float64, ok bool) {
	if id.Type().custom != nil {
		return id.customBox()
	}
	h := id.Height()
	t := id.traits()
	low, high = [3]float64{0, 0, 0}, [3]float64{1, h, 1}
	middle := func(from float64) { low[0], low[2], high[0], high[2] = from, from, 1-from, 1-from }
	switch t.kind {
	case fence:
		middle(0.375)
	case wall:
		middle(0.25)
	case pane:
		middle(0.4375)
	case chest:
		middle(0.025)
	case head:
		middle(0.25)
	case door, floorSign, wallSign, hangingSign:
		return low, high, false
	case slab:
		if id.Text("minecraft:vertical_half") == "top" {
			low[1], high[1] = 0.5, 1
		}
	case trapdoor:
		if h == 1 {
			low[1] = 0.8125
		}
	case lantern:
		middle(0.3125)
	}
	return low, high, high[1] > low[1]
}
