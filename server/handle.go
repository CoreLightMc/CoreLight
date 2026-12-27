package server

import (
	"strings"
	"time"

	"apex/block"
	"apex/item"
	"apex/protocol"
	"apex/world"
)

// handle deals with a packet from the player.
func (p *Player) handle(pk protocol.Packet) {
	if p.closed {
		return
	}
	if p.s.Conf.Debug && pk.PID() != protocol.PlayerAuthInputPacket_NETWORK_ID {
		p.s.Log.Debug("packet", "player", p.Name(), "name", pk.PacketName())
	}
	if hasHandlers[PacketReceiveEvent](p.s) && Call(p.s, &PacketReceiveEvent{Player: p, Packet: pk}).Cancelled() {
		return
	}
	switch pk := pk.(type) {
	case *protocol.ResourcePackClientResponsePacket:
		if p.stage == stagePacks {
			p.packResponse(pk)
		}
		return
	case *protocol.ResourcePackChunkRequestPacket:
		if p.stage == stagePacks {
			p.packWork.request(p, pk)
		}
		return
	case *protocol.RequestChunkRadiusPacket:
		if p.stage != stagePacks {
			p.setViewDistance(int(pk.Radius))
		}
		return
	case *protocol.SetLocalPlayerAsInitializedPacket:
		p.join()
		return
	}
	if !p.joined {
		return
	}
	switch pk := pk.(type) {
	case *protocol.PlayerAuthInputPacket:
		p.input(pk)
	case *protocol.TextPacket:
		if pk.Type == protocol.TextPacket_TYPE_CHAT {
			p.Chat(pk.Message)
		}
	case *protocol.CommandRequestPacket:
		p.typed(func() { p.s.Execute(p, strings.TrimPrefix(pk.Command, "/")) })
	case *protocol.ModalFormResponsePacket:
		p.formResponse(pk)
	case *protocol.InventoryTransactionPacket:
		p.inventoryTransaction(pk)
	case *protocol.MobEquipmentPacket:
		if pk.WindowId == protocol.ContainerIds_INVENTORY {
			p.clientSelects(pk.HotbarSlot)
		}
	case *protocol.InteractPacket:
		if pk.Action == protocol.InteractPacket_ACTION_OPEN_INVENTORY && pk.TargetActorRuntimeId == p.id {
			p.view.openMain()
		}
	case *protocol.ContainerClosePacket:
		p.view.clientClosed(pk.WindowId)
	case *protocol.BlockPickRequestPacket:
		if pos, ok := p.reach(pk.BlockPosition); ok {
			p.pickBlock(item.OfBlock(p.loc.World.Block(pos), 1))
		}
	case *protocol.PlayerActionPacket:
		p.blockAction(pk.Action, pk.BlockPosition, pk.Face)
	case *protocol.AnimatePacket:
		if pk.Action == protocol.AnimatePacket_ACTION_SWING_ARM {
			p.swing()
		}
	case *protocol.EmotePacket:
		p.s.send(p.Viewers(), protocol.EmotePacket_Create(p.id, pk.EmoteId, pk.EmoteLengthTicks, "", "", pk.Flags|1))
	case *protocol.ItemStackRequestPacket:
		p.stackRequests(pk.Requests)
	case *protocol.RequestAbilityPacket:
		if pk.AbilityId == protocol.RequestAbilityPacket_ABILITY_FLYING {
			if on, ok := pk.AbilityValue.(bool); ok {
				p.toggleFlight(on)
			}
		}
	}
}

