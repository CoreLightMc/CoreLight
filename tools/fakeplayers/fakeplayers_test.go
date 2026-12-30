package fakeplayers

import (
	"bytes"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"corelight/block"
	"corelight/server"
	"corelight/world"
)

type log struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *log) Write(b []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(b) }
func (l *log) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func start(t *testing.T, dir, kind, conf string) (*server.Server, *manager, *log) {
	t.Helper()
	os.MkdirAll(filepath.Join(dir, "plugin_data", "FakePlayers"), 0o755)
	os.WriteFile(filepath.Join(dir, "plugin_data", "FakePlayers", "config.yml"), []byte(defaults+"\n"), 0o644)
	if conf != "" {
		text := defaults
		for _, line := range strings.Split(conf, "\n") {
			key, _, _ := strings.Cut(line, ":")
			i := strings.Index(text, "\n"+key+":") + 1
			end := i + strings.Index(text[i:], "\n")
			text = text[:i] + line + text[end:]
		}
		os.WriteFile(filepath.Join(dir, "plugin_data", "FakePlayers", "config.yml"), []byte(text), 0o644)
	}
	os.WriteFile(filepath.Join(dir, "server.properties"), []byte("server-ip=127.0.0.1\nserver-port=0\nlevel-name=home\nmax-players=500\nlevel-type="+kind+"\n"), 0o644)
	l := &log{}
	s, err := server.Start(dir, slog.New(slog.NewTextHandler(l, nil)))
	if err != nil {
		t.Fatal(err)
	}
	m := running.Load()
	if m == nil {
		t.Fatal("the plugin isn't on:\n" + l.String())
	}
	return s, m, l
}

func stop(t *testing.T, s *server.Server, l *log) {
	t.Helper()
	s.Stop()
	<-s.Stopped()
	for _, line := range strings.Split(l.String(), "\n") {
		if strings.Contains(line, "level=ERROR") || strings.Contains(line, "level=WARN") {
			t.Error(line)
		}
	}
}

func run(s *server.Server, command string) { s.Do(func() { s.Execute(s.Console(), command) }) }

func eventually(t *testing.T, what string, within time.Duration, f func() bool) {
	t.Helper()
	for begin := time.Now(); !f(); time.Sleep(50 * time.Millisecond) {
		if time.Since(begin) > within {
			t.Fatal("this didn't happen in time: " + what)
		}
	}
}

func bots(m *manager) (out []*bot) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.order {
		if s.in {
			out = append(out, s.bot)
		}
	}
	return out
}

// Every kind must do what it's for, and the world must be as before in the end.
func TestBehaviours(t *testing.T) {
	dir := t.TempDir()
	s, m, l := start(t, dir, "flat", "join-per-second: 50\nrestore-seconds: 600\nradius: 15")
	home := s.DefaultWorld()
	area := func() map[world.BlockPos]block.ID {
		out := map[world.BlockPos]block.ID{}
		home.Wait(func() {
			for x := int32(-48); x <= 48; x++ {
				for z := int32(-48); z <= 48; z++ {
					for y := int32(-4); y < 10; y++ {
						at := world.BlockPos{X: x, Y: home.Spawn().Y + y, Z: z}
						out[at] = home.Block(at)
					}
				}
			}
		})
		return out
	}
	before := area()
	var mu sync.Mutex
	did := map[string]int{}
	note := func(what string) { mu.Lock(); did[what]++; mu.Unlock() }
	server.On(m.ctx, server.Monitor, func(e *server.BlockBreakEvent) { note("break") })
	server.On(m.ctx, server.Monitor, func(e *server.BlockPlaceEvent) { note("place") })
	server.On(m.ctx, server.Monitor, func(e *server.PlayerDamageEvent) { note("hit " + fmt.Sprint(e.Cause)) })
	server.On(m.ctx, server.Monitor, func(e *server.PlayerJumpEvent) { note("jump") })
	server.On(m.ctx, server.Monitor, func(e *server.PlayerToggleSneakEvent) { note("sneak") })
	server.On(m.ctx, server.Monitor, func(e *server.PlayerToggleSprintEvent) { note("sprint") })
	server.On(m.ctx, server.Monitor, func(e *server.PlayerChatEvent) { note("chat") })
	server.On(m.ctx, server.Monitor, func(e *server.PlayerRespawnEvent) { note("respawn") })
	for _, c := range []string{"miner", "builder", "fighter", "social", "walker"} {
		run(s, "fake add 5 "+c)
	}
	eventually(t, "joining", 20*time.Second, func() bool { return len(bots(m)) == 25 })
	eventually(t, "all behaviours", 60*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return did["break"] > 5 && did["place"] > 5 && did["hit "+fmt.Sprint(server.ByAttack)] > 5 && did["sneak"] > 2 && did["sprint"] > 5 && did["chat"] > 0
	})
	mu.Lock()
	t.Log(maps.Clone(did))
	mu.Unlock()
	run(s, "fake list")
	if m.changes.count() == 0 {
		t.Error("no blocks to put back")
	}
	run(s, "fake remove 5")
	eventually(t, "leaving", 5*time.Second, func() bool { return len(s.Players()) == 20 })
	run(s, "fake remove all")
	eventually(t, "all leaving", 5*time.Second, func() bool { return len(s.Players()) == 0 })
	s.Wait(func() { m.changes.restore(nil, true) })
	changed := 0
	for at, id := range area() {
		if before[at] != id {
			if changed++; changed < 5 {
				t.Errorf("%v was %s and is %s", at, before[at], id)
			}
		}
	}
	stop(t, s, l)
	if files, _ := os.ReadDir(filepath.Join(dir, "players")); len(files) > 0 {
		t.Errorf("%d fake players were saved", len(files))
	}
}

