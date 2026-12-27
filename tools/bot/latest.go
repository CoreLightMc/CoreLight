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

// input is what the game sends 20 times a second. breaking is a block to hit, or nil.
func (b *bot) input(pos mgl32.Vec3, yaw float32, tick uint64, breaking *protocol.BlockPos) packet.Packet {
	pk := &packet.PlayerAuthInput{Position: pos, Yaw: yaw, HeadYaw: yaw, Tick: tick, InputData: protocol.NewInputFlags(packet.InputFlagCount), InputMode: packet.InputModeMouse, PlayMode: packet.PlayModeNormal}
	if breaking != nil {
		pk.InputData.Set(packet.InputFlagPerformBlockActions)
		pk.BlockActions = protocol.Option([]protocol.PlayerBlockAction{{Action: protocol.PlayerActionStartBreak, BlockPos: *breaking, Face: 1}})
	}
	return pk
}
