package block

import (
	"strconv"
	"strings"
	"testing"
)

// field is a small piece of world for tests.
type field map[[3]int32]ID

func (f field) near(x, y, z int32) Near {
	return func(dx, dy, dz int32) ID {
		if b, ok := f[[3]int32{x + dx, y + dy, z + dz}]; ok {
			return b
		}
		return Air()
	}
}

func (f field) put(t *testing.T, name string, x, y, z int32, c Click) ID {
	t.Helper()
	b := Of(name)
	changes := b.Place(f.near(x, y, z), c)
	if changes == nil {
		t.Fatalf("%s can't be placed", name)
	}
	for _, ch := range changes {
		f[[3]int32{x + ch.X, y + ch.Y, z + ch.Z}] = ch.Block
	}
	return changes[0].Block
}

func want(t *testing.T, got ID, parts ...string) {
	t.Helper()
	for _, p := range parts {
		name, v, _ := strings.Cut(p, "=")
		has := got.Text(name)
		if has == "" && got.Property(name) != nil {
			has = strconv.Itoa(got.Int(name))
		}
		if has != v {
			t.Errorf("%s: %s should be %s", got, name, v)
		}
	}
}

func floor() field {
	f := field{}
	for x := int32(-3); x <= 3; x++ {
		for z := int32(-3); z <= 3; z++ {
			f[[3]int32{x, 0, z}] = Of("grass_block")
		}
	}
	return f
}

func TestPlaceDirections(t *testing.T) {
	south := Click{Face: Up, Y: 1, Yaw: 0}
	east := Click{Face: Up, Y: 1, Yaw: -90}
	if south.Facing() != South || east.Facing() != East || (Click{Yaw: 90}).Facing() != West || (Click{Yaw: 540}).Facing() != North {
		t.Fatal("wrong directions for yaw")
	}
	f := floor()
	want(t, f.put(t, "oak_stairs", 0, 1, 0, south), "weirdo_direction=2", "upside_down_bit=0")
	want(t, f.put(t, "oak_stairs", 0, 1, 0, Click{Face: North, Y: 0.8, Yaw: 180}), "weirdo_direction=3", "upside_down_bit=1")
	want(t, f.put(t, "chest", 0, 1, 0, south), "minecraft:cardinal_direction=north")
	want(t, f.put(t, "furnace", 0, 1, 0, east), "minecraft:cardinal_direction=west")
	want(t, f.put(t, "oak_log", 0, 1, 0, Click{Face: East}), "pillar_axis=x")
	want(t, f.put(t, "trapdoor", 0, 1, 0, Click{Face: North, Y: 0.9}), "upside_down_bit=1")
	want(t, f.put(t, "torch", 0, 1, 0, south), "torch_facing_direction=top")
	want(t, f.put(t, "standing_sign", 0, 1, 0, south), "ground_sign_direction=8")
	want(t, f.put(t, "oak_slab", 0, 1, 0, Click{Face: Down}), "minecraft:vertical_half=top")
	want(t, f.put(t, "lever", 0, 1, 0, east), "lever_direction=up_east_west")
	f[[3]int32{0, 1, 1}] = Of("stone")
	delete(f, [3]int32{0, 1, 0})
	want(t, f.put(t, "torch", 0, 1, 0, Click{Face: North}), "torch_facing_direction=south")
	want(t, f.put(t, "ladder", 0, 1, 0, Click{Face: North}), "facing_direction=2")
	if s := f.put(t, "standing_sign", 0, 1, 0, Click{Face: North}); s.Name() != "minecraft:wall_sign" {
		t.Error("a sign on a wall is", s)
	}
	if Of("ladder").Place(f.near(2, 1, 2), Click{Face: North}) != nil {
		t.Error("a ladder hangs in the air")
	}
	want(t, f.put(t, "oak_leaves", 2, 1, 2, south), "persistent_bit=1")
}

func TestPlaceHalves(t *testing.T) {
	f := floor()
	d := f.put(t, "wooden_door", 0, 1, 0, Click{Face: Up})
	want(t, d, "minecraft:cardinal_direction=west", "upper_block_bit=0", "door_hinge_bit=0")
	top := f[[3]int32{0, 2, 0}]
	want(t, top, "upper_block_bit=1")
	if !d.Stays(f.near(0, 1, 0)) || !top.Stays(f.near(0, 2, 0)) {
		t.Error("the door falls out")
	}
	if fc, ok := d.OtherHalf(); !ok || fc != Up {
		t.Error("the door has no top")
	}
	// Looking south, left is east: a second door there gets its hinge on the other side.
	want(t, f.put(t, "wooden_door", -1, 1, 0, Click{Face: Up}), "door_hinge_bit=1")
	delete(f, [3]int32{0, 2, 0})
	if d.Stays(f.near(0, 1, 0)) {
		t.Error("half a door stays")
	}
	b := f.put(t, "bed", 2, 1, 0, Click{Face: Up})
	if head := f[[3]int32{2, 1, 1}]; !b.Is(head) || !head.Bit("head_piece_bit") {
		t.Error("the bed has no head")
	}
	s := f.put(t, "oak_slab", 1, 1, -2, Click{Face: Up, Y: 1})
	if s.Fits(s, Click{Face: North, Y: 0.2, Inside: true}) {
		t.Error("a slab fits into the full half")
	}
	if !s.Fits(s, Click{Face: North, Y: 0.6, Inside: true}) {
		t.Error("the upper half is free")
	}
	if n := s.Place(f.near(1, 1, -2), Click{Face: Up}); n == nil || !strings.Contains(n[0].Block.Name(), "double") {
		t.Error("two slabs make", n)
	}
	for _, n := range []string{"oak_slab", "cut_copper_slab", "waxed_oxidized_cut_copper_slab", "smooth_stone_slab"} {
		if d, ok := Of(n).doubled(); !ok || d.traits().kind != doubleSlab {
			t.Error("no double", n, d)
		}
	}
}

