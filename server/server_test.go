package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"corelight/block"
	"corelight/network"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
)

// The tests also find out whether something is used in the wrong loop.
func TestMain(m *testing.M) {
	checkLoops.Store(true)
	var once sync.Once
	strayed = func(s string) { once.Do(func() { fmt.Println(s) }) } // the first is enough to find it
	code := m.Run()
	if n := strays.Load(); n > 0 {
		fmt.Println(n, "times something was used in the wrong loop")
		code = 1
	}
	os.Exit(code)
}

func start(t *testing.T, dir string, plugins ...Plugin) *Server {
	t.Helper()
	os.WriteFile(filepath.Join(dir, "server.properties"), []byte("server-ip=127.0.0.1\nserver-port=0\nlevel-name=home\n"), 0o644)
	registered = plugins
	s, err := Start(dir, slog.New(crashes{slog.NewTextHandler(io.Discard, nil), t}))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// crashes makes a test fail when something in the server crashes, which otherwise only the log tells: also the test itself,
// as most of it runs in the loop of a world.
type crashes struct {
	slog.Handler
	t *testing.T
}

func (c crashes) Enabled(context.Context, slog.Level) bool { return true }

func (c crashes) Handle(_ context.Context, r slog.Record) error {
	if !strings.HasSuffix(r.Message, " crashed") {
		return nil
	}
	bad, text := strings.HasPrefix(r.Message, "work "), r.Message
	r.Attrs(func(a slog.Attr) bool {
		_, mistake := a.Value.Any().(runtime.Error) // the others are on purpose
		bad = bad || mistake
		text += fmt.Sprintf(" %s: %v", a.Key, a.Value)
		return true
	})
	if bad {
		c.t.Error(text)
	}
	return nil
}

func stop(t *testing.T, s *Server) {
	t.Helper()
	s.Stop()
	select {
	case <-s.Stopped():
	case <-time.After(20 * time.Second):
		t.Fatal("the server didn't stop")
	}
}

func fake(s *Server, name string) *Player {
	c := network.Nobody(protocol.CURRENT_PROTOCOL)
	c.Login = &network.Login{Name: name}
	p := newPlayer(s, c)
	p.stage = stagePacks
	return p
}

// Changes in a world must still be there after a restart.
func TestWorldSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	stone := block.Of("minecraft:stone")
	spots := []world.BlockPos{{X: 5, Y: 10, Z: -7}, {X: -200, Y: -60, Z: 300}, {X: 0, Y: 319, Z: 0}}
	s := start(t, dir)
	s.defaultWorld.Wait(func() {
		w := s.DefaultWorld()
		if b := w.Block(world.BlockPos{X: 100, Y: 3, Z: 100}); b.Name() != "minecraft:grass_block" {
			t.Errorf("the flat world has %s at the top", b)
		}
		for _, p := range spots {
			w.SetBlock(p, stone)
		}
		w.SetBlock(world.BlockPos{Y: 5000}, stone) // outside the world: nothing happens
		w.SetTime(1234)
		w.SetSpawn(world.BlockPos{X: 9, Y: 4, Z: 9})
		if _, err := s.CreateWorld("../evil", "flat", "", 1); err == nil {
			t.Error("a world outside the folder was made")
		}
	})
	stop(t, s)
	s = start(t, dir)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := s.DefaultWorld()
		for _, p := range spots {
			if w.Block(p) != stone {
				t.Errorf("block at %v is %s after the restart", p, w.Block(p))
			}
		}
		if w.Spawn() != (world.BlockPos{X: 9, Y: 4, Z: 9}) || w.Time() < 1234 {
			t.Errorf("spawn %v, time %d", w.Spawn(), w.Time())
		}
		if l := w.SafeSpawn(); l.Pos.Y != 4 {
			t.Errorf("the spawn is at height %v", l.Pos.Y)
		}
	})
}

type testEvent struct {
	Cancellable
	steps []string
}

