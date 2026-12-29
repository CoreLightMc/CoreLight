package server

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"corelight/item"
	"corelight/network"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"github.com/google/uuid"
)

// recipeBook is all that can be made on the server. It's never changed: a new recipe makes a new book.
type recipeBook struct {
	list    []*item.Recipe
	plain   bool                      // without the special ones
	at      map[string][]*item.Recipe // by station
	packets sync.Map                  // protocol -> func() *recipeList
}

// recipeList is what a version of the client knows of the book.
type recipeList struct {
	packet packet.Packet
	shared *network.Shared
	byID   map[int64]*item.Recipe // nil for a special one, see crafting_special.go
}

func newBook(list []*item.Recipe) *recipeBook {
	b := &recipeBook{list: list, at: map[string][]*item.Recipe{}}
	for _, r := range list {
		b.at[r.Station] = append(b.at[r.Station], r)
	}
	return b
}

// gameBook has the game's own recipes. Servers without others share it.
var gameBook = sync.OnceValue(func() *recipeBook { return newBook(item.Recipes()) })

func (s *Server) recipeBook() *recipeBook {
	if b := s.book.Load(); b != nil {
		return b
	}
	return gameBook()
}

func (b *recipeBook) forProtocol(proto int64) *recipeList {
	f, ok := b.packets.Load(proto)
	if !ok {
		f, _ = b.packets.LoadOrStore(proto, sync.OnceValue(func() *recipeList { return b.build(proto) }))
	}
	return f.(func() *recipeList)()
}

// Recipes lists all recipes. They must not be changed.
func (s *Server) Recipes() []*item.Recipe { return slices.Clone(s.recipeBook().list) }

// AddRecipe lets players make something new, also those who are in the game already.
func (s *Server) AddRecipe(list ...*item.Recipe) error {
	for _, r := range list {
		if err := checkRecipe(r); err != nil {
			return err
		}
	}
	s.changeRecipes(false, func(all []*item.Recipe) []*item.Recipe { return append(all, list...) })
	return nil
}

// RemoveRecipes takes away the recipes for which f is true, also those of the game itself.
func (s *Server) RemoveRecipes(f func(*item.Recipe) bool) {
	s.changeRecipes(false, func(all []*item.Recipe) []*item.Recipe { return slices.DeleteFunc(all, f) })
}

// RemoveSpecialRecipes takes away what isn't in the list of recipes: repairing in the crafting grid, copying books, banners and maps,
// fireworks with several colours and pots with pictures.
func (s *Server) RemoveSpecialRecipes() {
	s.changeRecipes(true, func(all []*item.Recipe) []*item.Recipe { return all })
}

func (s *Server) changeRecipes(plain bool, f func([]*item.Recipe) []*item.Recipe) {
	s.bookChange.Lock()
	defer s.bookChange.Unlock()
	b := newBook(f(slices.Clone(s.recipeBook().list)))
	b.plain = s.recipeBook().plain || plain
	players := s.Players()
	for _, p := range players {
		b.forProtocol(p.Protocol()) // here, so that their worlds don't wait for it
	}
	s.book.Store(b)
	for _, p := range players {
		p.Do(p.sendRecipes)
	}
}

func checkRecipe(r *item.Recipe) error {
	switch {
	case r == nil || len((&item.Recipe{Input: r.Input}).Needs()) == 0:
		return errors.New("a recipe needs ingredients")
	case len(r.Output) == 0 || slices.ContainsFunc(r.Output, item.Stack.Empty):
		return errors.New("a recipe must make something")
	case len(r.Input) > 9 || r.Width < 0 || r.Width > 3 || r.Width > 0 && (len(r.Input)%r.Width != 0 || len(r.Input) > 3*r.Width):
		return errors.New("the recipe doesn't fit into 3x3 places")
	}
	most := 1
	switch r.Station {
	case item.CraftingTable:
		most = 9
	case item.Cartography:
		most = 2
	case item.SmithingTable:
		if len(r.Input) != 3 {
			return errors.New("a smithing table needs a template, an item and a material")
		}
		return nil
	case item.Stonecutter, item.Furnace, item.BlastFurnace, item.Smoker, item.Campfire, item.SoulCampfire:
	default:
		return fmt.Errorf("nothing is made in %q", r.Station)
	}
	if len(r.Input) > most {
		return fmt.Errorf("a %s takes only %d", r.Station, most)
	}
	return nil
}

