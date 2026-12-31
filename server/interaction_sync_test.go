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

func TestItemUseSlotCorrections(t *testing.T) {
	for _, proto := range []int64{589, protocol.PROTOCOL_1_21_40, protocol.PROTOCOL_1_26_70} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) {
			s, c := setup(t, proto)
			defer stop(t, s)
			s.defaultWorld.Wait(func() {
				p := c.p
				w := field(p)
				var sent []packet.Packet
				On(&Context{Server: s}, Monitor, func(e *PacketSendEvent) { sent = append(sent, e.Packet) })

				p.inv.SetItem(12, item.Must("diamond", 1))
				p.inv.SetItem(20, item.Must("arrow", 3))
				p.SetHeldItem(item.Must("bow", 1))
				p.view.flush()
				untouched := c.known(pockets, 12).StackId
				checkSlots := func(action string, slots ...int64) {
					p.view.flush()
					if count[*packet.InventoryContentPacket](sent) != 0 || c.known(pockets, 12).StackId != untouched {
						t.Errorf("%s refreshed unrelated stacks", action)
					}
					want := map[int64]bool{}
					for _, n := range slots {
						want[n] = true
					}
					for _, pk := range sent {
						if x, ok := pk.(*packet.InventorySlotPacket); ok {
							if x.WindowId != types.ContainerIds_INVENTORY || !want[x.InventorySlot] {
								t.Errorf("%s sent unexpected slot %d/%d", action, x.WindowId, x.InventorySlot)
								break
							}
							if x.Item.StackId == c.known(pockets, x.InventorySlot).StackId {
								delete(want, x.InventorySlot)
							}
						}
					}
					if len(want) > 0 {
						t.Errorf("%s missing slot updates %v", action, want)
					}
				}
				sent = nil
				shoot(p, w, 20)
				checkSlots("bow", 0, 20)
				if p.inv.Item(20).Count != 2 || p.HeldItem().Damage() != 1 {
					t.Error("wrong arrow count or bow wear")
				}
				sent = nil
				shoot(p, w, 2)
				checkSlots("short draw", 0, 20)
				if p.inv.Item(20).Count != 2 {
					t.Error("short draw used an arrow")
				}
				p.offHand.SetItem(0, item.Must("arrow", 2))
				p.view.flush()
				sent = nil
				shoot(p, w, 20)
				p.view.flush()
				var offhandCount int64
				for _, pk := range sent {
					if content, ok := pk.(*packet.InventoryContentPacket); ok {
						if content.WindowId != types.ContainerIds_OFFHAND || len(content.Items) != 1 {
							t.Error("offhand shot refreshed another inventory")
							continue
						}
						offhandCount = content.Items[0].ItemStack.Count
					}
				}
				if offhandCount != 1 || p.inv.Item(20).Count != 2 || p.offHand.Item(0).Count != 1 {
					t.Error("wrong offhand ammunition")
				}
				for _, mode := range []GameMode{Survival, Creative} {
					p.mode = mode
					p.SetHeldItem(item.Must("firework_rocket", 3))
					p.view.flush()
					sent = nil
					c.click(pos(8, 63, 10), block.Up, Vec3{Y: 1})
					checkSlots("rocket", 0)
					if mode == Creative && p.HeldItem().Count != 3 || mode == Survival && p.HeldItem().Count != 2 {
						t.Error("wrong rocket count")
					}
					sent = nil
					p.gliding = true
					p.useHeld()
					p.gliding = false
					checkSlots("boost", 0)
					if mode == Creative && p.HeldItem().Count != 3 || mode == Survival && p.HeldItem().Count != 1 {
						t.Error("wrong boost count")
					}
				}
			})
		})
	}
}
