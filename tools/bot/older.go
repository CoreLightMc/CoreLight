//go:build !latest

package main

import (
	"github.com/akmalfairuz/legacy-version/legacyver"
	"github.com/akmalfairuz/legacy-version/mapping"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

func older() []minecraft.Protocol { return legacyver.All() }

func (b *bot) blockName(id uint32) (string, bool) {
	var table mapping.Block = legacyver.LatestBlockMapping()
	if old, ok := b.proto.(*legacyver.Protocol); ok {
		table = old.BlockTranslator().BlockMapping()
	}
	s, ok := table.RuntimeIDToState(id)
	return s.Name, ok
}

func (b *bot) itemName(id int32) (string, bool) {
	return legacyver.LatestItemMapping().ItemRuntimeIDToName(id)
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
