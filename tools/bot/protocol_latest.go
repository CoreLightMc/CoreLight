//go:build latest

package main

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// The newest versions, which legacy-version doesn't know yet. Build it with: go build -tags latest -modfile latest.mod

func older() []minecraft.Protocol { return nil }

func mapPixels(pk *packet.ClientBoundMapItemData) int {
	v, _ := pk.Pixels.Value()
	return len(v)
}

// blockName knows no names here, only whether the number can be right.
func (b *bot) blockName(id uint32) (string, bool) { return fmt.Sprint("number ", id), id < 26000 }

func (b *bot) itemName(id int32) (string, bool) {
	for _, i := range b.conn.GameData().Items {
		if int32(i.RuntimeID) == id {
			return i.Name, true
		}
	}
	return "", false
}

func sourceAction(source uint32, window *int8, slot uint32, before, after protocol.ItemInstance) protocol.InventoryAction {
	a := protocol.InventoryAction{SourceType: source, InventorySlot: slot, OldItem: before, NewItem: after}
	if window != nil {
		a.WindowID = protocol.Option(*window)
	} else {
		a.SourceFlags = protocol.Option(uint32(0))
	}
	return a
}

// input is what the game sends 20 times a second. acts are what it does to blocks.
func (b *bot) input(pos mgl32.Vec3, yaw float32, tick uint64, acts ...protocol.PlayerBlockAction) packet.Packet {
	pk := &packet.PlayerAuthInput{Position: pos, Yaw: yaw, HeadYaw: yaw, Tick: tick, InputData: protocol.NewInputFlags(packet.InputFlagCount), InputMode: packet.InputModeMouse, PlayMode: packet.PlayModeNormal}
	if len(acts) > 0 {
		pk.InputData.Set(packet.InputFlagPerformBlockActions)
		pk.BlockActions = protocol.Option(acts)
	}
	return pk
}

func (b *bot) recipesOf(pk *packet.CraftingData) (out []recipe) {
	name := func(s protocol.ItemStack) string { return b.itemOf(s) }
	for _, r := range pk.ShapedRecipes {
		out = append(out, recipe{r.RecipeNetworkID, r.Block, name(r.Output[0]), len(r.Input), tagOf(r.Input)})
	}
	for _, r := range pk.ShapelessRecipes {
		out = append(out, recipe{r.RecipeNetworkID, r.Block, name(r.Output[0]), len(r.Input), tagOf(r.Input)})
	}
	for _, r := range pk.SmithingTransformRecipes {
		out = append(out, recipe{r.RecipeNetworkID, r.Block, name(r.Result), 3, ""})
	}
	return out
}

func learnCustoms([]minecraft.Protocol) {}
