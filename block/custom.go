package block

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// Custom describes a block that the game doesn't have itself. Only Name and a texture are needed.
type Custom struct {
	// Name is the block's name with a prefix of your own, such as "myserver:ruby_ore". Never change it later: worlds
	// know the block by it.
	Name string
	// Title is what players read.
	Title string

	// Texture covers all sides. Textures are for single ones: "up", "down", "north" (the front), "south", "east",
	// "west", "side" for all but the top and the bottom, or a material of the model.
	Texture  Texture
	Textures map[string]Texture
	Render   Render
	// Model is a Blockbench model (the JSON file of its geometry). Without one the block is a cube. Geometry is its name
	// in the file, such as "geometry.chair"; it's only needed for a model that comes from a resource pack.
	Model    []byte
	Geometry string
	// Looks are more ways the block can look, up to 15, to be chosen with ID.WithLook. Look 0 is the block's own.
	Looks []Look

	// Box is what players bump into and point at; nil stands for a full cube.
	Box *Box
	// WalkThrough is for blocks that don't stop anyone, such as flowers.
	WalkThrough bool
	// SeeThrough is for blocks that let light through. Blocks with a model or a Box always do.
	SeeThrough bool
	// Turns makes the front of the block face the player who places it.
	Turns bool

	// Hardness is how long it takes to break the block: 1.5 for stone, 0 for at once, and -1 for never.
	Hardness float64
	// BlastResistance is how well it stands explosions. 0 stands for five times the hardness.
	BlastResistance float64
	// Tool is what breaks it faster. With a Level it drops nothing unless the tool has that level.
	Tool  Tool
	Level int
	// Drops is what it leaves. Without any, and without NoDrops, it's the block itself.
	Drops   []Drop
	NoDrops bool

	Light     int     // that it gives, from 0 to 15
	Friction  float64 // 0 stands for the usual 0.6; ice has 0.98
	Burns     bool    // fire can destroy it
	Sound     string  // "stone", "wood", "metal", "glass", "gravel", "grass", "cloth", "sand" and others; only with textures from images
	Category  string  // where it is in the creative menu: "construction" (used if empty), "nature", "equipment" or "items"
	Group     string  // a group there to put it in, such as "itemGroup.name.ore"
	NotInMenu bool
}

// Texture is a picture: either an Image that comes with the plugin, or the Name of one in a resource pack (for blocks in
// textures/terrain_texture.json, for items in textures/item_texture.json). The game's own names work too.
type Texture struct {
	Name  string
	Image []byte // a PNG file, usually 16x16
}

// Image is a texture from a PNG file, for example one that is built into the program with go:embed.
func Image(png []byte) Texture { return Texture{Image: png} }

// Named is a texture from a resource pack or from the game itself, such as "stone".
func Named(name string) Texture { return Texture{Name: name} }

func (t Texture) empty() bool { return t.Name == "" && len(t.Image) == 0 }

// Look is another look of a custom block. What's empty stays as it is in the block.
type Look struct {
	Texture  Texture
	Textures map[string]Texture
	Geometry string
	Light    int // that it gives; -1 for none
}

// Render is how a texture is drawn.
type Render string

const (
	Opaque Render = ""           // no holes
	Cutout Render = "alpha_test" // with holes, such as leaves
	Blend  Render = "blend"      // glassy
)

// Box is a part of the space of a block, in sixteenths: the whole block goes from 0, 0, 0 to 16, 16, 16.
type Box struct{ From, To [3]float64 }

// Drop is something a custom block leaves when it's broken. A Min and Max of 0 stand for one.
type Drop struct {
	Item     string
	Min, Max int
}

// The properties of custom blocks. The client must get them in this order; the first one changes fastest in its palette.
const (
	facingProperty = "corelight:facing"
	lookProperty   = "corelight:look"
)

var customs struct {
	sync.Mutex
	list    []*Type
	errs    []error
	changed []func()
	closed  bool
}

var nameRule = regexp.MustCompile(`^[a-z0-9_.-]+:[a-z0-9_./-]+$`)

// CheckName tells what is wrong with the name of a custom block or item.
func CheckName(name string) error {
	switch {
	case !nameRule.MatchString(name):
		return fmt.Errorf("the name %q must look like myserver:ruby, in small letters", name)
	case strings.HasPrefix(name, "minecraft:"), strings.HasPrefix(name, "corelight:"):
		return fmt.Errorf("the name %q needs a prefix of your own instead of %s", name, name[:strings.Index(name, ":")])
	}
	return nil
}

