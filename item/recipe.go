package item

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"corelight/gamedata"
)

// Where recipes are made.
const (
	CraftingTable = "crafting_table" // also the 2x2 grid of the inventory, if it's small enough
	Stonecutter   = "stonecutter"
	Cartography   = "cartography_table"
	SmithingTable = "smithing_table" // Input is the template, the item and the material
	Furnace       = "furnace"
	BlastFurnace  = "blast_furnace"
	Smoker        = "smoker"
	Campfire      = "campfire"
	SoulCampfire  = "soul_campfire"
)

// AnyMeta in an ingredient means that the item's meta value doesn't matter.
const AnyMeta = 32767

// Ingredient is an item that a recipe needs one of, or any item with a tag such as "minecraft:planks".
// The zero value is an empty place in a shaped recipe.
type Ingredient struct {
	Name string
	Meta int
	Tag  string
}

// Any is an ingredient that takes the item with any meta value.
func Any(name string) Ingredient {
	if !strings.Contains(name, ":") {
		name = "minecraft:" + name
	}
	return Ingredient{Name: name, Meta: AnyMeta}
}

// Tagged is an ingredient that takes all items with a tag.
func Tagged(tag string) Ingredient {
	if !strings.Contains(tag, ":") {
		tag = "minecraft:" + tag
	}
	return Ingredient{Tag: tag}
}

// Empty reports whether nothing belongs there.
func (i Ingredient) Empty() bool { return i.Name == "" && i.Tag == "" }

// Matches tells whether the item will do.
func (i Ingredient) Matches(s Stack) bool {
	switch {
	case s.Empty() || i.Empty():
		return s.Empty() && i.Empty()
	case i.Tag != "":
		return HasTag(s.Name, i.Tag)
	}
	return s.Name == i.Name && (i.Meta == AnyMeta || i.Meta == s.Meta)
}

// Recipe makes items out of other items.
type Recipe struct {
	Station string
	// Width is the width of a shaped recipe, whose ingredients are then listed row by row. It's 0 if the order doesn't matter.
	Width  int
	Input  []Ingredient
	Output []Stack // for armour trims it's empty
	// KeepsData means that what is made has the name, the content and the rest of the data of the first ingredient,
	// as a shulker box that is dyed.
	KeepsData bool
}

// Needs lists the ingredients without the empty places.
func (r *Recipe) Needs() (out []Ingredient) {
	for _, i := range r.Input {
		if !i.Empty() {
			out = append(out, i)
		}
	}
	return out
}

// FitsInHand tells whether the 2x2 grid of the inventory is enough.
func (r *Recipe) FitsInHand() bool {
	if r.Width == 0 {
		return len(r.Input) <= 4
	}
	return r.Width <= 2 && len(r.Input) <= 2*r.Width
}

// Uses tells whether the items are exactly what is needed to make the recipe a number of times, with nothing left.
func (r *Recipe) Uses(items []Stack, times int) bool {
	left := make([]int, len(items))
	total := 0
	for i, s := range items {
		if !s.Empty() {
			left[i] = s.Count
			total += s.Count
		}
	}
	needs := r.Needs()
	if times < 1 || total != times*len(needs) {
		return false
	}
	// The same ingredient several times is one that needs more.
	type need struct {
		Ingredient
		n int
	}
	var list []need
	for _, i := range needs {
		found := false
		for k := range list {
			if list[k].Ingredient == i {
				list[k].n += times
				found = true
			}
		}
		if !found {
			list = append(list, need{i, times})
		}
	}
	// Two ingredients can take the same item ("any planks" and "oak planks"), so what one has taken may be given to
	// another: search for a way to share everything out.
	taken := make([][]int, len(list))
	for k := range list {
		taken[k] = make([]int, len(items))
	}
	var give func(k int, seen []bool) bool // finds one item for ingredient k
	give = func(k int, seen []bool) bool {
		for i, s := range items {
			if left[i] > 0 && list[k].Matches(s) {
				n := min(left[i], list[k].n)
				left[i] -= n
				taken[k][i] += n
				list[k].n -= n
				return true
			}
		}
		for i, s := range items {
			if seen[i] || s.Empty() || !list[k].Matches(s) {
				continue
			}
			seen[i] = true
			for o := range list {
				if o == k || taken[o][i] == 0 {
					continue
				}
				taken[o][i]--
				list[o].n++
				if give(o, seen) {
					taken[k][i]++
					list[k].n--
					return true
				}
				taken[o][i]++
				list[o].n--
			}
		}
		return false
	}
	for k := range list {
		for list[k].n > 0 {
			if !give(k, make([]bool, len(items))) {
				return false
			}
		}
	}
	return true
}