func (p *Player) input(pk *protocol.PlayerAuthInputPacket) {
	if !finite(pk.Position.X, pk.Position.Y, pk.Position.Z, pk.Yaw, pk.Pitch, pk.HeadYaw) {
		p.Disconnect("Invalid movement")
		return
	}
	in := pk.InputFlags
	changed := false
	toggle := func(v *bool, start, stop int64) bool {
		on, off := in.Get(start), in.Get(stop)
		if on == off || *v == on {
			return false
		}
		*v, changed = on, true
		return true
	}
	if toggle(&p.sneaking, protocol.PlayerAuthInputFlags_START_SNEAKING, protocol.PlayerAuthInputFlags_STOP_SNEAKING) {
		Call(p.s, &PlayerToggleSneakEvent{Player: p, On: p.sneaking})
	}
	if toggle(&p.sprinting, protocol.PlayerAuthInputFlags_START_SPRINTING, protocol.PlayerAuthInputFlags_STOP_SPRINTING) {
		p.sendAttributes()
		Call(p.s, &PlayerToggleSprintEvent{Player: p, On: p.sprinting})
	}
	toggle(&p.swimming, protocol.PlayerAuthInputFlags_START_SWIMMING, protocol.PlayerAuthInputFlags_STOP_SWIMMING)
	toggle(&p.gliding, protocol.PlayerAuthInputFlags_START_GLIDING, protocol.PlayerAuthInputFlags_STOP_GLIDING)
	toggle(&p.crawling, protocol.PlayerAuthInputFlags_START_CRAWLING, protocol.PlayerAuthInputFlags_STOP_CRAWLING)
	if p.gliding && p.armor.Item(1).Name != "minecraft:elytra" {
		p.gliding = false
	}
	if changed {
		p.sendMetadata()
	}
	if in.Get(protocol.PlayerAuthInputFlags_START_FLYING) {
		p.toggleFlight(true)
	} else if in.Get(protocol.PlayerAuthInputFlags_STOP_FLYING) {
		p.toggleFlight(false)
	}
	if in.Get(protocol.PlayerAuthInputFlags_START_JUMPING) && hasHandlers[PlayerJumpEvent](p.s) {
		Call(p.s, &PlayerJumpEvent{Player: p})
	}
	if in.Get(protocol.PlayerAuthInputFlags_MISSED_SWING) {
		p.swing()
	}
	p.onGround = pk.Delta.Y <= 0 && p.loc.World.Block(blockAt(Vec3{X: p.loc.Pos.X, Y: p.loc.Pos.Y - 0.01, Z: p.loc.Pos.Z})).Height() > 0
	if p.closed {
		return
	}
	p.move(pk.Position, pk.Yaw, pk.Pitch, pk.HeadYaw)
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
		answer := p.stackRequest(pk.ItemStackRequest)
		defer func() { p.Send(protocol.ItemStackResponsePacket_Create([]*protocol.ItemStackResponse{answer()})) }()
	}
	if pk.BlockActions != nil {
		if len(*pk.BlockActions) > 100 {
			p.Disconnect("Too many block actions")
			return
		}
		for _, a := range *pk.BlockActions {
			if a != nil {
				p.blockAction(a.ActionType, a.BlockPosition, a.Face)
			}
		}
	}
}

func (p *Player) toggleFlight(on bool) {
	if on == p.flying {
		return
	}
	if !p.allowFlight && on || p.noClip && !on || Call(p.s, &PlayerToggleFlightEvent{Player: p, On: on}).Cancelled() {
		p.sendAbilities()
		return
	}
	p.flying = on
	p.sendAbilities()
}

func (p *Player) swing() {
	p.s.send(p.Viewers(), protocol.AnimatePacket_Create(p.id, protocol.AnimatePacket_ACTION_SWING_ARM, 0, nil, protocol.HandSlot_MAINHAND))
}

// reach returns the position if the player can touch the block there.
func (p *Player) reach(b *protocol.BlockPosition) (pos world.BlockPos, ok bool) {
	if b == nil || b.Y < world.MinY || b.Y >= world.MaxY || p.mode == Spectator {
		return pos, false
	}
	pos = world.BlockPos{X: int32(b.X), Y: int32(b.Y), Z: int32(b.Z)}
	limit := 7.0
	if p.mode == Creative {
		limit = 13
	}
	if _, known := p.known[pos.Chunk()]; !known {
		return pos, false
	}
	return pos, Distance(offset(p.loc.Pos), Vec3{X: float64(pos.X) + 0.5, Y: float64(pos.Y) + 0.5, Z: float64(pos.Z) + 0.5}) <= limit
}