func TestJoin(t *testing.T) {
	f := floor()
	up := Click{Face: Up}
	f.put(t, "oak_fence", 0, 1, 0, up)
	b := f.put(t, "birch_fence", 1, 1, 0, up)
	want(t, b, "minecraft:connection_west=1", "minecraft:connection_east=0")
	want(t, f[[3]int32{0, 1, 0}].Join(f.near(0, 1, 0)), "minecraft:connection_east=1")
	want(t, Of("nether_brick_fence").Join(f.near(-1, 1, 0)), "minecraft:connection_east=0")
	missing := func(x, y, z int32) ID { return Missing }
	if b.Join(missing) != b {
		t.Error("a fence changes at the edge of the loaded world")
	}
	f = floor()
	a := f.put(t, "oak_stairs", 0, 1, 0, Click{Face: Up, Yaw: 0})
	want(t, a, "minecraft:corner=none")
	f.put(t, "oak_stairs", 0, 1, 1, Click{Face: Up, Yaw: 90}) // west, right of south
	want(t, a.Join(f.near(0, 1, 0)), "minecraft:corner=outer_right")
	delete(f, [3]int32{0, 1, 1})
	f.put(t, "oak_stairs", 0, 1, -1, Click{Face: Up, Yaw: -90})
	want(t, a.Join(f.near(0, 1, 0)), "minecraft:corner=inner_left")
	f = floor()
	f.put(t, "cobblestone_wall", 0, 1, 0, up)
	f.put(t, "cobblestone_wall", 1, 1, 0, up)
	f.put(t, "cobblestone_wall", -1, 1, 0, up)
	want(t, f[[3]int32{0, 1, 0}].Join(f.near(0, 1, 0)), "wall_connection_type_east=short", "wall_connection_type_north=none", "wall_post_bit=0")
}

func TestStays(t *testing.T) {
	f := floor()
	for _, n := range []string{"torch", "rail", "redstone_wire", "stone_pressure_plate", "poppy", "oak_sapling", "white_carpet", "lantern", "snow_layer", "ladder"} {
		b := Of(n)
		if n == "ladder" {
			b = b.WithFacing(North)
			f[[3]int32{0, 1, 1}] = Of("stone")
		}
		if !b.Stays(f.near(0, 1, 0)) {
			t.Errorf("%s doesn't stay on the ground", n)
		}
		if b.Stays(field{}.near(0, 1, 0)) {
			t.Errorf("%s stays in the air", n)
		}
	}
	if !Of("torch").Stays(func(x, y, z int32) ID { return Missing }) {
		t.Error("a torch falls off where nothing is loaded")
	}
}

// Every block must be placeable in some way without a panic, and turning must work for all its directions.
func TestPlaceAll(t *testing.T) {
	none := 0
	for _, ty := range blocks().types {
		id, placed := ty.States[0], false
		for face := Down; face <= East; face++ {
			for _, ground := range []string{"grass_block", "farmland", "soul_sand", "stone", "sand", "jungle_log", "water", "crimson_nylium"} {
				f := field{{0, 0, 0}: Of(ground), {0, 2, 0}: Air(), {1, 0, 0}: Of("water")}
				x, y, z := face.Opposite().Offset()
				f[[3]int32{x, 1 + y, z}] = Of(ground)
				if ch := id.Place(f.near(0, 1, 0), Click{Face: face, Y: 0.3}); ch != nil {
					placed = true
				}
			}
		}
		if !placed {
			none++
			t.Log("never placed:", ty.Name)
		}
		if _, ok := id.Facing(); ok {
			_, values := id.facing()
			for f := range values {
				if g, ok := id.WithFacing(f).Facing(); id.WithFacing(f) != id && (!ok || g != f) {
					t.Errorf("%s turned to %s faces %s", ty.Name, f, g)
				}
			}
		}
	}
	if none > 12 {
		t.Errorf("%d blocks can't be placed at all", none)
	}
}