// ---- tags

type tagList map[string]map[string]bool

func loadTags(file string) tagList {
	var raw map[string][]string
	gamedata.JSON(file, &raw)
	out := tagList{}
	for t, names := range raw {
		out[t] = map[string]bool{}
		for _, n := range names {
			out[t][n] = true
		}
	}
	return out
}

var (
	itemTags = sync.OnceValue(func() tagList { return loadTags("item_tags.json") })
	oldTags  = sync.OnceValue(func() tagList { return loadTags("item_tags-1.20.0.json") })
)

// HasTag tells whether an item has one of the game's tags, such as "minecraft:planks".
func HasTag(name, tag string) bool { return itemTags()[tag][name] }

// tag tells which items the version itself puts under a tag; nil if it doesn't have the tag.
func (v *Version) tag(tag string) map[string]bool {
	old, ok := oldTags()[tag]
	if v.protocol < 630 { // 1.20.50
		return old
	}
	now := itemTags()[tag]
	if !ok {
		// A tag that came later. It isn't known when, but it can't have been before the last of its items.
		for name := range now {
			if _, has := v.ID(name); !has {
				return nil
			}
		}
	}
	return now
}

// ---- the game's recipes

type recipeItem struct {
	Name  string          `json:"name"`
	Count int             `json:"count"`
	Meta  int             `json:"meta"`
	State json.RawMessage `json:"block_states"`
	NBT   string          `json:"nbt"`
	Tag   string          `json:"tag"`
}

func (r *recipeItem) UnmarshalJSON(b []byte) error {
	if b[0] == '"' {
		return json.Unmarshal(b, &r.Name)
	}
	type plain recipeItem
	return json.Unmarshal(b, (*plain)(r))
}

func (r recipeItem) ingredient() Ingredient { return Ingredient{r.Name, r.Meta, r.Tag} }

func (r recipeItem) stack() (Stack, bool) {
	s, ok := New(r.Name, max(1, r.Count))
	s.Meta = r.Meta
	if r.NBT != "" {
		s.NBT = decodeNBT(r.NBT)
	}
	return s, ok
}

// known tells whether an ingredient exists in the newest version.
func (i Ingredient) known() bool {
	if i.Tag != "" {
		return len(itemTags()[i.Tag]) > 0
	}
	_, ok := latest().ids[i.Name]
	return ok
}

// Recipes returns the game's own recipes. They must not be changed.
var Recipes = sync.OnceValue(func() []*Recipe {
	var out []*Recipe
	add := func(r *Recipe, output ...recipeItem) {
		for _, o := range output {
			s, ok := o.stack()
			if !ok {
				return
			}
			r.Output = append(r.Output, s)
		}
		for _, i := range r.Input {
			if !i.Empty() && !i.known() {
				return
			}
		}
		out = append(out, r)
	}
	stations := map[string]bool{CraftingTable: true, Stonecutter: true, Cartography: true, Furnace: true, BlastFurnace: true, Smoker: true, Campfire: true, SoulCampfire: true}

	for _, file := range []string{"shapeless_crafting", "shapeless_shulker_box"} {
		var shapeless []struct {
			Block         string
			Input, Output []recipeItem
		}
		gamedata.JSON("recipes/"+file+".json", &shapeless)
		seen := map[string]bool{}
		for _, d := range shapeless {
			if !stations[d.Block] {
				continue
			}
			r := &Recipe{Station: d.Block, KeepsData: file == "shapeless_shulker_box"}
			for _, i := range d.Input {
				r.Input = append(r.Input, i.ingredient())
			}
			if r.KeepsData { // some are listed twice
				key := fmt.Sprint(r.Input, d.Output)
				if seen[key] {
					continue
				}
				seen[key] = true
			}
			add(r, d.Output...)
		}
	}
	var shaped []struct {
		Block  string
		Input  map[string]recipeItem
		Shape  []string
		Output []recipeItem
	}
	gamedata.JSON("recipes/shaped_crafting.json", &shaped)
	for _, d := range shaped {
		if !stations[d.Block] {
			continue
		}
		r := &Recipe{Station: d.Block}
		for _, row := range d.Shape {
			r.Width = max(r.Width, len(row))
		}
		for _, row := range d.Shape {
			for x := range r.Width {
				var i Ingredient
				if x < len(row) && row[x] != ' ' {
					i = d.Input[row[x:x+1]].ingredient()
				}
				r.Input = append(r.Input, i)
			}
		}
		add(r, d.Output...)
	}
	for _, file := range []string{"smithing", "smithing_trim"} {
		var smithing []struct {
			Template, Input, Addition recipeItem
			Output                    *recipeItem
		}
		gamedata.JSON("recipes/"+file+".json", &smithing)
		for _, d := range smithing {
			r := &Recipe{Station: SmithingTable, Input: []Ingredient{d.Template.ingredient(), d.Input.ingredient(), d.Addition.ingredient()}}
			if d.Output != nil {
				add(r, *d.Output)
			} else {
				add(r)
			}
		}
	}
	return out
})

