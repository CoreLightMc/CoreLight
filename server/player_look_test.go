package server

import (
	"math/rand/v2"
	"reflect"
	"runtime"
	"testing"

	"corelight/effect"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// Whoever sees a player must always know everything about them, although only changes are sent.
func TestOnlyWhatChanged(t *testing.T) {
	s, a, b, _ := duel(t, protocol.CURRENT_PROTOCOL)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		type known map[int64]types.MetadataProperty
		knows := map[*Player]known{} // what each client has been told about a
		packets, last := 0, 0
		On(&Context{Server: s}, Monitor, func(e *PacketSendEvent) {
			switch pk := e.Packet.(type) {
			case *packet.AddPlayerPacket:
				if pk.ActorRuntimeId == a.id {
					knows[e.Player] = known{}
					for k, v := range pk.Metadata {
						knows[e.Player][k] = v
					}
				}
			case *packet.RemoveActorPacket:
				if pk.ActorUniqueId == a.id {
					delete(knows, e.Player)
				}
			case *packet.SetActorDataPacket:
				if pk.ActorRuntimeId != a.id {
					return
				}
				if e.Player == b {
					packets++
					last = len(pk.Metadata)
				}
				if knows[e.Player] == nil {
					knows[e.Player] = known{}
				}
				for k, v := range pk.Metadata {
					knows[e.Player][k] = v
				}
			}
		})
		bed := types.EntityMetadataProperties_PLAYER_BED_POSITION
		check := func(what string, by ...*Player) {
			t.Helper()
			for _, p := range by {
				if _, sees := p.seen[a]; p != a && !sees {
					continue
				}
				for k, v := range a.metadata() {
					if v, ok := v.(*types.StringMetadataProperty); ok && p == b && b.views[a.id] != (View{}) {
						if want := b.views[a.id].NameTag; k == types.EntityMetadataProperties_NAMETAG && want != knows[p][k].(*types.StringMetadataProperty).Value {
							t.Fatalf("%s: the own name for %s was lost: %v", what, a.Name(), v)
						}
						continue
					}
					if k != bed && !reflect.DeepEqual(knows[p][k], v) {
						t.Fatalf("%s: %s knows %v of property %d, but it's %v", what, p.Name(), knows[p][k], k, v)
					}
				}
			}
		}
		b.unsee(a)
		b.updateOne(a)
		if _, ok := b.seen[a]; !ok || knows[b] == nil {
			t.Fatal("the other player isn't seen")
		}
		a.sendMetadata()
		check("at first", a, b)
		packets = 0
		a.sendMetadata()
		if packets != 0 {
			t.Error("something was sent although nothing had changed")
		}
		a.sprinting = !a.sprinting
		a.sendMetadata()
		if check("running", a, b); packets != 1 || last != 2 {
			t.Errorf("%d packets, the last with %d properties, for beginning to run", packets, last)
		}

		r := rand.New(rand.NewPCG(1, 2))
		for i := range 3000 {
			switch r.IntN(12) {
			case 0:
				a.sneaking = !a.sneaking
			case 1:
				a.swimming = !a.swimming
			case 2:
				a.air = r.IntN(fullAir)
			case 3:
				a.nameTag = []string{"x", "y", ""}[r.IntN(3)]
			case 4:
				a.scoreTag = []string{"1", "2"}[r.IntN(2)]
			case 5:
				a.fire = r.IntN(2)
			case 6:
				if a.has(effect.Invisibility) {
					a.RemoveEffect(effect.Invisibility)
				} else {
					a.AddEffect(effect.Effect{Type: effect.Invisibility, Duration: 100})
				}
			case 7: // goes away and comes back, maybe while something isn't sent yet
				b.HidePlayer(a)
				a.using = !a.using
				b.ShowPlayer(a)
				check("coming back", b) // all of it, also what the others don't know yet
			case 8:
				a.using = !a.using
			case 9:
				b.ViewPlayer(a, View{NameTag: []string{"", "mine"}[r.IntN(2)]})
			default:
				a.sendMetadata()
				check("after "+string(rune('0'+i%10)), a, b)
			}
		}
	})
}

// The own client begins to glide by itself. Without an elytra it must be told that it doesn't, though nothing changes here.
func TestOwnClientIsCorrected(t *testing.T) {
	s, a, _, sent := duel(t, protocol.CURRENT_PROTOCOL)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		a.sendMetadata()
		*sent = nil
		in := packet.NewPlayerAuthInputPacket()
		in.InputFlags = types.NewBitSet(types.PlayerAuthInputFlags_NUMBER_OF_FLAGS)
		in.InputFlags.Set(types.PlayerAuthInputFlags_START_GLIDING, true)
		in.Position = Vec3{X: a.loc.Pos.X, Y: a.loc.Pos.Y + eyeHeight, Z: a.loc.Pos.Z}
		a.input(in)
		n := 0
		for _, pk := range *sent {
			if pk, ok := pk.(*packet.SetActorDataPacket); ok && pk.ActorRuntimeId == a.id {
				flags := pk.Metadata[types.EntityMetadataProperties_FLAGS].(*types.LongMetadataProperty).Value
				if n++; flags&(1<<types.EntityMetadataFlags_GLIDING) != 0 {
					t.Error("glides without an elytra")
				}
			}
		}
		if n != 1 {
			t.Errorf("%d packets, not one for the own client only", n)
		}
	})
}

// The entry of the list is prepared once for all, and again after a change.
func TestListEntry(t *testing.T) {
	s, a, _, _ := duel(t, protocol.CURRENT_PROTOCOL)
	defer stop(t, s)
	one := a.listEntry()
	if a.listEntry() != one {
		t.Error("it was prepared twice")
	}
	a.SetDisplayName("Other")
	two := a.listEntry()
	if two == one || two.Packets()[0].(*packet.PlayerListPacket).Entries[0].Username != "Other" {
		t.Error("the new name isn't in the list")
	}
	runtime.KeepAlive(one)
	runtime.KeepAlive(two)
	one, two = nil, nil
	runtime.GC()
	runtime.GC()
	if a.entry.shared.Value() != nil {
		t.Error("it stays in memory though nobody needs it")
	}
}
