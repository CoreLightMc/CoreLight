package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The file says who may do what. A single player counts more than operators and everyone, and a plugin more than the file.
func TestPermissionsFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "permissions.yml")
	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`everyone: [pocketmine.command.seed, -corelight.command.me, shop.*]
operators: [-corelight.command.stop]
players:
  Steve: [corelight.command.gamemode, -corelight.command.gamemode.other, -shop.sell]
  Helper: ["corelight.command.*", -corelight.command.op]
`)
	s := start(t, dir)
	defer stop(t, s)
	steve, helper, alex, boss := fake(s, "Steve"), fake(s, "Helper"), fake(s, "Alex"), fake(s, "Boss")
	if err := s.SetOp("boss", true); err != nil {
		t.Fatal(err)
	}
	check := func(p *Player, name string, want bool) {
		t.Helper()
		if on, why := p.permission(permissionKey(name)); on != want {
			t.Errorf("%s of %s is %v, because %s", name, p.Name(), on, why)
		}
	}
	s.defaultWorld.Wait(func() {
		check(alex, "corelight.command.seed", true)
		check(alex, "pocketmine.command.seed", true)
		check(alex, "corelight.command.me", false)
		check(boss, "corelight.command.me", true) // what is taken from everyone isn't meant for operators
		check(boss, "corelight.command.stop", false)
		check(boss, "corelight.command.op", true)
		check(alex, "shop.sell", true)
		check(steve, "shop.sell", false)
		check(steve, "corelight.command.gamemode", true)
		check(steve, "corelight.command.gamemode.other", false)
		check(alex, "corelight.command.gamemode.other", false)
		check(boss, "corelight.command.gamemode.other", true)
		check(helper, "corelight.command.kick", true)
		check(helper, "corelight.command.gamemode.other", true)
		check(helper, "corelight.command.op", false)
		check(helper, "shop.close", true)

		steve.SetPermission("corelight.command.gamemode.other", true)
		check(steve, "corelight.command.gamemode.other", true)
		steve.UnsetPermission("pocketmine.command.gamemode.other")
		check(steve, "corelight.command.gamemode.other", false)
		// Taking the command away takes its parts away too, and "*" says nothing about a part alone.
		boss.SetPermission("pocketmine.command.kill", false)
		check(boss, "corelight.command.kill.other", false)
		alex.SetPermission("*", false)
		alex.SetPermission("corelight.command.give", true)
		check(alex, "corelight.command.give.other", true)
	})
	do := func(by CommandSender, line string) error { return s.permissionCommand(by, SplitArgs(line)) }
	s.Wait(func() {
		c := s.Console()
		if err := errors.Join(do(c, "give Alex2 corelight.command.kick"), do(c, "take alex2 corelight.command.list"), do(c, "reset Steve shop.sell"), do(c, "list gamemode")); err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"", "give", "give Alex", "give Alex a..b", "give Alex a*", "dance Alex a.b", "check Nobody a.b"} {
			if do(c, bad) == nil {
				t.Errorf("/permission %s worked", bad)
			}
		}
	})
	s.defaultWorld.Wait(func() {
		if do(helper, "give Helper corelight.command.op") == nil || do(helper, "give Helper *") == nil || do(helper, "reset Helper corelight.command.op") == nil {
			t.Error("someone can get more than they have")
		}
		if err := do(helper, "give Friend corelight.command.kick"); err != nil {
			t.Error(err)
		}
		check(steve, "shop.sell", true)
		check(fake(s, "ALEX2"), "corelight.command.kick", true)
		check(fake(s, "alex2"), "corelight.command.list", false)
	})
	// What is in the file afterwards means the same, and a wrong one changes nothing.
	again := &grants{}
	if err := again.load(dir); err != nil {
		t.Fatal(err)
	}
	if on, rule, _ := again.find("steve", false, "corelight.command.gamemode.other", "corelight.command.gamemode"); on || rule == "" {
		t.Error("lost:", on, rule)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "# Who may do what") || !strings.Contains(string(b), "-corelight.command.me") {
		t.Error(string(b))
	}
	for _, bad := range []string{"everyone: [a b]", "everybody: []", "players: [x]", "everyone:\n\t- x"} {
		write(bad)
		s.Wait(func() {
			if err := do(s.Console(), "reload"); err == nil || !strings.Contains(err.Error(), "permissions.yml") {
				t.Errorf("%q: %v", bad, err)
			}
		})
	}
	s.defaultWorld.Wait(func() { check(steve, "corelight.command.gamemode", true) })
}

// Every command has its own permission, which is known, and none has a name of other software.
func TestCommandPermissions(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	all := s.Permissions()
	for _, c := range s.Commands() {
		if d, ok := all[c.Permission]; !ok || c.Permission != "corelight.command."+c.Name || d != ForOps && d != ForEveryone {
			t.Errorf("/%s has the permission %q (%v)", c.Name, c.Permission, d)
		}
	}
	s.defaultWorld.Wait(func() {
		p := fake(s, "Steve")
		for _, name := range []string{"stop", "op", "permission", "give", "gamemode", "kick", "ban", "whitelist", "world", "timings", "status", "save-off"} {
			if p.HasPermission("corelight.command." + name) {
				t.Errorf("anyone may use /%s", name)
			}
		}
	})
}