// SpecialRecipes are the numbers of what the client works out by itself: repairing, copying books, fireworks, maps, ...
var SpecialRecipes = sync.OnceValue(func() (out []string) {
	gamedata.JSON("recipes/special_hardcoded.json", &out)
	return out
})

// Brewing is a potion that becomes another one. The meta value of a potion says what it does.
type Brewing struct {
	Input, Ingredient Ingredient
	Output            Stack
	// Container recipes change the bottle, such as gunpowder does. The potion in it stays the same.
	Container bool
}

// Brew returns what the ingredient makes of a bottle, or an empty stack.
func (b *Brewing) Brew(bottle, ingredient Stack) Stack {
	if !b.Input.Matches(bottle) || !b.Ingredient.Matches(ingredient) || bottle.Empty() {
		return Stack{}
	}
	if b.Container {
		bottle.Name = b.Output.Name
		return bottle
	}
	return b.Output
}

// BrewingRecipes returns the game's potions. They must not be changed.
var BrewingRecipes = sync.OnceValue(func() []*Brewing {
	var out []*Brewing
	var containers []struct {
		Ingredient recipeItem
		In         string `json:"input_item_name"`
		Out        string `json:"output_item_name"`
	}
	gamedata.JSON("recipes/potion_container_change.json", &containers)
	for _, c := range containers {
		if s, ok := New(c.Out, 1); ok {
			out = append(out, &Brewing{Any(c.In), c.Ingredient.ingredient(), s, true})
		}
	}
	var types []struct{ Input, Ingredient, Output recipeItem }
	gamedata.JSON("recipes/potion_type.json", &types)
	for _, t := range types {
		if s, ok := t.Output.stack(); ok {
			out = append(out, &Brewing{t.Input.ingredient(), t.Ingredient.ingredient(), s, false})
		}
	}
	return out
})

// ---- recipes of a version

// NetworkIngredient is an ingredient in the client's names and numbers. Tag is set for those that take a tag.
type NetworkIngredient struct {
	Name     string
	ID, Meta int
	Tag      string
}

// Ingredient translates an ingredient that isn't a tag. ok is false if the version has no such item.
func (v *Version) Ingredient(i Ingredient) (n NetworkIngredient, ok bool) {
	s, ok := New(i.Name, 1)
	if !ok || i.Tag != "" {
		return n, false
	}
	if i.Meta != AnyMeta {
		s.Meta = i.Meta
	}
	if !v.InMenu(s) {
		return n, false
	}
	net, ok := v.ToNetwork(s)
	if !ok {
		return n, false
	}
	n = NetworkIngredient{Name: v.names[net.ID], ID: net.ID, Meta: net.Meta}
	d, renamed := v.downgrade[i.Name]
	switch {
	case i.Meta == AnyMeta && !(renamed && d.remaps):
		n.Meta = AnyMeta
	case net.Block != 0 && !(renamed && d.remaps && i.Meta == AnyMeta):
		n.Meta = v.blocks.Meta(net.Block)
	}
	return n, true
}