func (p *Player) sendRecipes() {
	l := p.s.recipeBook().forProtocol(p.Protocol())
	if hasHandlers[PacketSendEvent](p.s) {
		p.Send(l.packet)
	} else {
		p.conn.SendShared(l.shared)
	}
}

func netIngredient(proto int64, n item.NetworkIngredient) *types.RecipeIngredient {
	var d types.ItemDescriptor
	switch {
	case n.Tag != "":
		d = types.NewTagItemDescriptor(n.Tag, types.TagItemDescriptor_DEFAULT_META)
	case proto >= protocol.PROTOCOL_1_26_40:
		d = types.NewStringIdMetaItemDescriptor(n.Name, int64(n.Meta))
	default:
		d = types.NewIntIdMetaItemDescriptor(int64(n.ID), int64(n.Meta))
	}
	return types.NewRecipeIngredient(d, 1)
}

// variants tells a version about the ingredients of a recipe. Mostly that's one list; see item.Version.Choices.
func variants(v *item.Version, known map[item.Ingredient][]item.NetworkIngredient, input []item.Ingredient) (out [][]item.NetworkIngredient) {
	choices := make([][]item.NetworkIngredient, len(input))
	total := 1
	for i, in := range input {
		if in.Empty() {
			choices[i] = []item.NetworkIngredient{{}}
			continue
		}
		c, ok := known[in]
		if !ok {
			c = v.Choices(in)
			known[in] = c
		}
		choices[i] = c
		total *= min(len(choices[i]), 1000)
		total = min(total, 1000)
	}
	if total == 0 {
		return nil
	}
	pick := make([]int, len(input))
	for {
		one := make([]item.NetworkIngredient, len(input))
		mixed := false
		for i, c := range choices {
			one[i] = c[pick[i]]
			for o := range i {
				mixed = mixed || input[o] == input[i] && pick[o] != pick[i]
			}
		}
		if total <= 32 || !mixed { // otherwise the same ingredient is the same item in all places
			out = append(out, one)
		}
		i := 0
		for ; i < len(pick); i++ {
			if pick[i]++; pick[i] < len(choices[i]) {
				break
			}
			pick[i] = 0
		}
		if i == len(pick) || len(out) >= 100 {
			return out
		}
	}
}