// Register adds a block to the game. Do it in a variable of the plugin's package or in its init function: once the
// server has started it's too late. What is wrong with the block is reported when the server starts.
func Register(c Custom) ID {
	id, err := Add(c)
	if errors.Is(err, ErrClosed) {
		panic(fmt.Sprintf("block %s: %v, in a variable of the package or in func init", c.Name, err))
	} else if err != nil {
		customs.Lock()
		defer customs.Unlock()
		customs.errs = append(customs.errs, err)
	}
	return id
}

// ErrClosed is returned if it's too late to add something.
var ErrClosed = errors.New("blocks must be registered before the server starts")

// Add is Register for those who want to deal with mistakes themselves. After an error the block doesn't exist.
func Add(c Custom) (ID, error) {
	r := blocks()
	customs.Lock()
	defer customs.Unlock()
	if customs.closed {
		return r.info, ErrClosed
	}
	if err := r.check(&c); err != nil {
		return r.info, fmt.Errorf("block %s: %w", c.Name, err)
	}
	t := &Type{Name: c.Name, Hardness: c.Hardness, BlastResistance: c.BlastResistance, Friction: c.Friction, Brightness: float64(c.Light), Opacity: 1, custom: &c}
	if t.BlastResistance == 0 {
		t.BlastResistance = max(0, c.Hardness) * 5
	}
	if t.Friction == 0 {
		t.Friction = 0.6
	}
	if c.Burns {
		t.FlameEncouragement, t.Flammability = 5, 20
	}
	v := traits{transparent: c.SeeThrough || c.WalkThrough || c.Box != nil || c.Geometry != ""}
	v.hollow = v.transparent && (c.WalkThrough || c.Box != nil)
	t.traits = v
	if v.transparent {
		t.Opacity = 0
	}
	facings := []int{0}
	if c.Turns {
		facings = []int{2, 3, 4, 5}
	}
	for look := range len(c.Looks) + 1 {
		for _, f := range facings {
			d := StateData{Name: c.Name, States: map[string]nbt.Tag{}, Version: r.states[0].data.Version}
			if c.Turns {
				d.States[facingProperty] = nbt.Int(f)
			}
			if len(c.Looks) > 0 {
				d.States[lookProperty] = nbt.Int(look)
			}
			id := ID(len(r.states))
			t.States = append(t.States, id)
			r.states = append(r.states, stateInfo{d, t})
			r.byKey[d.key()] = id
		}
	}
	r.types[c.Name] = t
	customs.list = append(customs.list, t)
	palettes.Clear()
	for _, f := range customs.changed {
		f()
	}
	return t.States[0], nil
}

func (r *registry) check(c *Custom) error {
	if err := CheckName(c.Name); err != nil {
		return err
	}
	if r.types[c.Name] != nil {
		return errors.New("there is a block with this name already")
	}
	for side, t := range c.Textures {
		if t.empty() {
			return fmt.Errorf("the texture %q is empty", side)
		}
	}
	switch {
	case c.Texture.empty() && len(c.Textures) == 0:
		return errors.New("it has no texture")
	case len(c.Looks) > 15:
		return errors.New("it has more than 15 other looks")
	case c.Light < 0 || c.Light > 15:
		return errors.New("the light must be from 0 to 15")
	case math.IsNaN(c.Hardness) || c.Hardness < 0 && c.Hardness != -1:
		return errors.New("the hardness must be 0 or more, or -1")
	case c.Render != Opaque && c.Render != Cutout && c.Render != Blend:
		return fmt.Errorf("there is no way %q to draw a block", c.Render)
	case !slices.Contains([]string{"", "construction", "nature", "equipment", "items"}, c.Category):
		return fmt.Errorf("there is no category %q", c.Category)
	}
	if c.Category == "" {
		c.Category = "construction"
	}
	if c.Render != Opaque {
		c.SeeThrough = true
	}
	if c.Title == "" {
		c.Title = titleOf(c.Name)
	}
	if b := c.Box; b != nil {
		for i := range 3 {
			if low, high := b.From[i], b.To[i]; !(low >= 0 && low < high && high <= 16) {
				return errors.New("the box must be inside of the block, from 0 to 16")
			}
		}
	}
	if len(c.Model) > 0 {
		name, err := geometryName(c.Model)
		if err != nil {
			return err
		}
		if c.Geometry == "" {
			c.Geometry = name
		}
	}
	c.Looks = slices.Clone(c.Looks)
	for i := range c.Looks {
		if l := c.Looks[i].Light; l < -1 || l > 15 {
			return errors.New("the light must be from 0 to 15")
		}
	}
	return nil
}