func TestPlugins(t *testing.T) {
	var order []string
	add := func(name string, enable func(*Context) error, depend ...string) Plugin {
		return Plugin{Name: name, Depend: depend, Enable: func(c *Context) error {
			order = append(order, name)
			if enable != nil {
				return enable(c)
			}
			return nil
		}}
	}
	ticks, async := 0, make(chan int, 1)
	dir := t.TempDir()
	s := start(t, dir,
		add("Second", nil, "first"),
		add("First", func(c *Context) error {
			On(c, High, func(e *testEvent) { e.steps = append(e.steps, "high") })
			On(c, Lowest, func(e *testEvent) { e.steps = append(e.steps, "lowest"); e.Cancel() })
			OnAll(c, Monitor, func(e *testEvent) { e.steps = append(e.steps, "monitor"); panic("bug") })
			c.Every(1, func() { ticks++ })
			c.AddCommand(Command{Name: "Boom", Run: func(CommandSender, []string) error { panic("bug") }})
			Async(c, func() int { return 7 }, func(v int) { async <- v })
			var conf struct{ A int }
			if err := c.Config("a.yml", "a: 5", &conf); err != nil || conf.A != 5 {
				t.Errorf("config: %v %v", conf, err)
			}
			return nil
		}),
		add("Broken", func(c *Context) error {
			On(c, Normal, func(e *testEvent) { e.steps = append(e.steps, "broken") })
			return errors.New("no")
		}),
		add("Lonely", nil, "Missing"),
	)
	defer stop(t, s)
	if want := []string{"First", "Broken", "Second"}; !reflect.DeepEqual(order, want) {
		t.Errorf("plugins started as %v, not %v", order, want)
	}
	select {
	case v := <-async:
		if v != 7 {
			t.Error("async gave", v)
		}
	case <-time.After(5 * time.Second):
		t.Error("async never finished")
	}
	time.Sleep(300 * time.Millisecond)
	s.Wait(func() {
		if e := Call(s, &testEvent{}); !reflect.DeepEqual(e.steps, []string{"lowest", "monitor"}) || !e.Cancelled() {
			t.Errorf("the event went through %v", e.steps)
		}
		if ticks < 3 {
			t.Errorf("the task ran %d times", ticks)
		}
		s.Execute(s.Console(), "boom") // must not stop the server
	})
}

func TestCommandsAndPermissions(t *testing.T) {
	for in, want := range map[string][]string{
		`a  b c`: {"a", "b", "c"}, `tell "Big Steve" hi`: {"tell", "Big Steve", "hi"}, `a ""`: {"a", ""}, `say \"x`: {"say", `"x`}, ``: nil, `"open end`: {"open end"},
	} {
		if got := SplitArgs(in); !slices.Equal(got, want) {
			t.Errorf("%s was split into %q", in, got)
		}
	}
	s := start(t, t.TempDir())
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := fake(s, "Steve")
		check := func(name string, want bool) {
			t.Helper()
			if p.HasPermission(name) != want {
				t.Errorf("%s should be %v", name, want)
			}
		}
		check("pocketmine.command.list", true) // the old name
		check("corelight.command.list", true)
		check("pocketmine.command.stop", false)
		check("unknown.permission", false)
		p.SetPermission("shop.*", true)
		check("shop.buy.sword", true)
		p.SetPermission("shop.buy", false)
		check("shop.buy", false)
		s.SetOp("STEVE", true)
		check("pocketmine.command.stop", true)
		s.SetOp("steve", false)
		check("pocketmine.command.stop", false)
		for _, line := range []string{"stop", "op Steve", "ban x", "STOP"} {
			c := s.commands.find(SplitArgs(line)[0])
			if c.allowed(p) {
				t.Errorf("anyone may use /%s", line)
			}
		}
		if got := s.commands.forLog("login secret123"); strings.Contains(got, "secret") {
			t.Error("a password would be in the log:", got)
		}
	})
}

