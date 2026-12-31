package server

import (
	"crypto/sha256"
	"fmt"
	"sync"

	"corelight/item"
	"corelight/network"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// How items look to the clients.

// networkNBT is an item's NBT for the client, without what it needn't or can't know: the insides of shulker boxes,
// block data and enchantments of newer versions.
func networkNBT(v *item.Version, t *nbt.Compound) *nbt.Compound {
	if t.Len() == 0 {
		return nil
	}
	inside, known := t.GetListTag("Items"), v.KnownEnchantments(t)
	if charged := t.GetCompoundTag("chargedItem"); charged != nil {
		ammo, _, err := item.Load(charged)
		if _, ok := v.ToNetwork(ammo); err != nil || !ok || !crossbowAmmo(ammo) {
			known = known.Clone()
			known.Remove("chargedItem")
		}
	}
	if inside.Len() == 0 && !t.Has("BlockEntityTag") && known == t {
		return t
	}
	c := known.Clone()
	c.Remove("BlockEntityTag")
	if inside.Len() > 0 {
		l := nbt.NewList()
		for _, v := range inside.Values {
			if in, ok := v.(*nbt.Compound); ok {
				if s, slot, err := item.Load(in); err == nil {
					name := s.CustomName()
					s.NBT = nil
					l.Append(s.WithCustomName(name).Save(slot))
				}
			}
		}
		c.SetTag("Items", l)
	}
	// The client must not put two items together that only look the same.
	hash := sha256.Sum256(nbt.Append(nil, t, nbt.LittleEndian))
	return c.SetTag("___FullNbtHash___", nbt.ByteArray(hash[:]))
}

// networkItem translates a stack for a version of the client.
func networkItem(proto int64, s item.Stack) *types.ItemStack {
	if s.Empty() {
		return types.ItemStack_Null()
	}
	v := item.ForProtocol(int32(proto))
	n, ok := v.ToNetwork(s)
	extra := types.ItemStackExtraData{Nbt: networkNBT(v, s.NBT)}
	if !ok { // the version doesn't know the item; say which it is, or different ones would go together
		c := nbt.NewCompound()
		if extra.Nbt != nil {
			c = extra.Nbt.Clone()
		}
		extra.Nbt = c.SetString("___Id___", fmt.Sprintf("%s:%d", s.Name, s.Meta))
	}
	if n.ID == v.Shield {
		extra.BlockingTick = new(int64)
	}
	w := protocol.NewWriter()
	extra.Write(w)
	return types.NewItemStack(int64(n.ID), int64(n.Meta), int64(s.Count), int64(n.Block), string(w.Bytes()))
}

// looseItem is an item in a packet where the client doesn't count its slots.
func looseItem(proto int64, s item.Stack) *types.ItemStackWrapper {
	return types.ItemStackWrapper_Legacy(networkItem(proto, s))
}

// sameNetworkItem compares what a client thinks to have with what it should have.
func sameNetworkItem(proto int64, a, b *types.ItemStack) bool {
	if a.Id != b.Id || a.Meta != b.Meta || a.Count != b.Count || a.BlockRuntimeId != b.BlockRuntimeId {
		return false
	}
	return a.RawExtraData == b.RawExtraData || a.Id != 0 && nbt.Equal(extraNBT(proto, a), extraNBT(proto, b))
}

func extraNBT(proto int64, s *types.ItemStack) (c *nbt.Compound) {
	defer func() {
		if recover() != nil { // the client sent nonsense
			c = nbt.NewCompound().SetByte("broken", 1)
		}
	}()
	d := types.ItemStackExtraData_Read(protocol.NewReader([]byte(s.RawExtraData)), s.Id == int64(item.ForProtocol(int32(proto)).Shield))
	if d.Nbt == nil {
		return nbt.NewCompound()
	}
	return d.Nbt
}

// sendFor sends packets with items: those are different for each version.
func (s *Server) sendFor(to []*Player, make func(proto int64) []packet.Packet) {
	groups := map[int64][]*Player{}
	for _, p := range to {
		groups[p.Protocol()] = append(groups[p.Protocol()], p)
	}
	for proto, ps := range groups {
		s.send(ps, make(proto)...)
	}
}

func (p *Player) heldPacket(proto int64) packet.Packet {
	return packet.MobEquipmentPacket_Create(p.id, looseItem(proto, p.HeldItem()), int64(p.held), int64(p.held), types.ContainerIds_INVENTORY)
}

func (p *Player) offHandPacket(proto int64) packet.Packet {
	return packet.MobEquipmentPacket_Create(p.id, looseItem(proto, p.offHand.Item(0)), 0, 0, types.ContainerIds_OFFHAND)
}

func (p *Player) armorPacket(proto int64) packet.Packet {
	at := func(slot int) *types.ItemStackWrapper { return looseItem(proto, p.armor.Item(slot)) }
	return packet.MobArmorEquipmentPacket_Create(p.id, at(0), at(1), at(2), at(3), looseItem(proto, item.Stack{}))
}

func (p *Player) broadcastHeld() {
	p.s.sendFor(p.Viewers(), func(proto int64) []packet.Packet { return []packet.Packet{p.heldPacket(proto)} })
}

func (p *Player) broadcastOffHand() {
	p.s.sendFor(p.Viewers(), func(proto int64) []packet.Packet { return []packet.Packet{p.offHandPacket(proto)} })
}

func (p *Player) broadcastArmor() {
	p.s.sendFor(p.Viewers(), func(proto int64) []packet.Packet { return []packet.Packet{p.armorPacket(proto)} })
}

// ---- the creative menu

type creativeMenu struct {
	packet packet.Packet
	shared *network.Shared
}

var creativeMenus sync.Map // protocol -> func() creativeMenu

// creativeFor returns the menu for a version. An item's number in it is its place in item.Creative plus one.
func creativeFor(proto int64) creativeMenu {
	f, ok := creativeMenus.Load(proto)
	if !ok {
		f, _ = creativeMenus.LoadOrStore(proto, sync.OnceValue(func() creativeMenu {
			pk := buildCreative(proto)
			return creativeMenu{pk, network.Share(pk)}
		}))
	}
	return f.(func() creativeMenu)()
}

func buildCreative(proto int64) packet.Packet {
	v := item.ForProtocol(int32(proto))
	categories := map[string]int64{"construction": packet.CreativeContentPacket_CATEGORY_CONSTRUCTION, "nature": packet.CreativeContentPacket_CATEGORY_NATURE,
		"equipment": packet.CreativeContentPacket_CATEGORY_EQUIPMENT, "items": packet.CreativeContentPacket_CATEGORY_ITEMS}
	var groups []*types.CreativeGroupEntry
	var items []*types.CreativeItemEntry
	var last item.CreativeEntry
	for i, e := range item.Creative() {
		if !v.InMenu(e.Item) {
			continue // this version doesn't have it
		}
		if len(groups) == 0 || e.Category != last.Category || e.Group != last.Group {
			name, icon := "", item.Stack{}
			if e.Group != nil {
				name, icon = e.Group.Name, e.Group.Icon
				if !v.InMenu(icon) {
					icon = e.Item
				}
				// Without this the client gets confused when the icon is an item of another group (1.21.60).
				icon = icon.WithTag("___GroupBugWorkaround___", nbt.Int(len(groups)))
			}
			groups = append(groups, types.NewCreativeGroupEntry(categories[e.Category], name, networkItem(proto, icon)))
			last = e
		}
		items = append(items, types.NewCreativeItemEntry(int64(i+1), networkItem(proto, e.Item), int64(len(groups)-1)))
	}
	return packet.CreativeContentPacket_Create(groups, items)
}

func (p *Player) sendCreative() {
	menu := creativeFor(p.Protocol())
	if hasHandlers[PacketSendEvent](p.s) {
		p.Send(menu.packet)
	} else {
		p.conn.SendShared(menu.shared)
	}
}
