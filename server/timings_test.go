package server

import (
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"corelight/item"
	"corelight/world"
)

func spin(d time.Duration) {
	for begin := time.Now(); time.Since(begin) < d; {
	}
}

// What runs within a part counts for itself, also after a crash.
func TestClock(t *testing.T) {
	var none *clock
	none.end(none.begin("a", "b")) // nothing happens
	none.ticked(time.Second)

	c := &clock{parts: map[part]*spent{}}
	outer := c.begin("outer", "")
	time.Sleep(20 * time.Millisecond)
	inner := c.begin("inner", "")
	time.Sleep(60 * time.Millisecond)
	c.end(inner)
	c.begin("crashed", "") // has no end
	c.end(outer)
	if o, i := c.parts[part{"outer", ""}], c.parts[part{"inner", ""}]; o.total < 15*time.Millisecond || o.total > 55*time.Millisecond || i.total < 55*time.Millisecond {
		t.Errorf("outside %v, inside %v", o.total, i.total)
	}
	if len(c.open) != 0 || c.parts[part{"crashed", ""}] == nil {
		t.Errorf("%d are still open: %v", len(c.open), c.parts)
	}
}

type timingsEvent struct{ n int }

func TestTimings(t *testing.T) {
	dir := t.TempDir()
	var ctx *Context
	s := start(t, dir, Plugin{Name: "Slow", Enable: func(c *Context) error {
		ctx = c
		On(c, Normal, func(*timingsEvent) { spin(3 * time.Millisecond) })
		c.AddCommand(Command{Name: "slowly", Run: func(CommandSender, []string) error { spin(time.Millisecond); return nil }})
		return nil
	}})
	defer stop(t, s)
	busy := worlds(t, s, 2)[1]

	type result struct{ short, file string }
	results := make(chan result, 2)
	done := func(short, file string, err error) {
		if err != nil {
			t.Error(err)
		}
		results <- result{short, file}
	}
	if err := s.takeTimings(time.Minute, done); err != nil {
		t.Fatal(err)
	}
	if s.takeTimings(time.Minute, done) == nil {
		t.Error("timings are taken twice at the same time")
	}
	busy.Wait(func() { busy.DropItem(Vec3{X: 1, Y: 10, Z: 1}, item.Must("diamond", 1), nil) })
	ctx.EveryFor(busy, 2, func() { Call(s, &timingsEvent{}) })
	AsyncFor(ctx, busy, func() (int, error) { time.Sleep(50 * time.Millisecond); return 0, nil }, func(int, error) {})
	busy.Wait(func() { busy.Block(world.BlockPos{X: 5000, Y: 1, Z: 5000}) }) // not loaded
	busy.Do(func() { busy.withColumn(world.ChunkPos{X: 300, Z: 300}, func(*column) {}) })
	s.Do(func() { s.Execute(s.Console(), "slowly") })
	time.Sleep(3 * time.Second)
	s.recording.Load().end()
	var r result
	select {
	case r = <-results:
	case <-time.After(5 * time.Second):
		t.Fatal("the timings never end")
	}
	b, err := os.ReadFile(filepath.Join(dir, r.file))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	first, second := strings.Index(text, "World w1:"), strings.Index(text, "World home:")
	if first < 0 || second < first {
		t.Fatalf("the busy world isn't the first one:\n%s", text)
	}
	mine := text[first:second]
	for _, want := range []string{"plugin Slow: event timingsEvent", "plugin Slow: task", "entities: minecraft:item", "chunks: needed at once"} {
		if !strings.Contains(mine, want) {
			t.Errorf("%q is missing", want)
		}
	}
	for _, want := range []string{"plugin Slow: command /slowly", "plugin Slow: async task", "chunks: making new ones", "Outside the loops"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing", want)
		}
	}
	// 3 ms in every second tick, and nothing else does much.
	if !regexp.MustCompile(`(?m)Part\n +[2-5]\.\d+% .*plugin Slow: event timingsEvent$`).MatchString(mine) {
		t.Errorf("the plugin's event isn't in front with about 3%%")
	}
	if !strings.Contains(r.short, "World w1:") || !strings.Contains(r.short, "Plugins:§f Slow ") {
		t.Errorf("the short report is\n%s", r.short)
	}
	if t.Failed() {
		t.Log(text)
	}

	// The loops have no clocks any more, and it can be done again.
	busy.Wait(func() {
		if busy.clock != nil || busy.recording != nil {
			t.Error("the world still has a clock")
		}
	})
	if err := s.takeTimings(100*time.Millisecond, done); err != nil {
		t.Fatal(err)
	}
	<-results
}

// To find out in which loop something runs takes longer than most of what is measured, so nobody may do it for the events of a world
// or player and for tasks.
func TestTimingsKnowTheLoop(t *testing.T) {
	var ctx *Context
	calls := 0
	s := start(t, t.TempDir(), Plugin{Name: "Quick", Enable: func(c *Context) error {
		ctx = c
		On(c, Normal, func(*timingsEvent) { calls++ })
		return nil
	}})
	defer stop(t, s)
	w := worlds(t, s, 2)[1]
	ended := make(chan struct{})
	if err := s.takeTimings(time.Minute, func(string, string, error) { close(ended) }); err != nil {
		t.Fatal(err)
	}
	w.Wait(func() {}) // the clock comes with the next work
	w.Wait(func() {
		id := w.id.Load()
		loops.Delete(id) // so that nobody can find it out
		defer loops.Store(id, &w.loop)
		emit(w, &timingsEvent{})
		ctx.guarded(w, func() { calls++ })()
		for _, name := range []string{"event timingsEvent", "task"} {
			if p := w.clock.parts[part{"plugin Quick", name}]; p == nil || p.calls != 1 {
				t.Errorf("%s: %+v", name, p)
			}
		}
	})
	if calls != 2 {
		t.Errorf("%d calls", calls)
	}
	s.recording.Load().end()
	<-ended
}

// A crash is in the log with the plugin's name, and the timings go on.
func TestCrashOfAPlugin(t *testing.T) {
	var ctx *Context
	s := start(t, t.TempDir(), Plugin{Name: "Bad", Enable: func(c *Context) error {
		ctx = c
		On(c, Normal, func(*timingsEvent) { panic("no") })
		return nil
	}})
	defer stop(t, s)
	var log strings.Builder
	w := s.DefaultWorld()
	s.Wait(func() {}) // it may still be writing to the log
	w.Wait(func() {
		s.Log = slog.New(slog.NewTextHandler(&log, nil))
		emit(w, &timingsEvent{})
		ctx.guarded(w, func() { panic("no") })()
	})
	for _, want := range []string{"event timingsEvent of plugin Bad crashed", "task of plugin Bad crashed"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("%q isn't in the log", want)
		}
	}
}

// A world that hangs doesn't keep the others' timings from being seen, and one that is closed meanwhile is in them.
func TestTimingsOfAHangingWorld(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	ws := worlds(t, s, 3)
	got := make(chan string, 1)
	if err := s.takeTimings(time.Second, func(short, _ string, _ error) { got <- short }); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	free := make(chan struct{})
	ws[1].Do(func() { <-free })
	s.Do(func() {
		if err := s.UnloadWorld(ws[2], nil); err != nil {
			t.Error(err)
		}
	})
	select {
	case short := <-got:
		if !strings.Contains(short, "Worlds that didn't answer: 1") || !strings.Contains(short, "World home:") || !strings.Contains(short, "World w2:") {
			t.Error(short)
		}
	case <-time.After(8 * time.Second):
		t.Error("nothing comes")
	}
	close(free)
}
