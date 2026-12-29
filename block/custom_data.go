package block

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// How the client is told about custom blocks.

// geometryName reads the name of the model out of a geometry file.
func geometryName(model []byte) (string, error) {
	var m struct {
		Geometry []struct {
			Description struct{ Identifier string } `json:"description"`
		} `json:"minecraft:geometry"`
	}
	if err := json.Unmarshal(model, &m); err != nil {
		return "", fmt.Errorf("the model: %w", err)
	}
	if len(m.Geometry) == 0 || !strings.HasPrefix(m.Geometry[0].Description.Identifier, "geometry.") {
		return "", errors.New(`the model must be a file with "minecraft:geometry" and a name that begins with "geometry."; in Blockbench: File, Export, Export Bedrock Geometry`)
	}
	return m.Geometry[0].Description.Identifier, nil
}

// Key is the name by which the client finds the texture. Pictures that came with a plugin are named after the block or
// item and the part of it that they are for.
func (t Texture) Key(owner, part string) string {
	if t.Name != "" || len(t.Image) == 0 {
		return t.Name
	}
	key := strings.NewReplacer(":", "_", "/", "_", ".", "_").Replace(owner)
	if part != "" && part != "*" {
		key += "_" + part
	}
	return "corelight_" + key
}

// Pictures lists the pictures of a custom block by their keys, with those of its other looks.
func (c *Custom) Pictures() map[string][]byte {
	out := map[string][]byte{}
	each := func(prefix string, all Texture, sides map[string]Texture) {
		if len(all.Image) > 0 {
			out[all.Key(c.Name, prefix)] = all.Image
		}
		for side, t := range sides {
			if len(t.Image) > 0 {
				out[t.Key(c.Name, prefix+side)] = t.Image
			}
		}
	}
	each("", c.Texture, c.Textures)
	for i, l := range c.Looks {
		each(fmt.Sprintf("look%d", i+1), l.Texture, l.Textures)
	}
	return out
}

// The versions from which on the client wants some things in another way.
const (
	protocol1_21_80 = 800
	protocol1_26_50 = 2193
)

func (c *Custom) materials(protocol int32, prefix string, all Texture, sides map[string]Texture) *nbt.Compound {
	list := nbt.NewCompound()
	add := func(target string, t Texture, part string) {
		m := nbt.NewCompound().SetString("texture", t.Key(c.Name, part))
		render := string(c.Render)
		if render == "" {
			render = "opaque"
		}
		m.SetString("render_method", render).SetByte("face_dimming", 1)
		shade := 1
		if c.Render != Opaque {
			shade = 0
		}
		if protocol >= protocol1_21_80 { // it was only on or off before
			m.SetFloat("ambient_occlusion", float64(shade))
		} else {
			m.SetByte("ambient_occlusion", int64(shade))
		}
		list.SetTag(target, m)
	}
	names := make([]string, 0, len(sides))
	for side := range sides {
		names = append(names, side)
	}
	slices.Sort(names)
	if !all.empty() {
		add("*", all, prefix)
	} else if len(names) > 0 && sides["*"].empty() { // the client needs something for the other sides, too
		first := names[0]
		if !sides["side"].empty() {
			first = "side"
		}
		add("*", sides[first], prefix+first)
	}
	for _, side := range names {
		target := side
		if side == "side" {
			for _, s := range []string{"north", "south", "east", "west"} {
				if sides[s].empty() {
					add(s, sides[side], prefix+side)
				}
			}
			continue
		}
		add(target, sides[side], prefix+side)
	}
	return nbt.NewCompound().SetTag("mappings", nbt.NewCompound()).SetTag("materials", list) // it crashes without mappings
}

func (c *Custom) shape(components *nbt.Compound, protocol int32, geometry string) {
	switch {
	case geometry != "":
		components.SetTag("minecraft:geometry", nbt.NewCompound().SetString("identifier", geometry))
	case protocol >= protocol1_26_50:
		components.SetTag("minecraft:geometry", nbt.NewCompound().SetString("identifier", "minecraft:geometry.full_block"))
	default:
		components.SetTag("minecraft:unit_cube", nbt.NewCompound())
	}
}

func (c *Custom) boxes(components *nbt.Compound) {
	if c.Box == nil && c.Geometry == "" && !c.WalkThrough {
		return
	}
	b := Box{To: [3]float64{16, 16, 16}}
	if c.Box != nil {
		b = *c.Box
	}
	box := func(on bool) *nbt.Compound {
		n := nbt.NewCompound()
		from, size := nbt.NewList(), nbt.NewList()
		for i := range 3 {
			middle := 0.0
			if i != 1 {
				middle = 8 // x and z count from the middle of the block
			}
			if on {
				from.Append(nbt.Float(b.From[i] - middle))
				size.Append(nbt.Float(b.To[i] - b.From[i]))
			} else {
				from.Append(nbt.Float(0))
				size.Append(nbt.Float(0))
			}
		}
		if on {
			n.SetByte("enabled", 1)
		} else {
			n.SetByte("enabled", 0)
		}
		return n.SetTag("origin", from).SetTag("size", size)
	}
	hit := box(!c.WalkThrough)
	parts := nbt.NewList() // the same in the words of newer versions
	if !c.WalkThrough {
		parts.Append(nbt.NewCompound().SetFloat("minX", b.From[0]).SetFloat("minY", b.From[1]).SetFloat("minZ", b.From[2]).
			SetFloat("maxX", b.To[0]).SetFloat("maxY", b.To[1]).SetFloat("maxZ", b.To[2]))
	}
	components.SetTag("minecraft:collision_box", hit.SetTag("boxes", parts))
	components.SetTag("minecraft:selection_box", box(true))
}

