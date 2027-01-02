package server

import (
	"testing"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

func TestPlacementPrediction(t *testing.T) {
	small(t, func(proto int64, c *client, w *World, k checker, _ func(world.BlockPos, item.Stack)) {
		p := c.p
		p.SetHeldItem(item.Must("stone", 3))
		p.view.flush()
		var sent []packet.Packet
		collect(w.s, Monitor, &sent)
		id := c.known(hotbar, 0).StackId
		for i := range 3 {
			hand := types.NewItemStackWrapper(id, p.view.network(p.HeldItem()), 0)
			d := &types.UseItemTransactionData{ActionType: types.UseItemTransactionData_ACTION_CLICK_BLOCK,
				BlockPosition: netPos(pos(8, 63+int32(i), 10)), Face: int64(block.Up), ItemInHand: hand}
			if proto >= protocol.PROTOCOL_1_21_20 {
				d.ClientInteractPrediction = types.PredictedResult_SUCCESS
				p.input(&packet.PlayerAuthInputPacket{InputFlags: types.NewBitSet(128), Position: offset(p.loc.Pos),
					ItemInteractionData: &types.ItemInteractionData{TransactionData: d}})
			} else {
				window := int64(types.ContainerIds_INVENTORY)
				next := p.view.network(p.HeldItem().WithCount(2 - i))
				d.Actions = []*types.NetworkInventoryAction{{SourceType: types.NetworkInventoryAction_SOURCE_CONTAINER,
					WindowId: &window, OldItem: hand, NewItem: types.NewItemStackWrapper(id, next, 0)}}
				p.handle(&packet.InventoryTransactionPacket{TrData: d})
			}
			p.view.flush()
			k.is(pos(8, 64+int32(i), 10), "stone")
			if i == 2 {
				id = 0
			}
			if p.HeldItem().Count != 2-i || c.known(hotbar, 0).StackId != id {
				k.Error("predicted placement replaced the stack or consumed the wrong amount")
			}
		}
		if count[*packet.InventorySlotPacket](sent) != 0 || count[*packet.InventoryContentPacket](sent) != 0 {
			k.Error("resent a correctly predicted slot")
		}
		p.SetHeldItem(item.Must("stone", 3))
		p.view.flush()
		id = c.known(hotbar, 0).StackId
		sent = nil
		c.click(pos(9, 63, 10), block.Up, onTop)
		p.view.flush()
		if count[*packet.InventorySlotPacket](sent) != 1 || c.known(hotbar, 0).StackId != id || p.HeldItem().Count != 2 {
			k.Error("unpredicted count change should update the stack once without clearing it")
		}
	})
}

func TestBreakStopBeforePrediction(t *testing.T) {
	small(t, func(_ int64, c *client, w *World, k checker, _ func(world.BlockPos, item.Stack)) {
		at := pos(8, 64, 10)
		w.SetBlock(at, block.Of("stone"))
		p := c.p
		p.SetHeldItem(item.Must("iron_pickaxe", 1))
		for _, ticks := range []int{0, 8} {
			c.act(types.PlayerAction_START_BREAK, at)
			for range ticks {
				p.tickBreaking()
			}
			c.act(types.PlayerAction_STOP_BREAK, at)
			p.now++
			p.tickBreaking()
			actions := []*types.PlayerBlockAction{types.NewPlayerBlockAction(types.PlayerAction_PREDICT_DESTROY_BLOCK, netPos(at), 1)}
			p.input(&packet.PlayerAuthInputPacket{InputFlags: types.NewBitSet(128), Position: offset(p.loc.Pos), BlockActions: &actions})
			if ticks == 0 {
				k.is(at, "stone")
			}
		}
		c.act(types.PlayerAction_PREDICT_DESTROY_BLOCK, at)
		k.is(at, "air")
		if ground(w)["minecraft:cobblestone"] != 1 || p.HeldItem().Damage() != 1 {
			k.Error("expected exactly one drop and one tool use")
		}
	})
}

func TestCrossbowHeldInput(t *testing.T) {
	s, w, p, _, sent := shootingRange(t, protocol.PROTOCOL_1_26_70)
	defer stop(t, s)
	w.Wait(func() {
		p.SetHeldItem(item.Must("crossbow", 1))
		p.inv.SetItem(9, item.Must("arrow", 3))
		p.view.flush()
		*sent = nil
		click := func(trigger types.TriggerType) {
			p.handle(&packet.InventoryTransactionPacket{TrData: &types.UseItemTransactionData{
				ActionType: types.UseItemTransactionData_ACTION_CLICK_AIR, TriggerType: trigger}})
		}
		click(types.TriggerType_PLAYER_INPUT)
		for range 30 {
			w.ticks(1)
			click(types.TriggerType_SIMULATION_TICK)
		}
		if p.using || !p.HeldItem().NBT.Has("chargedItem") || p.inv.Item(9).Count != 2 || len(each[*Projectile](w)) != 0 {
			t.Error("holding use retriggered a shot or another draw")
		}
		charges := 0
		for _, pk := range *sent {
			if a, ok := pk.(*packet.ActorEventPacket); ok && a.EventId == types.ActorEvent_CHARGED_ITEM {
				charges++
			}
		}
		if charges != 1 {
			t.Errorf("got %d charge completions", charges)
		}
		click(types.TriggerType_PLAYER_INPUT)
		if len(each[*Projectile](w)) != 1 || p.HeldItem().NBT.Has("chargedItem") {
			t.Error("fresh press did not shoot once")
		}
	})
}

func TestTeleportInputBoundary(t *testing.T) {
	small(t, func(_ int64, c *client, w *World, k checker, _ func(world.BlockPos, item.Stack)) {
		p := c.p
		input := func(tick int64, at Vec3, flag int64) {
			flags := types.NewBitSet(128)
			flags.Set(flag, true)
			p.handle(&packet.PlayerAuthInputPacket{Tick: tick, Position: offset(at), InputFlags: flags})
		}
		from := p.loc.Pos
		input(40, from, types.PlayerAuthInputFlags_STOP_SPRINTING)
		var sent []packet.Packet
		collect(w.s, Monitor, &sent)
		to := p.loc
		to.Pos.X += 0.8
		p.Teleport(to)
		published := false
		for _, pk := range sent {
			switch a := pk.(type) {
			case *packet.NetworkChunkPublisherUpdatePacket:
				published = true
			case *packet.MovePlayerPacket:
				if !published || a.Tick != 40 || a.Mode != packet.MovePlayerPacket_MODE_TELEPORT || a.Position != offset(to.Pos) {
					k.Errorf("unexpected teleport %+v, published %v", a, published)
				}
			}
		}
		input(40, from, types.PlayerAuthInputFlags_START_SPRINTING)
		if p.loc.Pos != to.Pos || p.sprinting || p.awaiting == nil {
			k.Error("old input rolled back a short teleport")
		}
		input(41, to.Pos, types.PlayerAuthInputFlags_HANDLED_TELEPORT)
		input(42, from, types.PlayerAuthInputFlags_START_SPRINTING)
		if p.awaiting != nil || p.loc.Pos != from || !p.sprinting || count[*packet.MovePlayerPacket](sent) != 1 {
			k.Error("movement did not resume after teleport")
		}
	})
}

func TestEarlyDimensionAck(t *testing.T) {
	s, c := setup(t, 2259)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		var sent []packet.Packet
		collect(s, Monitor, &sent)
		p.appear()
		p.dimensionAnswer()
		p.checkArrival()
		p.dimensionAnswer() // the client replied while chunks were still in flight
		p.arriving.need = nil
		p.checkArrival()
		p.checkArrival()
		if p.arriving != nil || count[*packet.ChangeDimensionPacket](sent) != 2 || count[*packet.MovePlayerPacket](sent) != 1 {
			t.Error("early reply lost or intermediate positions sent")
		}
	})
}