// Bots in a real landscape must walk like people: never through walls, and not get stuck.
func TestLandscape(t *testing.T) {
	seconds := 20
	if n, _ := strconv.Atoi(os.Getenv("FAKE_SECONDS")); n > 0 {
		seconds = n
	}
	count := 20
	if n, _ := strconv.Atoi(os.Getenv("FAKE_COUNT")); n > 0 {
		count = n
	}
	role := "player"
	if r := os.Getenv("FAKE_ROLE"); r != "" {
		role = r
	}
	s, m, l := start(t, t.TempDir(), "normal", "join-per-second: 50\nonline-minutes: [0, 0]")
	var refused int
	server.On(m.ctx, server.Monitor, func(e *server.PlayerTeleportEvent) { refused++ })
	run(s, fmt.Sprintf("fake add %d %s", count, role))
	eventually(t, "joining", 60*time.Second, func() bool { return len(bots(m)) == count })
	time.Sleep(3 * time.Second)
	walked, last, inWall, apart := map[*bot]float64{}, map[*bot]server.Vec3{}, 0, 0
	doing := map[string]int{}
	for end := time.Now().Add(time.Duration(seconds) * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		for _, b := range bots(m) {
			wait := make(chan struct{})
			if !b.p.Do(func() {
				defer close(wait)
				if !b.p.Alive() || !b.settled {
					doing["dead"]++
					return
				}
				if old, ok := last[b]; ok {
					walked[b] += flat(old, b.pos)
				}
				last[b] = b.pos
				doing[b.doing]++
				if server.Distance(b.pos, b.p.Location().Pos) > 2 {
					apart++
				}
				if b.at(blockOf(b.eye())).full {
					inWall++
				}
			}) {
				continue
			}
			<-wait
		}
	}
	lazy := 0
	total := 0.0
	for _, d := range walked {
		if total += d; d < 1 {
			lazy++
		}
	}
	t.Logf("walked %.0f blocks, %d of %d hardly at all; %v; %d times in a wall, %d times apart from the server", total, lazy, count, doing, inWall, apart)
	if lazy > count/2 || inWall > count || apart > count {
		t.Error("they don't walk like people")
	}
	s.Do(func() { l.Write([]byte(m.list())) })
	time.Sleep(300 * time.Millisecond)
	if i := strings.LastIndex(l.String(), "§a"); i >= 0 {
		t.Log(l.String()[i:])
	}
	stop(t, s, l)
}

