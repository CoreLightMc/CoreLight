package server

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"weak"

	"corelight/block"
	"corelight/item"
	"corelight/world"
)

// wanderer is a player without a connection, with a name of their own.
func wanderer(t *testing.T, s *Server, name string) *Player {
	var p *Player
	s.defaultWorld.Wait(func() {
		p = ghost(s, 766, nil)
		s.mu.Lock()
		delete(s.players, "alex")
		p.login.Name = name
		s.players[strings.ToLower(name)] = p
		s.mu.Unlock()
		p.SetDisplayName(name)
		var err error
		if p.data, err = s.files.load(s.Path, name); err != nil {
			t.Error(err)
		}
	})
	return p
}

func worlds(t *testing.T, s *Server, n int) []*World {
	out := []*World{s.defaultWorld}
	for i := 1; i < n; i++ {
		w, err := s.CreateWorld(fmt.Sprint("w", i), "flat", "", 1)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, w)
	}
	return out
}

// Worlds really run at the same time: each waits here until all the others are in the same place.
func TestWorldsRunTogether(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	ws := worlds(t, s, 4)
	var all, done sync.WaitGroup
	all.Add(len(ws))
	done.Add(len(ws))
	met := make(chan struct{})
	go func() { all.Wait(); close(met) }()
	var failed atomic.Bool
	for _, w := range ws {
		w.Do(func() {
			defer done.Done()
			all.Done()
			select {
			case <-met:
			case <-time.After(5 * time.Second):
				failed.Store(true)
			}
		})
	}
	done.Wait()
	if failed.Load() {
		t.Error("the worlds wait for each other")
	}
	// A world that hangs doesn't stop the others.
	free, over := make(chan struct{}), make(chan struct{})
	ws[1].Do(func() { <-free })
	go func() { ws[2].Wait(func() {}); s.Wait(func() {}); close(over) }()
	select {
	case <-over:
	case <-time.After(5 * time.Second):
		t.Error("one world holds up the others")
	}
	close(free)
}

func TestWaitInTheWrongPlace(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := worlds(t, s, 2)[1]
	var same, other, hub any
	w.Wait(func() {
		w.Wait(func() { same = "ran" })
		func() { defer func() { other = recover() }(); s.defaultWorld.Wait(func() {}) }()
		func() { defer func() { hub = recover() }(); s.Wait(func() {}) }()
	})
	if same != "ran" || other == nil || hub == nil {
		t.Errorf("same world: %v, another world: %v, the server: %v", same, other, hub)
	}
}

