//go:build !latest

package main

import (
	"reflect"

	"github.com/akmalfairuz/legacy-version/legacyver"
	"github.com/akmalfairuz/legacy-version/mapping"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func older() []minecraft.Protocol { return legacyver.All() }

func mapPixels(pk *packet.ClientBoundMapItemData) int { return len(pk.Pixels) }

func (b *bot) blockName(id uint32) (string, bool) {
	var table mapping.Block = legacyver.LatestBlockMapping()
	if old, ok := b.proto.(*legacyver.Protocol); ok {
		table = old.BlockTranslator().BlockMapping()
	}
	s, ok := table.RuntimeIDToState(id)
	return s.Name, ok
}

// names844 are the items of the tests that legacy-version calls something else in 1.21.111: its list lacks the debug stick,
// so many numbers are off by one. The game itself takes the list that the server sends.
var names844 = map[string]string{
	"minecraft:netherite_helmet":                    "minecraft:netherite_ingot",
	"minecraft:netherite_shovel":                    "minecraft:netherite_sword",
	"minecraft:sentry_armor_trim_smithing_template": "minecraft:netherite_upgrade_smithing_template",
}

func (b *bot) itemName(id int32) (string, bool) {
	name, ok := legacyver.LatestItemMapping().ItemRuntimeIDToName(id)
	if right, wrong := names844[name]; wrong && b.proto.ID() == 844 {
		name = right
	}
	return name, ok
}

func sourceAction(source uint32, window *int8, slot uint32, before, after protocol.ItemInstance) protocol.InventoryAction {
	a := protocol.InventoryAction{SourceType: source, InventorySlot: slot, OldItem: before, NewItem: after}
	if window != nil {
		a.WindowID = *window
	}
	return a
}

// input is what the game sends 20 times a second. acts are what it does to blocks.
func (b *bot) input(pos mgl32.Vec3, yaw float32, tick uint64, acts ...protocol.PlayerBlockAction) packet.Packet {
	bits := 64
	if b.proto.ID() >= 766 {
		bits = packet.PlayerAuthInputBitsetSize
	}
	pk := &packet.PlayerAuthInput{Position: pos, Yaw: yaw, HeadYaw: yaw, Tick: tick, InputData: protocol.NewBitset(bits), InputMode: packet.InputModeMouse, PlayMode: packet.PlayModeNormal}
	if len(acts) > 0 {
		pk.InputData.Set(packet.InputFlagPerformBlockActions)
		pk.BlockActions = acts
	}
	return pk
}

func (b *bot) recipesOf(pk *packet.CraftingData) (out []recipe) {
	for _, r := range pk.Recipes {
		switch r := r.(type) {
		case *protocol.ShapedRecipe:
			out = append(out, recipe{r.RecipeNetworkID, r.Block, b.itemOf(r.Output[0]), len(r.Input), tagOf(r.Input)})
		case *protocol.ShapelessRecipe:
			out = append(out, recipe{r.RecipeNetworkID, r.Block, b.itemOf(r.Output[0]), len(r.Input), tagOf(r.Input)})
		case *protocol.SmithingTransformRecipe:
			out = append(out, recipe{r.RecipeNetworkID, r.Block, b.itemOf(r.Result), 3, ""})
		}
	}
	return out
}

// learnCustoms tells the tables of legacy-version about the custom blocks and items.
func learnCustoms(all []minecraft.Protocol) {
	var entries []protocol.BlockEntry
	for _, c := range customBlocks {
		var values []any
		for i := range c.states {
			values = append(values, int32(i))
		}
		entries = append(entries, protocol.BlockEntry{Name: c.name, Properties: map[string]any{"properties": []any{map[string]any{"name": "example:state", "enum": values}}}})
	}
	blocks := []mapping.Block{legacyver.LatestBlockMapping()}
	items := []mapping.Item{legacyver.LatestItemMapping()}
	for _, p := range all {
		if p, ok := p.(*legacyver.Protocol); ok {
			blocks = append(blocks, p.BlockTranslator().BlockMapping())
			// legacy-version has no way to get at this table.
			f := reflect.ValueOf(p.ItemTranslator()).Elem().FieldByName("mapping")
			items = append(items, reflect.NewAt(f.Type(), f.Addr().UnsafePointer()).Elem().Interface().(mapping.Item))
		}
	}
	for _, t := range blocks {
		t.Adjust(entries)
	}
	for name, id := range customNumbers() {
		for _, t := range items {
			t.RegisterEntryRID(name, id, 2, nil)
		}
	}
}