func (p *Player) blockAction(action int64, at *protocol.BlockPosition, face int64) {
	switch action {
	case protocol.PlayerAction_START_BREAK:
		if pos, ok := p.reach(at); ok {
			w := p.loc.World
			if Call(p.s, &PlayerInteractEvent{Player: p, World: w, Pos: pos, Block: w.Block(pos), Face: int(face), Left: true}).Cancelled() {
				p.sendBlock(pos, w.Block(pos))
				return
			}
			p.breaking = &pos
			if p.mode == Creative {
				p.breakBlock(pos)
			}
		}
	case protocol.PlayerAction_CREATIVE_PLAYER_DESTROY_BLOCK, protocol.PlayerAction_PREDICT_DESTROY_BLOCK:
		if at == nil {
			return
		}
		pos, ok := p.reach(at)
		if ok && p.mode == Creative {
			p.breakBlock(pos)
			return
		}
		// Breaking in survival comes with the items. Until then the block stays.
		p.sendBlock(pos, p.loc.World.Block(pos))
	case protocol.PlayerAction_ABORT_BREAK, protocol.PlayerAction_STOP_BREAK:
		p.breaking = nil
	}
}

func (p *Player) breakBlock(pos world.BlockPos) {
	w := p.loc.World
	id := w.Block(pos)
	if id == block.Air() {
		p.sendBlock(pos, id)
		return
	}
	if Call(p.s, &BlockBreakEvent{Player: p, World: w, Pos: pos, Block: id}).Cancelled() {
		p.sendBlock(pos, id)
		return
	}
	w.SetBlock(pos, block.Air())
}

func (p *Player) useItem(d *protocol.UseItemTransactionData) {
	p.clientSelects(d.HotbarSlot)
	switch d.ActionType {
	case protocol.UseItemTransactionData_ACTION_CLICK_AIR:
		if p.mode != Spectator {
			p.useHeld()
		}
	case protocol.UseItemTransactionData_ACTION_CLICK_BLOCK:
		pos, ok := p.reach(d.BlockPosition)
		if !ok {
			return
		}
		w := p.loc.World
		Call(p.s, &PlayerInteractEvent{Player: p, World: w, Pos: pos, Block: w.Block(pos), Face: int(d.Face)})
		// The client may think that something changed.
		p.sendBlock(pos, w.Block(pos))
		if side, ok := sideOf(pos, d.Face); ok {
			p.sendBlock(side, w.Block(side))
		}
	case protocol.UseItemTransactionData_ACTION_BREAK_BLOCK:
		p.blockAction(protocol.PlayerAction_PREDICT_DESTROY_BLOCK, d.BlockPosition, d.Face)
	}
}

func sideOf(p world.BlockPos, face int64) (world.BlockPos, bool) {
	if face < 0 || face > 5 {
		return p, false
	}
	o := [6][3]int32{{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0}}[face]
	return p.Add(o[0], o[1], o[2]), true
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
			if strings.HasPrefix(m, "./") { // PocketMine's way to write a command in chat
				p.s.Execute(p, m[2:])
				continue
			}
			p.s.chat(p, m)
		}
	})
}

func (s *Server) chat(p *Player, message string) {
	to := []CommandSender{s.Console()}
	for _, o := range s.online {
		to = append(to, o)
	}
	e := Call(s, &PlayerChatEvent{Player: p, Message: message, Recipients: to,
		Format: func(p *Player, m string) string { return "<" + p.display + "> " + m }})
	if e.Cancelled() {
		return
	}
	line := e.Format(p, e.Message)
	for _, r := range e.Recipients {
		r.SendMessage(line)
	}
}