// Players go from world to world all the time, while others give them work. Nothing may be lost, doubled or out of order.
func TestWandering(t *testing.T) {
	s := start(t, t.TempDir())
	ws := worlds(t, s, 4)
	const players, rounds = 12, 1500
	var ps []*Player
	for i := range players {
		p := wanderer(t, s, fmt.Sprint("Player", i))
		p.Do(func() { p.inv.Add(item.Must("diamond", 640)) })
		ps = append(ps, p)
	}
	var wg sync.WaitGroup
	next := make([]int, players)
	var arrivals atomic.Int64
	for i, p := range ps {
		wg.Go(func() {
			for n := range rounds {
				w := ws[rand.IntN(len(ws))]
				p.Do(func() {
					if next[i] != n {
						t.Errorf("work %d of %s came as number %d", n, p.Name(), next[i])
					}
					next[i]++
					// Diamonds go from hand to hand. What is taken here is given there, whatever the world.
					if n%3 == 0 {
						if o := ps[rand.IntN(players)]; p.inv.Count(item.Must("diamond", 1)) > 0 {
							p.inv.Remove(item.Must("diamond", 1))
							o.Do(func() { o.inv.Add(item.Must("diamond", 1)) })
						}
					}
					p.TeleportThen(w.SpawnLocation(), func() {
						arrivals.Add(1)
						if p.World() != w || p.loc.World != w || !slices.Contains(w.players, p) {
							t.Errorf("%s isn't in %s", p.Name(), w.Name())
						}
						w.SetBlock(world.BlockPos{X: int32(i), Y: 20, Z: int32(n % 16)}, block.Of("stone"))
					})
				})
				if n%50 == 0 {
					time.Sleep(time.Millisecond)
				}
			}
		})
	}
	wg.Wait()
	settle := func() {
		for range 5 {
			for _, p := range ps {
				ch := make(chan struct{})
				p.Do(func() { close(ch) })
				<-ch
			}
		}
	}
	settle()
	total := 0
	for i, p := range ps {
		ch := make(chan int)
		p.Do(func() { ch <- p.inv.Count(item.Must("diamond", 1)) })
		total += <-ch
		if next[i] != rounds {
			t.Errorf("%s did %d of %d", p.Name(), next[i], rounds)
		}
	}
	if total != players*640 || arrivals.Load() != players*rounds {
		t.Errorf("%d diamonds, %d arrivals", total, arrivals.Load())
	}
	seen := map[*Player]int{}
	for _, w := range ws {
		w.Wait(func() {
			for _, p := range w.players {
				seen[p]++
				for o := range p.seen {
					if !slices.Contains(w.players, o) {
						t.Errorf("%s still sees %s, who is gone", p.Name(), o.Name())
					}
				}
				for pos := range p.known {
					if _, ok := w.chunks[pos].viewers[p]; !ok {
						t.Errorf("%s doesn't watch a chunk they know", p.Name())
					}
				}
			}
			for pos, c := range w.chunks {
				for v := range c.viewers {
					if _, ok := v.known[pos]; !ok || !slices.Contains(w.players, v) {
						t.Errorf("%s still watches a chunk of %s", v.Name(), w.Name())
					}
				}
			}
		})
	}
	for _, p := range ps {
		if seen[p] != 1 {
			t.Errorf("%s is in %d worlds", p.Name(), seen[p])
		}
	}
	// Unload a world with players in it, and stop the server while they are on their way.
	gone := make(chan error, 1)
	for _, p := range ps {
		p.Do(func() { p.Teleport(ws[1].SpawnLocation()) })
	}
	settle()
	if err := s.UnloadWorld(ws[1], func(err error) { gone <- err }); err != nil {
		t.Error(err)
	}
	if err := <-gone; err != nil {
		t.Error(err)
	}
	for _, p := range ps {
		ch := make(chan *World)
		p.Do(func() { ch <- p.loc.World })
		if w := <-ch; w != s.defaultWorld {
			t.Errorf("%s was left in %s", p.Name(), w.Name())
		}
	}
	for _, p := range ps {
		for range 20 {
			p.Do(func() { p.Teleport(ws[2+rand.IntN(2)].SpawnLocation()) })
		}
	}
	stop(t, s)
	for _, p := range ps {
		if d, err := loadPlayerData(s.Path, p.Name()); err != nil || d.new || !slices.Contains([]string{"home", "w2", "w3"}, d.world()) {
			t.Errorf("%s wasn't saved: %v %v", p.Name(), err, d.world())
		}
	}
	if len(s.players) != 0 || len(s.online) != 0 {
		t.Errorf("%d players left", len(s.players))
	}
	for _, p := range ps {
		if p.Do(func() {}) {
			t.Errorf("%s still takes work", p.Name())
		}
	}
}

// A closed world and a player who has left must not stay in memory, not even with tasks that are due much later.
func TestNothingIsKept(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	ctx := testPlugin(s)
	worlds, players := []weak.Pointer[World]{}, []weak.Pointer[Player]{}
	func() { // so that the test itself has nothing afterwards
		for i := range 3 {
			var w *World
			s.Wait(func() { w, _ = s.CreateWorld(fmt.Sprint("arena", i), "flat", "", 1) })
			name := fmt.Sprint("Guest", i)
			c, _ := simulate(t, s, name, 0)
			eventually(t, "joining", func() bool { return s.Player(name) != nil })
			p := s.Player(name)
			worlds, players = append(worlds, weak.Make(w)), append(players, weak.Make(p))
			p.Do(func() { p.Teleport(w.SpawnLocation()) })
			eventually(t, "going to the world", func() bool {
				there := make(chan bool, 1)
				return p.World() == w && p.Do(func() { there <- p.arriving == nil }) && <-there
			})
			for _, at := range []Place{p, w} {
				ctx.LaterFor(at, 1_000_000, func() { t.Error("a task ran for something that is gone") })
				ctx.EveryFor(at, 1_000_000, func() { t.Error("a task ran for something that is gone") })
			}
			c.Leave()
			<-c.Done()
			<-p.hasLeft
			closed := make(chan error, 1)
			s.Wait(func() {
				if err := s.UnloadWorld(w, func(err error) { closed <- err }); err != nil {
					closed <- err
				}
			})
			if err := <-closed; err != nil {
				t.Error(err)
			}
		}
	}()
	other := ctx.Later(1_000_000, func() {})
	s.mu.Lock()
	if len(s.tasks) != 1 || s.tasks[0] != other {
		t.Errorf("%d tasks are left instead of one", len(s.tasks))
	}
	s.mu.Unlock()
	kept := func() (n int) {
		for _, w := range worlds {
			if w.Value() != nil {
				n++
			}
		}
		for _, p := range players {
			if p.Value() != nil {
				n++
			}
		}
		return n
	}
	for end := time.Now().Add(10 * time.Second); kept() > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d of %d closed worlds and players who left are still in memory", kept(), len(worlds)+len(players))
		}
		runtime.GC()
	}
}
