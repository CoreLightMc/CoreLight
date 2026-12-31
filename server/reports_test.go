package server

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"corelight/network"
)

func TestVersionSelection(t *testing.T) {
	s := new(Server)
	if v := s.versionLines(); !strings.Contains(v, "All supported versions") || !strings.Contains(v, runtime.Version()) {
		t.Fatal(v)
	}
	s.Conf.Protocols = network.Protocols{589, 766}
	v := s.versionLines()
	if !strings.Contains(v, "Bedrock allowed: 1.20.0, 1.21.50 (protocols 589 766)") || !strings.Contains(v, "Bedrock supported: "+network.Protocols(nil).Supported()) {
		t.Fatal(v)
	}
}

func TestPlayerReportsAndAnnouncements(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	messages := make(chan string, 16)
	receive := func() string {
		select {
		case msg := <-messages:
			return msg
		case <-time.After(10 * time.Second):
			t.Fatal("missing chat packet")
			return ""
		}
	}
	viewer, _ := simulate(t, s, "Alex", 589, messages)
	defer viewer.Leave()
	if msg := receive(); msg != "§eAlex joined the game" {
		t.Fatal(msg)
	}
	p := s.Player("Alex")
	p.Do(func() {
		p.SetPermission(s.commands.find("status").Permission, true)
		for _, command := range []string{"ver", "version", "status"} {
			s.Execute(p, command)
		}
	})
	v := receive()
	if v != receive() || Clean(v) != s.versionLines() || !strings.Contains(v, "§dCoreLight") {
		t.Fatal(v)
	}
	report := receive()
	if !strings.Contains(report, "§fCurrent TPS: ") || !strings.Contains(report, "%)") || strings.Contains(report, "busy") || strings.ContainsAny(report+v, "\x1b") {
		t.Fatal(report)
	}
	other, _ := simulate(t, s, "Steve", 0)
	if msg := receive(); msg != "§eSteve joined the game" {
		t.Fatal(msg)
	}
	other.Leave()
	if msg := receive(); msg != "§eSteve left the game" {
		t.Fatal(msg)
	}
	ctx := testPlugin(s)
	On(ctx, Normal, func(e *PlayerJoinEvent) { e.Message = "§bHello " + e.Player.Name() })
	On(ctx, Normal, func(e *PlayerQuitEvent) { e.Message = "" })
	guest, _ := simulate(t, s, "Guest", 0)
	if msg := receive(); msg != "§bHello Guest" {
		t.Fatal(msg)
	}
	guest.Leave()
	eventually(t, "guest leaves", func() bool { return s.Player("Guest") == nil })
	p.Do(func() { p.SendMessage("done") })
	if msg := receive(); msg != "done" {
		t.Fatal(msg)
	}
}
