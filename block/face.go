package block

import (
	"strings"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// Face is a side of a block, or a direction.
type Face int

const (
	Down Face = iota
	Up
	North // -Z
	South // +Z
	West  // -X
	East  // +X
)

// Horizontal are the four sides.
var Horizontal = [4]Face{North, South, West, East}

// Valid tells whether it's one of the six faces.
func (f Face) Valid() bool { return f >= Down && f <= East }

// Opposite is the other side.
func (f Face) Opposite() Face { return f ^ 1 }

// Vertical tells whether it's Up or Down.
func (f Face) Vertical() bool { return f == Down || f == Up }

// Axis is "x", "y" or "z".
func (f Face) Axis() string { return [...]string{"y", "y", "z", "z", "x", "x"}[f] }

// Right turns a horizontal face a quarter clockwise, as seen from above.
func (f Face) Right() Face { return [...]Face{Down, Up, East, West, North, South}[f] }

// Left turns a horizontal face a quarter counterclockwise.
func (f Face) Left() Face { return f.Right().Opposite() }

// Offset is the way to the block on that side.
func (f Face) Offset() (x, y, z int32) {
	o := [...][3]int32{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}[f]
	return o[0], o[1], o[2]
}

func (f Face) String() string { return [...]string{"down", "up", "north", "south", "west", "east"}[f] }

type faceValues map[Face]nbt.Tag

func numbers(down, up, north, south, west, east int) faceValues {
	v := faceValues{}
	for i, n := range []int{down, up, north, south, west, east} {
		if n >= 0 {
			v[Face(i)] = nbt.Int(n)
		}
	}
	return v
}

var (
	faceNames = faceValues{Down: nbt.String("down"), Up: nbt.String("up"), North: nbt.String("north"), South: nbt.String("south"),
		West: nbt.String("west"), East: nbt.String("east")}
	sideNames = faceValues{North: nbt.String("north"), South: nbt.String("south"), West: nbt.String("west"), East: nbt.String("east")}
	// The game has doors turned by a quarter and torches turned around.
	doorNames  = faceValues{North: nbt.String("east"), East: nbt.String("south"), South: nbt.String("west"), West: nbt.String("north")}
	torchNames = faceValues{West: nbt.String("east"), South: nbt.String("north"), North: nbt.String("south"), East: nbt.String("west"), Up: nbt.String("top")}

	classicFaces  = numbers(0, 1, 2, 3, 4, 5)
	endRodFaces   = numbers(0, 1, 3, 2, 5, 4)
	stairFaces    = numbers(-1, -1, 3, 2, 1, 0)
	southFirst    = numbers(-1, -1, 2, 0, 1, 3)
	northFirst    = numbers(-1, -1, 0, 2, 3, 1)
	coralFanFaces = numbers(-1, -1, 2, 3, 0, 1)
)

var customFaces = faceValues{North: nbt.Int(2), South: nbt.Int(3), West: nbt.Int(4), East: nbt.Int(5)}

// facing tells which property holds the direction of a block, and its values.
func (id ID) facing() (property string, values faceValues) {
	st, n := id.info().data.States, id.short()
	has := func(p string) bool { _, ok := st[p]; return ok }
	switch {
	case has(facingProperty):
		return facingProperty, customFaces
	case has("minecraft:cardinal_direction"):
		if strings.HasSuffix(n, "_door") {
			return "minecraft:cardinal_direction", doorNames
		}
		return "minecraft:cardinal_direction", sideNames
	case has("minecraft:block_face"):
		return "minecraft:block_face", faceNames
	case has("minecraft:facing_direction"):
		return "minecraft:facing_direction", faceNames
	case has("torch_facing_direction"):
		return "torch_facing_direction", torchNames
	case has("weirdo_direction"):
		return "weirdo_direction", stairFaces
	case has("coral_direction"):
		return "coral_direction", coralFanFaces
	case has("facing_direction"):
		if n == "end_rod" {
			return "facing_direction", endRodFaces
		}
		return "facing_direction", classicFaces
	case has("direction"):
		switch {
		case strings.HasSuffix(n, "trapdoor"):
			return "direction", stairFaces
		case n == "cocoa", n == "compound_creator", n == "element_constructor", n == "lab_table", n == "material_reducer":
			return "direction", northFirst
		case n != "chalkboard":
			return "direction", southFirst
		}
	}
	return "", nil
}

// Facing is the direction of the block. ok is false for blocks that have none.
func (id ID) Facing() (f Face, ok bool) {
	property, values := id.facing()
	if values == nil {
		return 0, false
	}
	v := id.Property(property)
	for f, want := range values {
		if nbt.Equal(v, want) {
			return f, true
		}
	}
	return 0, false
}

// WithFacing turns the block. It stays as it is if it can't have that direction.
func (id ID) WithFacing(f Face) ID {
	property, values := id.facing()
	if v, ok := values[f]; ok {
		return id.With(property, v)
	}
	return id
}

// short is the name without "minecraft:", or nothing for custom blocks: no rule that goes by the name is for them.
func (id ID) short() string {
	n, ok := strings.CutPrefix(id.info().data.Name, "minecraft:")
	if !ok {
		return ""
	}
	return n
}

// Bit is a property that is on or off.
func (id ID) Bit(name string) bool { v, _ := nbt.Number(id.Property(name)); return v != 0 }

// WithBit switches a property on or off.
func (id ID) WithBit(name string, on bool) ID {
	var v nbt.Byte
	if on {
		v = 1
	}
	return id.With(name, v)
}

// Int is a property that is a number.
func (id ID) Int(name string) int { v, _ := nbt.Number(id.Property(name)); return int(v) }

// WithInt changes a property that is a number.
func (id ID) WithInt(name string, v int) ID { return id.With(name, nbt.Int(v)) }

// Text is a property that is a word.
func (id ID) Text(name string) string { v, _ := id.Property(name).(nbt.String); return string(v) }

// WithText changes a property that is a word.
func (id ID) WithText(name, v string) ID { return id.With(name, nbt.String(v)) }