func transformation(turns int) *nbt.Compound {
	t := nbt.NewCompound().SetInt("RX", 0).SetInt("RY", int64(turns)).SetInt("RZ", 0)
	for _, k := range []string{"SX", "SY", "SZ"} {
		t.SetFloat(k, 1)
	}
	for _, k := range []string{"TX", "TY", "TZ"} {
		t.SetFloat(k, 0)
	}
	return t
}

// Description is a custom block as a version of the client wants to be told about it.
type Description struct {
	Name       string
	Properties *nbt.Compound
}

var toolTags = []struct {
	tool Tool
	tag  string
}{{Pickaxe, "minecraft:is_pickaxe_item_destructible"}, {Axe, "minecraft:is_axe_item_destructible"}, {Shovel, "minecraft:is_shovel_item_destructible"},
	{Hoe, "minecraft:is_hoe_item_destructible"}, {Sword, "minecraft:is_sword_item_destructible"}, {Shears, "minecraft:is_shears_item_destructible"}}

// FirstNumber is the number of the first custom block in the client.
const FirstNumber = 10000

// Describe lists the custom blocks for a version of the client, in the order of their numbers.
func Describe(protocol int32) (out []Description) {
	for i, t := range byHash(Customs()) {
		c := t.custom
		comp := nbt.NewCompound()
		c.shape(comp, protocol, c.Geometry)
		comp.SetTag("minecraft:material_instances", c.materials(protocol, "", c.Texture, c.Textures))
		c.boxes(comp)
		dampening := int64(15)
		if t.traits.transparent {
			dampening = 0
		}
		comp.SetTag("minecraft:light_emission", nbt.NewCompound().SetByte("emission", int64(c.Light)))
		comp.SetTag("minecraft:light_dampening", nbt.NewCompound().SetByte("lightLevel", dampening))
		comp.SetTag("minecraft:destructible_by_mining", nbt.NewCompound().SetFloat("value", c.Hardness))
		comp.SetTag("minecraft:friction", nbt.NewCompound().SetFloat("value", 1-t.Friction))

		p := nbt.NewCompound()
		query := "q.block_property"
		molang := int64(1)
		if protocol >= protocol1_26_50 {
			query, molang = "q.block_state", 13
		}
		properties, permutations := nbt.NewList(), nbt.NewList()
		property := func(name string, values ...int) {
			l := nbt.NewList()
			for _, v := range values {
				l.Append(nbt.Int(v))
			}
			properties.Append(nbt.NewCompound().SetString("name", name).SetTag("enum", l))
		}
		when := func(name string, value int, components *nbt.Compound) {
			permutations.Append(nbt.NewCompound().SetString("condition", fmt.Sprintf("%s('%s') == %d", query, name, value)).SetTag("components", components))
		}
		if c.Turns {
			property(facingProperty, 2, 3, 4, 5)
			for _, f := range Horizontal {
				v, _ := nbt.Number(customFaces[f])
				when(facingProperty, int(v), nbt.NewCompound().SetTag("minecraft:transformation", transformation(quarterTurns[f])))
			}
		}
		if len(c.Looks) > 0 {
			values := make([]int, len(c.Looks)+1)
			for n := range values {
				values[n] = n
			}
			property(lookProperty, values...)
			for n, l := range c.Looks {
				lc := nbt.NewCompound()
				if !l.Texture.empty() || len(l.Textures) > 0 {
					lc.SetTag("minecraft:material_instances", c.materials(protocol, fmt.Sprintf("look%d", n+1), l.Texture, l.Textures))
				}
				if l.Geometry != "" {
					c.shape(lc, protocol, l.Geometry)
				}
				if l.Light != 0 {
					lc.SetTag("minecraft:light_emission", nbt.NewCompound().SetByte("emission", int64(max(0, l.Light))))
				}
				when(lookProperty, n+1, lc)
			}
		}
		if properties.Len() > 0 {
			comp.SetTag("minecraft:on_player_placing", nbt.NewCompound()) // the client then waits less to show a placed block
			p.SetTag("permutations", permutations).SetTag("properties", properties)
		}
		category, group := c.Category, c.Group
		if c.NotInMenu {
			category, group = "none", ""
		}
		p.SetTag("components", comp).SetInt("molangVersion", molang).
			SetTag("menu_category", nbt.NewCompound().SetString("category", category).SetString("group", group)).
			SetTag("vanilla_block_data", nbt.NewCompound().SetInt("block_id", int64(FirstNumber+i)))
		if protocol >= protocol1_26_50 {
			tags := nbt.NewList()
			for _, tt := range toolTags {
				if c.Tool&tt.tool != 0 {
					tags.Append(nbt.String(tt.tag))
				}
			}
			if tags.Len() > 0 {
				p.SetTag("blockTags", tags)
			}
		}
		out = append(out, Description{t.Name, p})
	}
	return out
}
