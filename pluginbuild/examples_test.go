package pluginbuild

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"corelight/item"
	"corelight/pluginhost"
	"corelight/server"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// rustReady tells whether plugins in Rust can be built here.
func rustReady() bool {
	cargo, err := findCargo(".")
	if err != nil || testing.Short() {
		return false
	}
	rustc := filepath.Join(filepath.Dir(cargo), "rustc"+filepath.Ext(cargo))
	lib, err := exec.Command(rustc, "--print", "target-libdir", "--target", "wasm32-unknown-unknown").Output()
	if err != nil {
		return false
	}
	_, err = os.Stat(strings.TrimSpace(string(lib)))
	return err == nil
}

// The sample plugins are built from source and played with: a gem buys a kit from the other plugin.
func TestExamples(t *testing.T) {
	if alone(t) {
		return
	}
	dir := t.TempDir()
	noInternet(t)
	from, plugins := "../examples/plugins", filepath.Join(dir, "plugins")
	copyTo(t, from+"/kits", filepath.Join(plugins, "kits"), "plugin.yml", "main.go")
	rust := rustReady()
	if rust {
		copyTo(t, from+"/gems", filepath.Join(plugins, "gems"), "plugin.yml")
		copyTo(t, from+"/gems/src", filepath.Join(plugins, "gems", "src"), "lib.rs", "gem.png", "ore.png")
	} else {
		t.Log("Rust isn't installed, so only the plugin in Go is tried")
	}
	os.WriteFile(filepath.Join(dir, "server.properties"), []byte("server-ip=127.0.0.1\nserver-port=0\nlevel-name=home\nlevel-type=flat\ngamemode=0\n"), 0o644)
	out := &logText{}
	log := slog.New(slog.NewTextHandler(out, nil))
	Prepare(context.Background(), dir, log)
	pluginhost.Load(dir, log)
	s, err := server.Start(dir, log)
	if err != nil {
		t.Fatal(err, out.String())
	}
	defer func() {
		s.Stop()
		<-s.Stopped()
		if strings.Contains(out.String(), "level=ERROR") {
			t.Error("there are errors in the log")
		}
		if t.Failed() {
			t.Log(out.String())
		}
	}()
	c, p := join(t, s, "Ada")
	do := func(f func()) {
		done := make(chan struct{})
		p.Do(func() { defer close(done); f() })
		<-done
	}
	count := func(name string) (n int) {
		do(func() {
			for _, i := range p.Inventory().Items() {
				if i.Name == name {
					n += i.Count
				}
			}
		})
		return n
	}
	said := func(what string) {
		t.Helper()
		eventually(t, "being told "+what, func() bool { return strings.Contains(c.said(), what) })
	}

	do(func() { s.Execute(p, "kits reload") })
	said("You may not do that")
	do(func() { s.SetOp("Ada", true); s.Execute(p, "kits reload") })
	said("There are 2 kits now")
	do(func() { s.Execute(p, "kits nonsense") })
	said("/kits")
	if !rust {
		return
	}

	var trader *server.NPC
	eventually(t, "a trader", func() bool {
		do(func() {
			for _, e := range p.World().Entities() {
				if n, ok := e.(*server.NPC); ok {
					trader = n
				}
			}
		})
		return trader != nil
	})
	eventually(t, "seeing the trader", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.seen[trader.ID()]
	})
	trade := func(button string) {
		time.Sleep(400 * time.Millisecond) // the server takes faster clicks for one
		c.mu.Lock()
		c.answers = append(c.answers, button)
		c.mu.Unlock()
		none := &types.ItemStackWrapper{ItemStack: types.ItemStack_Null()}
		click := &types.UseItemOnEntityTransactionData{ActorRuntimeId: trader.ID(), ActionType: types.UseItemOnEntityTransactionData_ACTION_INTERACT,
			ItemInHand: none}
		if err := c.Send(&packet.InventoryTransactionPacket{TrData: click}); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		if t.Failed() {
			t.Log("the player was told: " + c.said())
		}
	}()
	trade("0")
	said("You don't have enough sapphires")
	do(func() {
		gem, ok := item.New("gems:sapphire", 5)
		if !ok {
			t.Error("there's no gem")
			return
		}
		p.Inventory().Add(gem)
	})
	trade("0")
	eventually(t, "the emeralds", func() bool { return count("minecraft:emerald") == 8 && count("gems:sapphire") == 4 })
	trade("1")
	said("You have the kit Miner")
	eventually(t, "the kit", func() bool { return count("minecraft:torch") == 32 && count("gems:sapphire") == 0 })
}
