package server

import (
	"testing"
	"time"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// What plugins can show must be possible to send to every version, and only changes are sent.
func TestShow(t *testing.T) {
	for _, proto := range []int64{protocol.PROTOCOL_1_20_0, protocol.PROTOCOL_1_20_60, protocol.PROTOCOL_1_21_40, protocol.PROTOCOL_1_21_50, protocol.CURRENT_PROTOCOL} {
		s, a, b, sent := duel(t, proto)
		s.defaultWorld.Wait(func() {
			n := func(f func()) int {
				*sent = nil
				f()
				for _, pk := range *sent {
					pk.EncodePayload(protocol.NewWriter(), proto)
				}
				return len(*sent)
			}
			bar := BossBar{Text: "Boss", Full: 0.5, Color: BarRed}
			if n(func() { a.SendBossBar(bar) }) != 1 || n(func() { a.SendBossBar(bar) }) != 0 {
				t.Error("the bar isn't sent once")
			}
			bar.Full = 0.25
			if n(func() { a.SendBossBar(bar) }) != 1 || n(func() { bar.Color = BarBlue; a.SendBossBar(bar) }) != 2 || n(a.RemoveBossBar) != 1 || n(a.RemoveBossBar) != 0 {
				t.Error("the bar isn't changed well")
			}
			n(func() {
				a.HideHUD()
				a.ShowHUD(HUDFood)
				a.LockInput(LockCamera, LockJumping)
				a.LockInput()
				a.ShowCoordinates(true)
				a.InstantRespawn(true)
				a.World().Particle(a.Location().Pos, "minecraft:heart_particle")
				a.World().PlaySound(a.Location().Pos, "random.levelup", 1, 1)
				a.SetSidebar("Title", "a", "a")
				a.SetSidebar("")
			})
			tags := func() (out []string) {
				for _, pk := range *sent {
					if d, ok := pk.(*packet.SetActorDataPacket); ok && d.ActorRuntimeId == b.id {
						out = append(out, d.Metadata[types.EntityMetadataProperties_NAMETAG].(*types.StringMetadataProperty).Value)
					}
				}
				return
			}
			n(func() { a.ViewPlayer(b, View{NameTag: "§aFriend"}) })
			if g := tags(); len(g) != 1 || g[0] != "§aFriend" {
				t.Errorf("seen as %q", g)
			}
			n(func() { b.SetNameTag("Beatrice") })
			if g := tags(); len(g) != 3 || g[2] != "§aFriend" { // to both, and then the special one
				t.Errorf("after a change seen as %q", g)
			}
			n(func() { a.ViewPlayer(b, View{}) })
			if g := tags(); len(g) != 1 || g[0] != "Beatrice" {
				t.Errorf("seen as %q again", g)
			}
			a.mode = Survival
			a.SetHeldItem(item.Must("golden_apple", 3))
			a.SetCooldown("minecraft:golden_apple", 5)
			if a.useHeld(); a.using || a.Cooldown("minecraft:golden_apple") != 5 {
				t.Error("the cooldown doesn't hold")
			}
			pass(5, a)
			if a.useHeld(); !a.using {
				t.Error("the cooldown doesn't end")
			}
		})
		stop(t, s)
	}
}

func TestReadOnlyWorld(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w, err := s.CreateWorld("arena", "flat", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	at := world.BlockPos{X: 3, Y: 10, Z: 3}
	reload := func() {
		done := make(chan error, 1)
		if err := s.UnloadWorld(w, func(err error) { done <- err }); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if w, err = s.LoadWorld("arena"); err != nil {
			t.Fatal(err)
		}
	}
	w.Wait(func() { w.SetBlock(at, block.Of("stone")) })
	reload()
	w.SetReadOnly(true)
	w.Wait(func() {
		if w.Block(at) != block.Of("stone") {
			t.Error("the first change was lost")
		}
		w.SetBlock(at, block.Of("glass"))
		w.DropItem(Vec3{X: 3, Y: 12, Z: 3}, item.Must("stone", 1), nil)
		w.Save()
	})
	reload()
	w.Wait(func() {
		if w.Block(at) != block.Of("stone") || len(w.items()) != 0 {
			t.Error("a read-only world was saved")
		}
	})
}

// Tasks for a player run where the player is, and end when the player leaves.
func TestTasksFollow(t *testing.T) {
	var c *Context
	s := start(t, t.TempDir(), Plugin{Name: "T", Enable: func(x *Context) error { c = x; return nil }})
	defer stop(t, s)
	w := worlds(t, s, 2)[1]
	p := wanderer(t, s, "Tom")
	changes := make(chan [2]*World, 5)
	On(c, Normal, func(e *PlayerChangeWorldEvent) { changes <- [2]*World{e.From, e.To} })
	ran := make(chan *World, 100)
	task := c.EveryFor(p, 1, func() { p.mine(); ran <- p.World() })
	if got := <-ran; got != s.defaultWorld {
		t.Error("ran in", got.Name())
	}
	p.Do(func() { p.Teleport(w.SpawnLocation()) })
	if got := <-changes; got != [2]*World{s.defaultWorld, w} {
		t.Error("wrong worlds in the event")
	}
	for i := 0; <-ran != w; i++ {
		if i > 20 {
			t.Fatal("the task didn't follow")
		}
	}
	p.Do(func() { p.leave("bye") })
	<-p.hasLeft
	for i := 0; !task.done.Load(); i++ {
		if time.Sleep(20 * time.Millisecond); i > 100 {
			t.Fatal("the task goes on without the player")
		}
	}
}