func (b *recipeBook) build(proto int64) *recipeList {
	v := item.ForProtocol(int32(proto))
	l := &recipeList{byID: map[int64]*item.Recipe{}}
	pk := packet.NewCraftingDataPacket()
	pk.CleanRecipes = true
	id := int64(0)
	name := func() string {
		if proto >= protocol.PROTOCOL_1_26_40 {
			return uuid.NewSHA1(uuid.Nil, binary.BigEndian.AppendUint64(nil, uint64(id))).String()
		}
		return string(binary.BigEndian.AppendUint32(nil, uint32(id)))
	}
	known := map[item.Ingredient][]item.NetworkIngredient{}
	always := types.NewRecipeUnlockingRequirement(types.RecipeUnlockingContext_ALWAYS_UNLOCKED, nil)
	const priority = 50
	for _, r := range b.list {
		if slices.ContainsFunc(r.Output, func(s item.Stack) bool { return !v.InMenu(s) }) {
			continue // this version doesn't have it
		}
		var output []*types.ItemStack
		for _, s := range r.Output {
			output = append(output, networkItem(proto, s))
		}
		if smelts(r.Station) && proto < protocol.PROTOCOL_1_26_20 {
			in := []item.Ingredient{r.Input[0]}
			if in[0].Tag != "" {
				in = v.Members(in[0].Tag)
			}
			for _, i := range in {
				if n, ok := v.Ingredient(i); ok {
					pk.FurnaceRecipes = append(pk.FurnaceRecipes, types.NewFurnaceRecipe(packet.CraftingDataPacket_ENTRY_FURNACE_DATA,
						int64(n.ID), new(int64(n.Meta)), output[0], r.Station))
				}
			}
			continue
		}
		for _, input := range variants(v, known, r.Input) {
			id++
			l.byID[id] = r
			var in []*types.RecipeIngredient
			for i, n := range input {
				if r.Input[i].Empty() {
					in = append(in, types.NewRecipeIngredient(nil, 0))
				} else {
					in = append(in, netIngredient(proto, n))
				}
			}
			switch {
			case r.Station == item.SmithingTable && len(output) == 0:
				pk.SmithingTrimRecipes = append(pk.SmithingTrimRecipes, types.NewSmithingTrimRecipe(name(), in[0], in[1], in[2], r.Station, id))
			case r.Station == item.SmithingTable:
				pk.SmithingTransformRecipes = append(pk.SmithingTransformRecipes, types.NewSmithingTransformRecipe(name(), in[0], in[1], in[2], output[0], r.Station, id))
			case r.KeepsData:
				pk.UserDataShapelessRecipes = append(pk.UserDataShapelessRecipes, types.NewShapelessRecipe(name(), in, output, uuid.Nil, r.Station, priority, always, id))
			case r.Width == 0:
				pk.ShapelessRecipes = append(pk.ShapelessRecipes, types.NewShapelessRecipe(name(), in, output, uuid.Nil, r.Station, priority, always, id))
			default:
				pk.ShapedRecipes = append(pk.ShapedRecipes, types.NewShapedRecipe(name(), slices.Collect(slices.Chunk(in, r.Width)), output, uuid.Nil, r.Station, priority, true, always, id))
			}
		}
	}
	if !b.plain {
		for _, s := range item.SpecialRecipes() {
			id++
			l.byID[id] = nil
			pk.MultiRecipes = append(pk.MultiRecipes, types.NewMultiRecipe(uuid.MustParse(s), id))
		}
	}
	for _, r := range item.BrewingRecipes() {
		in, ok1 := v.Ingredient(r.Input)
		with, ok2 := v.Ingredient(r.Ingredient)
		out, ok3 := v.ToNetwork(r.Output)
		switch {
		case !ok1 || !ok2 || !ok3:
		case r.Container:
			pk.PotionContainerRecipes = append(pk.PotionContainerRecipes, types.NewPotionContainerChangeRecipe(int64(in.ID), int64(with.ID), int64(out.ID)))
		default:
			pk.PotionTypeRecipes = append(pk.PotionTypeRecipes, types.NewPotionTypeRecipe(int64(in.ID), int64(in.Meta), int64(with.ID), int64(with.Meta), int64(out.ID), int64(out.Meta)))
		}
	}
	l.packet, l.shared = pk, network.Share(pk)
	return l
}

func smelts(station string) bool {
	switch station {
	case item.Furnace, item.BlastFurnace, item.Smoker, item.Campfire, item.SoulCampfire:
		return true
	}
	return false
}

// ---- armour trims

var trimMaterials = []struct{ name, color, item string }{
	{"amethyst", "§u", "amethyst_shard"}, {"copper", "§n", "copper_ingot"}, {"diamond", "§s", "diamond"}, {"emerald", "§q", "emerald"}, {"gold", "§p", "gold_ingot"},
	{"iron", "§i", "iron_ingot"}, {"lapis", "§t", "lapis_lazuli"}, {"netherite", "§j", "netherite_ingot"}, {"quartz", "§h", "quartz"}, {"redstone", "§m", "redstone"},
	{"resin", "§v", "resin_brick"},
}

func trimMaterial(s item.Stack) string {
	for _, m := range trimMaterials {
		if s.Name == "minecraft:"+m.item {
			return m.name
		}
	}
	return ""
}

func trimPattern(s item.Stack) string {
	n, ok := strings.CutSuffix(s.Vanilla(), "_armor_trim_smithing_template")
	if !ok {
		return ""
	}
	return n
}

// trims tells the client how armour can be decorated.
func trims(proto int64) packet.Packet {
	v := item.ForProtocol(int32(proto))
	var patterns []*types.TrimPattern
	for _, i := range v.Members("minecraft:trim_templates") {
		if n := trimPattern(item.Stack{Name: i.Name}); n != "" {
			patterns = append(patterns, types.NewTrimPattern(i.Name, n))
		}
	}
	var materials []*types.TrimMaterial
	for _, m := range trimMaterials {
		if _, ok := v.Ingredient(item.Any(m.item)); ok {
			materials = append(materials, types.NewTrimMaterial(m.name, m.color, "minecraft:"+m.item))
		}
	}
	return packet.TrimDataPacket_Create(patterns, materials)
}