func TestSettings(t *testing.T) {
	s, m, l := start(t, t.TempDir(), "flat", "join-per-second: 50\nmost: 3\nnames: [Alice, \"Bob 1\"]\nold-versions: 100")
	run(s, "fake add 10")
	eventually(t, "joining", 20*time.Second, func() bool { return len(bots(m)) == 3 })
	if s.Player("alice") == nil || s.Player("bob 1") == nil {
		t.Error("the names from the settings aren't used")
	}
	p := s.Player("alice")
	p.Do(func() { p.Kill() })
	eventually(t, "respawning", 15*time.Second, func() bool {
		alive := make(chan bool, 1)
		return p.Do(func() { alive <- p.Alive() }) && !<-alive
	})
	eventually(t, "respawning", 15*time.Second, func() bool {
		alive := make(chan bool, 1)
		return p.Do(func() { alive <- p.Alive() }) && <-alive
	})
	run(s, "fake do afk")
	run(s, "fake remove Alice")
	eventually(t, "leaving", 5*time.Second, func() bool { return s.Player("alice") == nil })
	// Who is due leaves and comes back.
	m.mu.Lock()
	b := m.order[0].bot
	m.order[0].leaveAt = time.Now()
	m.mu.Unlock()
	eventually(t, "a break", 5*time.Second, func() bool { return len(s.Players()) == 1 })
	m.mu.Lock()
	m.order[0].joinAt = time.Now()
	m.mu.Unlock()
	eventually(t, "coming back", 10*time.Second, func() bool { return len(s.Players()) == 2 })
	if again := bots(m); again[0] == b {
		t.Error("nobody has left")
	}
	stop(t, s, l)
}

// The speeds are those of the real game.
func TestSpeed(t *testing.T) {
	s, m, l := start(t, t.TempDir(), "flat", "")
	w := s.DefaultWorld()
	w.Wait(func() {
		at := w.SafeSpawn().Pos
		for x := int32(-32); x <= 32; x += 16 {
			w.Block(blockOf(at).Add(x, 0, 0)) // loads the chunk
		}
		for _, c := range []struct {
			what       string
			s          steer
			least, max float64
		}{{"walking", steer{x: 1}, 4.2, 4.4}, {"sprinting", steer{x: 1, sprint: true}, 5.5, 5.7}, {"sneaking", steer{x: 1, sneak: true}, 1.2, 1.4}} {
			b := newBody()
			b.pos = at
			la := land{w, m.kinds}
			for range 20 {
				b.tick(la, c.s)
			}
			from := b.pos
			for range 40 {
				b.tick(la, c.s)
			}
			if v := flat(b.pos, from) / 2; v < c.least || v > c.max || !b.onGround || b.pos.Y != at.Y {
				t.Errorf("%s: %.2f blocks a second at height %v", c.what, v, b.pos.Y-at.Y)
			}
		}
		b, top := newBody(), 0.0
		b.pos = at
		for n := range 40 {
			b.tick(land{w, m.kinds}, steer{jump: n == 5})
			top = max(top, b.pos.Y-at.Y)
		}
		if top < 1.24 || top > 1.26 || b.pos.Y != at.Y {
			t.Errorf("a jump is %v high and ends at %v", top, b.pos.Y-at.Y)
		}
	})
	stop(t, s, l)
}

// The commands put players into other worlds, and those there go on with what they do.
func TestWorlds(t *testing.T) {
	s, m, l := start(t, t.TempDir(), "flat", "join-per-second: 50")
	s.Wait(func() {
		for _, n := range []string{"b", "c"} {
			if _, err := s.CreateWorld(n, "normal", "", 5); err != nil {
				t.Error(err)
			}
		}
	})
	run(s, "fake add 4 miner b")
	run(s, "fake add 4 explorer c")
	run(s, "fake add 4 fighter")
	in := func(name string) int { return len(s.World(name).Players()) }
	eventually(t, "being in the worlds", 40*time.Second, func() bool { return in("b") == 4 && in("c") == 4 && in("home") == 4 })
	eventually(t, "digging in another world", 40*time.Second, func() bool { return m.changes.count() > 2 })
	run(s, "fake do walker")
	m.mu.Lock()
	at := s.World("c").SpawnLocation()
	for _, seat := range m.order { // like /fake come
		seat.world, seat.near = at.World, nil
		m.place(seat)
	}
	m.mu.Unlock()
	eventually(t, "coming together", 30*time.Second, func() bool { return in("c") == 12 })
	s.Do(func() { s.UnloadWorld(s.World("b"), nil) })
	eventually(t, "putting the blocks back", 10*time.Second, func() bool { return m.changes.count() == 0 })
	stop(t, s, l)
}
