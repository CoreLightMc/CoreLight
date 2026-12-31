package server

import (
	"fmt"
	"testing"

	"corelight/block"
	"corelight/item"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

func TestBridgeUpdates(t *testing.T) {
	for _, proto := range []int64{589, protocol.PROTOCOL_1_26_70} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) {
			s, c := setup(t, proto)
			defer stop(t, s)
			s.defaultWorld.Wait(func() {
				p := c.p
				w := field(p)
				for x := int32(9); x < 16; x++ {
					w.set(pos(x, 63, 8), block.Air())
				}
				p.SetHeldItem(item.Must("stone", 8))
				var updates []*packet.UpdateBlockPacket
				ctx := &Context{Server: s}
				On(ctx, Monitor, func(e *PacketSendEvent) {
					if pk, ok := e.Packet.(*packet.UpdateBlockPacket); ok {
						updates = append(updates, pk)
					}
				})
				place := func(x int32, prediction types.PredictedResult) {
					updates = nil
					d := &types.UseItemTransactionData{ActionType: types.UseItemTransactionData_ACTION_CLICK_BLOCK, BlockPosition: netPos(pos(x, 63, 8)), Face: int64(block.East), ClickPosition: Vec3{X: 1, Y: 0.5, Z: 0.5}, ClientInteractPrediction: prediction}
					if proto < protocol.PROTOCOL_1_21_20 {
						p.handle(&packet.InventoryTransactionPacket{TrData: d})
					} else {
						p.handle(&packet.PlayerAuthInputPacket{InputFlags: types.NewBitSet(128), Position: offset(p.loc.Pos), ItemInteractionData: &types.ItemInteractionData{TransactionData: d}})
					}
				}
				for x := int32(8); x < 12; x++ {
					place(x, types.PredictedResult_SUCCESS)
					target := pos(x+1, 63, 8)
					if w.Block(target) != block.Of("stone") || len(updates) != 1 || !updates[0].BlockPosition.Equals(netPos(target)) || updates[0].BlockRuntimeId != p.blockID(block.Of("stone")) {
						t.Errorf("bridge at %v: %d updates", target, len(updates))
					}
				}
				p.view.flush()
				cancel := true
				On(ctx, Normal, func(e *BlockPlaceEvent) {
					if cancel {
						e.Cancel()
					}
				})
				place(12, types.PredictedResult_SUCCESS)
				if w.Block(pos(13, 63, 8)) != block.Air() || p.HeldItem().Count != 4 {
					t.Error("cancelled placement changed the world or inventory")
				}
				corrected := false
				for _, u := range updates {
					if u.BlockPosition.Equals(netPos(pos(13, 63, 8))) && u.BlockRuntimeId == p.blockID(block.Air()) {
						corrected = true
					}
					if u.BlockPosition.X > 13 {
						t.Error("correction overwrote the next prediction")
					}
				}
				if !corrected {
					t.Error("no correction for a rejected block")
				}
				if proto >= protocol.PROTOCOL_1_21_20 {
					if _, ok := p.view.of(p.inv).pending[p.held]; !ok {
						t.Error("missing held slot correction")
					}
					place(12, types.PredictedResult_FAILURE)
					if len(updates) != 0 {
						t.Error("repeated failed prediction sent extra updates")
					}
				}
				cancel = false
				place(12, types.PredictedResult_SUCCESS)
				if p.HeldItem().Count != 3 || w.Block(pos(13, 63, 8)) != block.Of("stone") {
					t.Error("retry after refusal was lost")
				}
				place(12, types.PredictedResult_SUCCESS)
				if p.HeldItem().Count != 3 {
					t.Error("duplicate consumed another block")
				}
				place(14, types.PredictedResult_SUCCESS)
				if w.Block(pos(15, 63, 8)) != block.Air() || p.HeldItem().Count != 3 {
					t.Error("accepted placement against missing support")
				}
			})
		})
	}
}