func TestForms(t *testing.T) {
	p := &Player{s: &Server{}}
	var got []any
	menu := &Menu{Buttons: []Button{{Text: "a"}, {Text: "b", OnClick: func(*Player) { got = append(got, "b") }}}, OnClose: func(*Player) { got = append(got, "closed") }}
	form := &CustomForm{Fields: []Field{Label{"x"}, Input{}, Toggle{}, Slider{Min: 1, Max: 5}, Dropdown{Options: []string{"p", "q"}}},
		OnSubmit: func(_ *Player, a Answers) { got = append(got, a.Text(1), a.On(2), a.Number(3), a.Choice(4)) }}
	tests := []struct {
		f    Form
		data string
		ok   bool
		want []any
	}{
		{menu, "1", true, []any{"b"}}, {menu, "null", true, []any{"closed"}}, {menu, "2", false, nil}, {menu, "-1", false, nil}, {menu, `"x"`, false, nil},
		{form, `[null,"hi",true,3,1]`, true, []any{"hi", true, 3.0, 1}},
		{form, `["hi",true,3,1]`, true, []any{"hi", true, 3.0, 1}},
		{form, `[null,"hi",true,9,1]`, false, nil}, {form, `[null,"hi",true,3,2]`, false, nil}, {form, `[null,"hi",true,3]`, false, nil},
		{form, `[null,5,true,3,1]`, false, nil}, {form, `[]`, false, nil}, {form, `{}`, false, nil}, {form, `null`, true, nil},
	}
	for _, x := range tests {
		got = nil
		if ok := x.f.answer(p, []byte(x.data)); ok != x.ok || !reflect.DeepEqual(got, x.want) {
			t.Errorf("%s: %v %v", x.data, ok, got)
		}
	}
	// A client that never answers doesn't fill the memory, and its last form still works.
	s := start(t, t.TempDir())
	defer stop(t, s)
	p = fake(s, "Silent")
	p.forms = map[int64]Form{}
	for range 5 * mostForms {
		p.sendForm(menu)
	}
	if len(p.forms) != mostForms {
		t.Errorf("%d forms are waiting", len(p.forms))
	}
	got = nil
	data := "1"
	p.formResponse(&packet.ModalFormResponsePacket{FormId: p.formID, FormData: &data})
	if len(got) != 1 || len(p.forms) != mostForms-1 {
		t.Errorf("the last form wasn't answered: %v", got)
	}
}

func TestPlayerDataAndLists(t *testing.T) {
	dir := t.TempDir()
	if _, err := loadPlayerData(dir, "../x"); err == nil {
		t.Error("a name can lead out of the folder")
	}
	s := start(t, dir)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		d, err := loadPlayerData(dir, "Steve")
		if err != nil || !d.new {
			t.Fatal(err)
		}
		d.tag.SetString("PluginThing", "keep me")
		p := fake(s, "Steve")
		p.mode, p.loc = Adventure, Location{World: s.DefaultWorld(), Pos: Vec3{X: 1.5, Y: 70, Z: -3.25}, Yaw: 90, Pitch: -10}
		d.set(p)
		if err := d.save(); err != nil {
			t.Fatal(err)
		}
		d, err = loadPlayerData(dir, "STEVE")
		if err != nil || d.new {
			t.Fatal("not saved", err)
		}
		if m, _ := d.gameMode(); m != Adventure || d.location(p.loc.World) != p.loc || d.tag.GetString("PluginThing") != "keep me" {
			t.Errorf("loaded %v %v", m, d.location(p.loc.World))
		}
		s.Execute(s.Console(), "ban Griefer too much noise")
		s.Execute(s.Console(), "whitelist add Steve")
		var l lists
		err = l.load(dir)
		if b, ok := l.banned("GRIEFER"); err != nil || !ok || b.Reason != "too much noise" || !l.whitelisted("steve") {
			t.Errorf("lists: %v %v %v", l.white, l.bans, err)
		}
	})
}

func TestPackManifest(t *testing.T) {
	in := "\ufeff{ // a comment\n\"a\": \"http://x/*y*/\", /* more\n */ \"b\": \"\\\"//\" }"
	if got := string(withoutComments([]byte(in))); got != "{ \n\"a\": \"http://x/*y*/\",  \"b\": \"\\\"//\" }" {
		t.Errorf("got %q", got)
	}
}
