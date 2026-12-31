package server

import (
	"fmt"
	"testing"

	"corelight/block"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

func TestInteractionSounds(t *testing.T) {
	for _, proto := range []int64{589, protocol.PROTOCOL_1_21_40, protocol.PROTOCOL_1_26_70} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) {
			s, c := setup(t, proto)
			defer stop(t, s)
			s.defaultWorld.Wait(func() {
				p := c.p
				w := field(p)
				var sent []packet.Packet
				On(&Context{Server: s}, Monitor, func(e *PacketSendEvent) { sent = append(sent, e.Packet) })

				at := pos(8, 64, 10)
				for _, tc := range []struct{ name, on, off string }{
					{"wooden_door", types.LevelSoundEvent_DOOR_OPEN, types.LevelSoundEvent_DOOR_CLOSE},
					{"trapdoor", types.LevelSoundEvent_TRAPDOOR_OPEN, types.LevelSoundEvent_TRAPDOOR_CLOSE},
					{"fence_gate", types.LevelSoundEvent_FENCE_GATE_OPEN, types.LevelSoundEvent_FENCE_GATE_CLOSE},
					{"stone_button", types.LevelSoundEvent_BUTTON_CLICK_ON, types.LevelSoundEvent_BUTTON_CLICK_OFF},
				} {
					w.set(at, block.Of(tc.name))
					for _, sound := range []string{tc.on, tc.off} {
						sent = nil
						if sound == types.LevelSoundEvent_BUTTON_CLICK_OFF {
							w.now += 20
							w.runLater()
						} else {
							c.click(at, block.North, Vec3{})
						}
						if count[*packet.LevelSoundEventPacket](sent) != 1 {
							t.Errorf("%s: expected one sound", sound)
						}
						for _, pk := range sent {
							if ev, ok := pk.(*packet.LevelSoundEventPacket); ok && (ev.Sound != sound || ev.ExtraData != p.blockID(w.Block(at))) {
								t.Errorf("%s: got %s with data %d, want %d", sound, ev.Sound, ev.ExtraData, p.blockID(w.Block(at)))
							}
						}
					}
				}

			})
		})
	}
}
