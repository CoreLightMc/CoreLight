package block

import "strings"

// Joins tells whether the look of the block depends on the blocks beside it, as with fences and stairs.
func (id ID) Joins() bool {
	switch id.traits().kind {
	case stairs, fence, pane, wall, gate:
		return true
	}
	return id.short() == "redstone_wire"
}

// Join fits the block to the blocks around it: fences reach out to each other, stairs turn corners.
// Sides that aren't loaded stay as they were.
func (id ID) Join(near Near) ID {
	switch id.traits().kind {
	case stairs:
		return id.joinStairs(near)
	case fence, pane:
		for _, f := range Horizontal {
			if s := near.To(f); s != Missing {
				id = id.WithBit("minecraft:connection_"+f.String(), id.reaches(s, f))
			}
		}
	case wall:
		return id.joinWall(near)
	case gate:
		if f, ok := id.Facing(); ok {
			l, r := near.To(f.Left()), near.To(f.Right())
			if l != Missing && r != Missing {
				id = id.WithBit("in_wall_bit", l.traits().kind == wall || r.traits().kind == wall)
			}
		}
	default:
		if id.short() == "redstone_wire" {
			return id.joinWire(near)
		}
	}
	return id
}

// reaches tells whether a fence, pane or wall goes on to the block s on side f.
func (id ID) reaches(s ID, f Face) bool {
	mine, its := id.traits().kind, s.traits().kind
	if its == gate && mine != pane {
		facing, _ := s.Facing()
		return facing.Axis() != f.Axis()
	}
	switch mine {
	case fence:
		if its == fence {
			nether := func(b ID) bool { return b.short() == "nether_brick_fence" }
			return nether(id) == nether(s)
		}
	default:
		if its == pane || its == wall {
			return true
		}
	}
	return !isAny(s, "pumpkin", "carved_pumpkin", "lit_pumpkin", "melon_block", "barrier") && s.Holds(f.Opposite()) == HoldsAll
}

func (id ID) joinWall(near Near) ID {
	up := near.To(Up)
	var reach [6]bool
	for _, f := range Horizontal {
		name := "wall_connection_type_" + f.String()
		s := near.To(f)
		if s == Missing {
			reach[f] = id.Text(name) != "none"
			continue
		}
		reach[f] = id.reaches(s, f)
		how := "none"
		if reach[f] {
			how = "short"
			if up != Missing && (up.Holds(Down) == HoldsAll || up.traits().kind == wall && near.From(Up).To(f).traits().kind == wall) {
				how = "tall"
			}
		}
		id = id.WithText(name, how)
	}
	if up == Missing {
		return id
	}
	straight := reach[North] == reach[South] && reach[West] == reach[East] && reach[North] != reach[West]
	post := !straight
	if straight && up != Air() {
		k := up.traits().kind
		post = k == torch || k == lantern || k == floorSign || k == fence || k == head || k == wall && up.Bit("wall_post_bit") || k == candle
	}
	return id.WithBit("wall_post_bit", post)
}

func (id ID) joinStairs(near Near) ID {
	facing, ok := id.Facing()
	if !ok {
		return id
	}
	half := id.Bit("upside_down_bit")
	turned := func(f Face) (Face, bool) {
		s := near.To(f)
		if s.traits().kind != stairs || s.Bit("upside_down_bit") != half {
			return 0, false
		}
		its, _ := s.Facing()
		return its, its.Axis() != facing.Axis()
	}
	same := func(f Face) bool { // a stair beside this one that goes on in the same way
		s := near.To(f)
		its, _ := s.Facing()
		return s.traits().kind == stairs && its == facing && s.Bit("upside_down_bit") == half
	}
	if near.To(facing) == Missing || near.To(facing.Opposite()) == Missing {
		return id
	}
	corner := "none"
	if its, ok := turned(facing); ok && !same(its.Opposite()) {
		if corner = "outer_left"; its == facing.Right() {
			corner = "outer_right"
		}
	} else if its, ok := turned(facing.Opposite()); ok && !same(its) {
		if corner = "inner_left"; its == facing.Right() {
			corner = "inner_right"
		}
	}
	return id.WithText("minecraft:corner", corner)
}

func (id ID) joinWire(near Near) ID {
	wire := func(b ID) bool { return b.short() == "redstone_wire" }
	up := near.To(Up)
	covered := up != Missing && !up.Transparent()
	var how [6]string
	for _, f := range Horizontal {
		s := near.To(f)
		switch {
		case s == Missing:
			how[f] = id.Text("redstone_" + f.String())
		case !covered && wire(near.From(f).To(Up)):
			if how[f] = "side"; s.Holds(f.Opposite()) == HoldsAll {
				how[f] = "up"
			}
		case wire(s), takesPower(s, f), s.Transparent() && wire(near.From(f).To(Down)):
			how[f] = "side"
		default:
			how[f] = "none"
		}
	}
	for _, f := range Horizontal {
		h := how[f]
		if h == "none" && how[f.Left()] == "none" && how[f.Right()] == "none" {
			h = "side" // a lone wire is a cross, and one with a single neighbour goes straight on
		}
		id = id.WithText("redstone_"+f.String(), h)
	}
	return id
}

func takesPower(s ID, f Face) bool {
	switch s.short() {
	case "redstone_block", "redstone_torch", "unlit_redstone_torch", "lever", "daylight_detector", "daylight_detector_inverted", "detector_rail",
		"trapped_chest", "target", "tripwire_hook", "lectern", "sculk_sensor":
		return true
	case "powered_repeater", "unpowered_repeater":
		facing, _ := s.Facing()
		return facing.Axis() == f.Axis()
	case "powered_comparator", "unpowered_comparator":
		return true
	case "observer":
		return s.Text("minecraft:facing_direction") == f.String()
	}
	k := s.traits().kind
	return k == button || k == plate
}

// Open tells whether a door, trapdoor, gate or barrel is open.
func (id ID) Open() bool { return id.Bit("open_bit") }

func (id ID) doubled() (ID, bool) {
	n := id.Name()
	for _, d := range []string{strings.TrimSuffix(n, "_slab") + "_double_slab", strings.Replace(n, "cut_copper_slab", "double_cut_copper_slab", 1)} {
		if t, ok := Lookup(d); ok && d != n {
			return t.States[0].WithText("minecraft:vertical_half", id.Text("minecraft:vertical_half")), true
		}
	}
	return id, false
}