func titleOf(name string) string {
	words := strings.Fields(strings.ReplaceAll(name[strings.Index(name, ":")+1:], "_", " "))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// TitleOf makes a title from a name: "Ruby Ore" from "myserver:ruby_ore".
func TitleOf(name string) string { return titleOf(name) }

// Close ends the time in which blocks can be registered, and returns what was wrong with them.
func Close() error {
	blocks()
	customs.Lock()
	defer customs.Unlock()
	customs.closed = true
	return errors.Join(customs.errs...)
}

// OnRegister calls f after every new custom block, for what is worked out from the list of blocks.
func OnRegister(f func()) { customs.changed = append(customs.changed, f) }

// Customs lists the custom blocks in the order they were registered.
func Customs() []*Type {
	customs.Lock()
	defer customs.Unlock()
	return slices.Clone(customs.list)
}

// Custom is what a custom block was registered with, or nil for the game's own blocks. It must not be changed.
func (t *Type) Custom() *Custom { return t.custom }

// Vanilla is the name without "minecraft:", or nothing for custom blocks.
func (id ID) Vanilla() string { return id.short() }

// Look is the number of the look that a custom block has.
func (id ID) Look() int { return id.Int(lookProperty) }

// WithLook gives a custom block another of its looks. It stays as it is if there is no such look.
func (id ID) WithLook(n int) ID { return id.WithInt(lookProperty, n) }

func (id ID) customNature() (v nature) {
	t := id.Type()
	c := t.custom
	if c == nil {
		return nature{filter: 15}
	}
	light := c.Light
	if n := id.Look(); n > 0 {
		if l := c.Looks[n-1].Light; l != 0 {
			light = max(0, l)
		}
	}
	v.light = uint8(light)
	if !t.traits.transparent {
		v.filter = 15
	}
	return v
}

// customBox is the box as it stands, from 0 to 1.
func (id ID) customBox() (low, high [3]float64, ok bool) {
	c := id.Type().custom
	high = [3]float64{1, 1, 1}
	if c == nil || c.WalkThrough {
		return low, high, c == nil
	}
	if c.Box == nil {
		return low, high, true
	}
	for i := range 3 {
		low[i], high[i] = c.Box.From[i]/16, c.Box.To[i]/16
	}
	turns := 0
	if f, ok := id.Facing(); ok {
		turns = quarterTurns[f]
	}
	for range turns { // north to west: x goes to 1-z... and z to x, seen from above
		low[0], high[0], low[2], high[2] = low[2], high[2], 1-high[0], 1-low[0]
	}
	return low, high, true
}

// quarterTurns is how often a model, whose front is in the north, is turned to look into a direction.
var quarterTurns = map[Face]int{North: 0, West: 1, South: 2, East: 3}

// ---- blocks this server doesn't know

// strangers are blocks in worlds that nobody has registered: those of a plugin that is gone, or of a newer version. They
// keep their names, so that nothing is lost when the chunk is saved.
var strangers struct {
	sync.RWMutex
	ids  map[string]ID
	list []*stateInfo
}

const firstStranger ID = 1 << 30

// Keep returns an ID for a state that isn't known. Players see it as Unknown.
func Keep(s StateData) ID {
	if id, ok := FromData(s); ok {
		return id
	}
	strangers.Lock()
	defer strangers.Unlock()
	k := s.key()
	id, ok := strangers.ids[k]
	if !ok {
		if strangers.ids == nil {
			strangers.ids = map[string]ID{}
		}
		id = firstStranger + ID(len(strangers.list))
		strangers.ids[k] = id
		strangers.list = append(strangers.list, &stateInfo{s, Unknown().Type()})
	}
	return id
}

func stranger(id ID) *stateInfo {
	if id < firstStranger || id == Missing {
		return nil
	}
	strangers.RLock()
	defer strangers.RUnlock()
	if i := int(id - firstStranger); i < len(strangers.list) {
		return strangers.list[i]
	}
	return nil
}