// Members lists the items with a tag that the version has.
func (v *Version) Members(tag string) (out []Ingredient) {
	for _, e := range latest().Entries {
		if HasTag(e.Name, tag) {
			if i := Any(e.Name); v.has(i) {
				out = append(out, i)
			}
		}
	}
	return out
}

func (v *Version) has(i Ingredient) bool { _, ok := v.Ingredient(i); return ok }

// Choices says how to tell the version about an ingredient. Usually there's one way; a tag that the version doesn't
// have, or that has fewer items in it there, is several items instead, and the recipe is sent once for each.
func (v *Version) Choices(i Ingredient) (out []NetworkIngredient) {
	if i.Tag == "" {
		if n, ok := v.Ingredient(i); ok {
			out = append(out, n)
		}
		return out
	}
	own := v.tag(i.Tag)
	if own != nil {
		out = append(out, NetworkIngredient{Tag: i.Tag, Meta: AnyMeta})
	}
	for _, m := range v.Members(i.Tag) {
		n, ok := v.Ingredient(m)
		if ok && !own[m.Name] && !own[n.Name] {
			out = append(out, n)
		}
	}
	return out
}

// ---- burning

var fuelTimes = sync.OnceValue(func() map[string]int {
	out := map[string]int{"coal": 1600, "charcoal": 1600, "coal_block": 16000, "dried_kelp_block": 4000, "blaze_rod": 2400, "lava_bucket": 20000,
		"bow": 200, "crossbow": 200, "fishing_rod": 300, "bowl": 200, "stick": 100, "bamboo": 50, "bamboo_mosaic": 300, "bamboo_mosaic_slab": 150, "bamboo_mosaic_stairs": 300,
		"wooden_sword": 200, "wooden_axe": 200, "wooden_pickaxe": 200, "wooden_shovel": 200, "wooden_hoe": 200, "wooden_spear": 200, "ladder": 300, "scaffolding": 50,
		"chest": 300, "trapped_chest": 300, "barrel": 300, "crafting_table": 300, "bookshelf": 300, "chiseled_bookshelf": 300, "lectern": 300, "composter": 300, "loom": 300,
		"cartography_table": 300, "fletching_table": 300, "smithing_table": 300, "jukebox": 300, "noteblock": 300, "daylight_detector": 300, "banner": 300,
		"azalea": 100, "flowering_azalea": 100, "deadbush": 100, "mangrove_propagule": 100, "mangrove_roots": 300, "bamboo_block": 300, "stripped_bamboo_block": 300}
	burns := []string{"oak", "spruce", "birch", "jungle", "acacia", "dark_oak", "mangrove", "cherry", "bamboo", "pale_oak", "wooden"}
	times := map[string]int{"planks": 300, "log": 300, "wood": 300, "stairs": 300, "slab": 300, "fence": 300, "fence_gate": 300, "trapdoor": 300, "pressure_plate": 300,
		"door": 200, "sign": 200, "hanging_sign": 200, "button": 100, "sapling": 100, "shelf": 300, "boat": 1200, "chest_boat": 1200, "raft": 1200, "chest_raft": 1200}
	for _, e := range latest().Entries {
		n := strings.TrimPrefix(e.Name, "minecraft:")
		if strings.HasSuffix(n, "_wool") {
			out[n] = 100
		}
		if strings.HasSuffix(n, "_carpet") {
			out[n] = 67
		}
		bare := strings.TrimPrefix(n, "stripped_")
		if n == "trapdoor" {
			out[n] = 300
		}
		for _, w := range burns {
			if kind, ok := strings.CutPrefix(bare, w+"_"); ok && times[kind] > 0 {
				out[n] = times[kind]
			}
		}
	}
	return out
})

// FuelTime is how many ticks the item burns in a furnace, or 0. An item takes 200 to smelt.
func (s Stack) FuelTime() int {
	if s.Empty() {
		return 0
	}
	if c := s.Custom(); c != nil {
		return c.Fuel
	}
	return fuelTimes()[s.Vanilla()]
}

// FuelResidue is what stays of a stack after one of it was burnt.
func (s Stack) FuelResidue() Stack {
	if s.Name == "minecraft:lava_bucket" {
		return Must("bucket", 1)
	}
	if s.Count--; s.Empty() {
		return Stack{}
	}
	return s
}
