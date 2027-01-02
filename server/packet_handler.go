package server

import (
	"strings"
	"time"

	"corelight/item"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// handle deals with a packet from the player.
func (p *Player) handle(pk packet.Packet) {
	if p.closed.Load() {
		return
	}
	if p.s.Conf.Debug && pk.PID() != packet.PlayerAuthInputPacket_NETWORK_ID {
		p.s.Log.Debug("packet", "player", p.Name(), "name", pk.PacketName())
	}
	if hasHandlers[PacketReceiveEvent](p.s) && emit(p, &PacketReceiveEvent{Player: p, Packet: pk}).Cancelled() {
		return
	}
	switch pk := pk.(type) {
	case *packet.ResourcePackClientResponsePacket:
		if p.stage == stagePacks {
			p.packResponse(pk)
		}
		return
	case *packet.ResourcePackChunkRequestPacket:
		if p.stage == stagePacks {
			p.packWork.request(p, pk)
		}
		return
	case *packet.RequestChunkRadiusPacket:
		if p.stage != stagePacks {
			p.setViewDistance(int(pk.Radius))
		}
		return
	case *packet.SetLocalPlayerAsInitializedPacket:
		p.join()
		return
	}
	if !p.joined.Load() {
		return
	}
	if a, ok := pk.(*packet.PlayerActionPacket); ok && a.Action == types.PlayerAction_DIMENSION_CHANGE_ACK {
		p.dimensionAnswer()
		return
	}
	if p.dead {
		p.handleDead(pk)
		return
	}
	switch pk := pk.(type) {
	case *packet.PlayerAuthInputPacket:
		p.input(pk)
	case *packet.TextPacket:
		if pk.Type == packet.TextPacket_TYPE_CHAT {
			p.Chat(pk.Message)
		}
	case *packet.CommandRequestPacket:
		p.typed(func() { p.s.Execute(p, strings.TrimPrefix(pk.Command, "/")) })
	case *packet.ModalFormResponsePacket:
		p.formResponse(pk)
	case *packet.InventoryTransactionPacket:
		p.inventoryTransaction(pk)
	case *packet.MobEquipmentPacket:
		if pk.WindowId == types.ContainerIds_INVENTORY {
			p.clientSelects(pk.HotbarSlot)
		}
	case *packet.InteractPacket:
		if pk.Action == packet.InteractPacket_ACTION_OPEN_INVENTORY && pk.TargetActorRuntimeId == p.id {
			p.view.openMain()
		}
	case *packet.ContainerClosePacket:
		p.view.clientClosed(pk.WindowId)
	case *packet.NetworkStackLatencyPacket:
		p.clientHasSeen()
	case *packet.BlockPickRequestPacket:
		if pos, ok := p.reach(pk.BlockPosition); ok {
			w := p.loc.World
			s := item.PickBlock(w.Block(pos), 1)
			if t := w.Tile(pos); t != nil && !isShulker(s.Name) {
				s = keepTile(s, t)
			}
			p.pickBlock(s)
		}
	case *packet.BookEditPacket:
		p.editBook(pk)
	case *packet.MapInfoRequestPacket:
		p.wantsMap(pk.MapId)
	case *packet.LecternUpdatePacket:
		p.turnPage(pk)
	case *packet.BlockActorDataPacket:
		p.signText(pk)
	case *packet.PlayerActionPacket:
		p.blockAction(pk.Action, pk.BlockPosition, pk.Face)
	case *packet.AnimatePacket:
		if pk.Action == packet.AnimatePacket_ACTION_SWING_ARM {
			p.swing()
		}
	case *packet.EmotePacket:
		p.s.send(p.Viewers(), packet.EmotePacket_Create(p.id, pk.EmoteId, pk.EmoteLengthTicks, "", "", pk.Flags|1))
	case *packet.ItemStackRequestPacket:
		p.stackRequests(pk.Requests)
	case *packet.RequestAbilityPacket:
		if pk.AbilityId == packet.RequestAbilityPacket_ABILITY_FLYING {
			if on, ok := pk.AbilityValue.(bool); ok {
				p.toggleFlight(on)
			}
		}
	}
}

func (p *Player) input(pk *packet.PlayerAuthInputPacket) {
	if !finite(pk.Position.X, pk.Position.Y, pk.Position.Z, pk.Yaw, pk.Pitch, pk.HeadYaw) {
		p.Disconnect("Invalid movement")
		return
	}
	in := pk.InputFlags
	// Check the entire input before applying flags, ground state or actions.
	// In-flight input can be within a block of a short teleport. Clients
	// without a tick or an acknowledgement still confirm by position.
	if p.waitingForPosition(pk) {
		if r := pk.ItemStackRequest; r != nil {
			p.Send(packet.ItemStackResponsePacket_Create([]*types.ItemStackResponse{
				types.NewItemStackResponse(types.ItemStackResponse_RESULT_ERROR, r.RequestId, nil),
			}))
		}
		if pk.ItemInteractionData != nil {
			p.view.correctHand()
		}
		return
	}
	p.inputTick = pk.Tick
	changed := false
	toggle := func(v *bool, start, stop int64) bool {
		on, off := in.Get(start), in.Get(stop)
		if on == off || *v == on {
			return false
		}
		*v, changed = on, true
		return true
	}
	if toggle(&p.sneaking, types.PlayerAuthInputFlags_START_SNEAKING, types.PlayerAuthInputFlags_STOP_SNEAKING) {
		emit(p, &PlayerToggleSneakEvent{Player: p, On: p.sneaking})
	}
	if toggle(&p.sprinting, types.PlayerAuthInputFlags_START_SPRINTING, types.PlayerAuthInputFlags_STOP_SPRINTING) {
		p.sendAttributes()
		emit(p, &PlayerToggleSprintEvent{Player: p, On: p.sprinting})
	}
	toggle(&p.swimming, types.PlayerAuthInputFlags_START_SWIMMING, types.PlayerAuthInputFlags_STOP_SWIMMING)
	toggle(&p.gliding, types.PlayerAuthInputFlags_START_GLIDING, types.PlayerAuthInputFlags_STOP_GLIDING)
	toggle(&p.crawling, types.PlayerAuthInputFlags_START_CRAWLING, types.PlayerAuthInputFlags_STOP_CRAWLING)
	if p.gliding && p.armor.Item(1).Name != "minecraft:elytra" {
		p.gliding = false
	}
	if changed {
		p.sendMetadata()
	}
	if in.Get(types.PlayerAuthInputFlags_START_FLYING) {
		p.toggleFlight(true)
	} else if in.Get(types.PlayerAuthInputFlags_STOP_FLYING) {
		p.toggleFlight(false)
	}
	if in.Get(types.PlayerAuthInputFlags_START_JUMPING) {
		if emit(p, &PlayerJumpEvent{Player: p}); p.sprinting {
			p.exhaust(0.2, ExhaustJumping)
		} else {
			p.exhaust(0.05, ExhaustJumping)
		}
	}
	if in.Get(types.PlayerAuthInputFlags_MISSED_SWING) {
		p.swing()
	}
	p.onGround = pk.Delta.Y <= 0 && p.loc.World.carries(p.loc.Pos)
	if p.closed.Load() || p.dead {
		return
	}
	if p.move(pk.Position, pk.Yaw, pk.Pitch, pk.HeadYaw); p.closed.Load() || p.dead {
		return
	}
	if pk.ItemInteractionData != nil && pk.ItemInteractionData.TransactionData != nil {
		d := pk.ItemInteractionData.TransactionData
		if len(d.Actions) > 100 {
			p.Disconnect("Too many item changes")
			return
		}
		p.predict(d.Actions)
		p.view.request = pk.ItemInteractionData.RequestId
		p.useItem(d)
		p.view.settle()
		p.view.request = 0
	}
	if pk.ItemStackRequest != nil {
		for _, a := range pk.ItemStackRequest.Actions {
			if _, ok := a.(*types.MineBlockStackRequestAction); ok {
				p.view.mining = pk.ItemStackRequest.RequestId
				defer func() { p.view.mining = 0 }()
				break
			}
		}
		answer := p.stackRequest(pk.ItemStackRequest)
		defer func() { p.Send(packet.ItemStackResponsePacket_Create([]*types.ItemStackResponse{answer()})) }()
	}
	if pk.BlockActions != nil {
		if len(*pk.BlockActions) > 100 {
			p.Disconnect("Too many block actions")
			return
		}
		for _, a := range *pk.BlockActions {
			if a != nil && !p.dead && !p.closed.Load() {
				p.blockAction(a.ActionType, a.BlockPosition, a.Face)
			}
		}
	}
}

func (p *Player) waitingForPosition(pk *packet.PlayerAuthInputPacket) bool {
	if p.arriving != nil || p.teleportUntil != 0 {
		p.inputTick = pk.Tick
		return true
	}
	if p.awaiting == nil {
		return false
	}
	old := pk.Tick > 0 && pk.Tick <= p.inputTick && !pk.InputFlags.Get(types.PlayerAuthInputFlags_HANDLED_TELEPORT)
	return old || dist2(pk.Position, offset(*p.awaiting)) > 1
}

func (p *Player) toggleFlight(on bool) {
	if on == p.flying {
		return
	}
	if !p.allowFlight && on || p.noClip && !on || emit(p, &PlayerToggleFlightEvent{Player: p, On: on}).Cancelled() {
		p.sendAbilities()
		return
	}
	p.flying = on
	p.sendAbilities()
}

func (p *Player) swing() {
	p.s.send(p.Viewers(), packet.AnimatePacket_Create(p.id, packet.AnimatePacket_ACTION_SWING_ARM, 0, nil, types.HandSlot_MAINHAND))
}

// typed limits how fast a player can send chat messages and commands.
func (p *Player) typed(f func()) {
	now := time.Now()
	for len(p.lastChat) > 0 && now.Sub(p.lastChat[0]) > 5*time.Second {
		p.lastChat = p.lastChat[1:]
	}
	if len(p.lastChat) >= 15 {
		p.SendMessage("§cYou are typing too fast.")
		return
	}
	p.lastChat = append(p.lastChat, now)
	f()
}

// Chat says something as the player. Every line is a message of its own.
func (p *Player) Chat(message string) {
	p.typed(func() {
		for i, m := range strings.Split(Clean(message), "\n") {
			if m = strings.TrimSpace(m); m == "" || len([]rune(m)) > 512 || i > 2 {
				continue
			}
			if strings.HasPrefix(m, "./") { // also accept the legacy command prefix
				p.s.Execute(p, m[2:])
				continue
			}
			p.s.chat(p, m)
		}
	})
}

func (s *Server) chat(p *Player, message string) {
	to := []CommandSender{s.Console()}
	for _, o := range s.onlineNow() {
		to = append(to, o)
	}
	e := emit(p, &PlayerChatEvent{Player: p, Message: message, Recipients: to,
		Format: func(p *Player, m string) string { return "<" + p.DisplayName() + "> " + m }})
	if e.Cancelled() {
		return
	}
	line := e.Format(p, e.Message)
	for _, r := range e.Recipients {
		r.SendMessage(line)
	}
}
