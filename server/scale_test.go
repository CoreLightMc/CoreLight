package server

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"corelight/item"
	"corelight/network"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"github.com/google/uuid"
)

// TestScale measures how the server does under different loads. It isn't part of the normal tests, as its results depend on the
// computer. See docs/20-performance.md for how to run it with a certain number of CPUs.
//
//	SCALE=all go test ./server -run TestScale -v
func TestScale(t *testing.T) {
	want := os.Getenv("SCALE")
	if want == "" {
		t.Skip("set SCALE to all, or to the names of loads with commas between")
	}
	checkLoops.Store(false)
	defer checkLoops.Store(true)
	for _, l := range loads {
		if want == "all" || slices.Contains(strings.Split(want, ","), l.name) {
			t.Run(l.name, func(t *testing.T) { l.run(&gauge{t: t, name: l.name}) })
		}
	}
}

var loads = []struct {
	name string
	run  func(*gauge)
}{
	{"fitting", func(g *gauge) { g.worlds(8, 4000) }},       // what one CPU can still do
	{"crowded", func(g *gauge) { g.worlds(16, 24000) }},     // far too much for one CPU
	{"one-world", func(g *gauge) { g.worlds(1, 40000) }},    // no other CPU can help
	{"full-world", (*gauge).fullWorld},                      // 100 players who walk among 2000 mobs that are pushed around
	{"square-500", func(g *gauge) { g.crowd(500, 64) }},     // 500 players who all see each other
	{"city-500", func(g *gauge) { g.crowd(500, 700) }},      // 500 players in one world, spread over a town
	{"city-200", func(g *gauge) { g.crowd(200, 440) }},      // the same with 200
	{"lopsided", (*gauge).lopsided},                         // one world needs everything
	{"idle", func(g *gauge) { g.worlds(8, 0) }},             // what it costs to do nothing
	{"land-apart", func(g *gauge) { g.join(24, 90) }},       // everyone needs other new land
	{"land-together", func(g *gauge) { g.join(24, 0) }},     // everyone needs the same, in three versions
	{"async-busy", func(g *gauge) { g.asyncBusy(64) }},      // plugins that calculate all the time
	{"async-waiting", func(g *gauge) { g.asyncWait(2000) }}, // plugins that wait for a database
	{"flood", (*gauge).flood},
	{"autosave", (*gauge).autosave},
	{"mixed", (*gauge).mixed},
}

// gauge watches the ticks of worlds.
type gauge struct {
	t     *testing.T
	name  string
	s     *Server
	mu    sync.Mutex
	ticks map[*World][]time.Time
}

// probe is an entity that does nothing but note when it's its turn.
type probe struct {
	body
	g *gauge
}

func (p *probe) tick() {
	p.g.mu.Lock()
	defer p.g.mu.Unlock()
	p.g.ticks[p.w] = append(p.g.ticks[p.w], time.Now())
}
func (p *probe) save() *nbt.Compound { return nil }

func (g *gauge) start() {
	registered = nil
	g.ticks = map[*World][]time.Time{}
	g.s = start(g.t, g.t.TempDir())
	g.s.Conf.SavePlayerData = false
	if n, _ := strconv.Atoi(os.Getenv("SCALE_WORKERS")); n > 0 {
		g.s.workers.limit = n
	}
	if os.Getenv("SCALE_NOGATE") != "" {
		g.s.workers.gate = nil
	}
	if os.Getenv("SCALE_TIMINGS") != "" { // to see what taking them costs
		_ = g.s.takeTimings(time.Hour, func(string, string, error) {})
	}
}

func (g *gauge) player(w *World, i int, at Vec3, view int) *Player {
	c := network.Nobody([]int64{766, 748, 800}[i%3])
	c.Login = &network.Login{Name: fmt.Sprint("player", i)}
	return g.playerWith(w, c, at, view)
}

func (g *gauge) playerWith(w *World, c *network.Conn, at Vec3, view int) *Player {
	s, name := g.s, c.Login.Name
	p := newPlayer(s, c)
	p.loc, p.stage = Location{World: w, Pos: at}, stagePlaying
	p.joined.Store(true)
	p.home.Store(w)
	w.players = append(w.players, p)
	s.mu.Lock()
	s.players[name] = p
	s.online = append(slices.Clone(s.online), p)
	s.mu.Unlock()
	p.view.sync()
	p.setViewDistance(view)
	return p
}

// measure lets the worlds run for a time and prints how they did. report may add something.
func (g *gauge) measure(d time.Duration, ws []*World, during func() string) {
	for _, w := range ws {
		w.Wait(func() {
			w.spawn(&probe{w.newBody("probe", "", Location{World: w, Pos: Vec3{X: 1, Y: 5, Z: 1}}, 1, 1, 0, 0), g})
		})
	}
	runtime.GC()
	time.Sleep(300 * time.Millisecond)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	g.mu.Lock()
	g.ticks = map[*World][]time.Time{}
	g.mu.Unlock()
	begin, cpu := time.Now(), cpuTime()
	more := ""
	if during != nil {
		more = during()
	}
	time.Sleep(d - time.Since(begin))
	took, cpu := time.Since(begin), cpuTime()-cpu
	runtime.ReadMemStats(&after)
	g.mu.Lock()
	ticks := g.ticks
	g.ticks = map[*World][]time.Time{}
	g.mu.Unlock()
	worst, sum := 100.0, 0.0
	var gaps []time.Duration
	for _, w := range ws {
		l := ticks[w]
		tps := float64(len(l)) / took.Seconds()
		worst, sum = min(worst, tps), sum+tps
		last := begin
		for _, at := range append(l, begin.Add(took)) {
			gaps = append(gaps, at.Sub(last))
			last = at
		}
	}
	slices.Sort(gaps)
	at := func(q float64) float64 { return float64(gaps[int(q*float64(len(gaps)-1))].Microseconds()) / 1000 }
	fmt.Printf("SCALE %-14s cpus=%d worst=%.1f avg=%.1f p50=%.1f p99=%.1f max=%.1f cpu=%.2f alloc=%d %s\n", g.name, runtime.GOMAXPROCS(0), worst, sum/float64(len(ws)),
		at(.5), at(.99), at(1), cpu.Seconds()/took.Seconds(), (after.TotalAlloc-before.TotalAlloc)>>20, more)
	stop(g.t, g.s)
}

func (g *gauge) mobs(w *World, n int) {
	w.Wait(func() {
		for i := range n {
			w.SpawnMob("minecraft:squid", Location{World: w, Pos: Vec3{X: float64(i%48) - 16, Y: 6, Z: float64(i/48%48) - 16}})
		}
	})
}

func (g *gauge) worlds(n, mobs int) {
	g.start()
	ws := worlds(g.t, g.s, n)
	for i, w := range ws {
		w.Wait(func() { g.player(w, i, Vec3{X: 8, Y: 5, Z: 8}, 4) })
		g.mobs(w, mobs)
	}
	time.Sleep(time.Second)
	g.measure(5*time.Second, ws, nil)
}

// lopsided is one world that is far too full and seven that aren't.
func (g *gauge) lopsided() {
	g.start()
	ws := worlds(g.t, g.s, 8)
	for i, w := range ws {
		w.Wait(func() { g.player(w, i, Vec3{X: 8, Y: 5, Z: 8}, 4) })
		if i == 0 {
			g.mobs(w, 400000)
		} else {
			g.mobs(w, 1000)
		}
	}
	time.Sleep(time.Second)
	full := ws[0]
	g.measure(5*time.Second, ws[1:], func() string {
		time.Sleep(4900 * time.Millisecond)
		tps, _ := full.TPS()
		return fmt.Sprintf("full=%.1f", tps)
	})
}

// fullWorld is what one world can be on a good day: players who walk all the time and mobs that never come to rest.
func (g *gauge) fullWorld() {
	g.start()
	w := worlds(g.t, g.s, 2)[1]
	var ps []*Player
	w.Wait(func() {
		for i := range 100 {
			ps = append(ps, g.player(w, i, Vec3{X: float64(i%10) * 8, Y: 4, Z: float64(i/10) * 8}, 6))
		}
	})
	g.mobs(w, 2000)
	time.Sleep(2 * time.Second)
	var over atomic.Bool
	go func() { // what the clients send
		for n := 0; !over.Load(); n++ {
			turn := float64(n) / 20
			for i, p := range ps {
				at := Vec3{X: float64(i%10)*8 + 4*math.Cos(turn), Y: 4 + eyeHeight, Z: float64(i/10)*8 + 4*math.Sin(turn)}
				p.Do(func() {
					p.handle(&packet.PlayerAuthInputPacket{Position: at, Yaw: float64(n % 360), InputFlags: types.NewBitSet(128)})
				})
			}
			time.Sleep(tickTime)
		}
	}()
	push := func() {
		for _, e := range w.entities {
			if m, ok := e.(*Mob); ok && m.motion.X == 0 {
				m.SetMotion(Vec3{X: rand.Float64() - 0.5, Y: 0.3, Z: rand.Float64() - 0.5})
			}
		}
	}
	g.plugin().EveryFor(w, 5, push)
	g.measure(5*time.Second, []*World{w}, func() string {
		time.Sleep(4900 * time.Millisecond)
		st := w.Stats()
		return fmt.Sprintf("tick=%.2f ticks=%.0f%% load=%.0f%%", float64(st.Tick.Microseconds())/1000, st.TickLoad*100, st.Load*100)
	})
	over.Store(true)
}

// crowd is many players in one world who walk, look around and sometimes swing their arm, on a square with a side of so many blocks.
// The server does all it does for real players, but what it would send is only counted.
func (g *gauge) crowd(n int, side float64) {
	g.start()
	w := worlds(g.t, g.s, 2)[1]
	var ps []*Player
	var lines []*network.Traffic
	row := int(math.Ceil(math.Sqrt(float64(n))))
	step := side / float64(row)
	place := func(i int) (x, z float64) { return float64(i%row) * step, float64(i/row) * step }
	for i := range n {
		w.Wait(func() {
			c, t := network.Drain([]int64{766, 800, 975}[i%3], g.s.compression())
			c.Login = &network.Login{Name: fmt.Sprint("player", i), UUID: uuid.New(), Skin: &types.SkinData{}}
			x, z := place(i)
			ps, lines = append(ps, g.playerWith(w, c, Vec3{X: x, Y: 4, Z: z}, 8)), append(lines, t)
		})
	}
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		left := 0
		w.Wait(func() {
			for _, p := range ps {
				left += len(p.wanted) + len(p.loading)
			}
		})
		if left == 0 {
			break
		}
	}
	w.Wait(func() {
		for _, p := range ps {
			p.updateSeen()
		}
	})
	time.Sleep(time.Second)
	var over atomic.Bool
	const senders = 8 // so that the packets don't come all at once
	for part := range senders {
		go func() {
			time.Sleep(tickTime * time.Duration(part) / senders)
			for next, k := time.Now(), 0; !over.Load(); k++ {
				for i := part; i < n; i += senders {
					p, turn := ps[i], float64(k+i*7)/20
					x, z := place(i)
					at := Vec3{X: x + 4*math.Cos(turn), Y: 4 + eyeHeight, Z: z + 4*math.Sin(turn)}
					in := types.NewBitSet(128)
					if (k+i)%40 == 0 {
						in.Set(types.PlayerAuthInputFlags_MISSED_SWING, true)
					}
					p.Do(func() {
						p.handle(&packet.PlayerAuthInputPacket{Position: at, Yaw: math.Mod(turn*57, 360), HeadYaw: math.Mod(turn*57, 360), InputFlags: in})
					})
				}
				next = next.Add(tickTime)
				time.Sleep(time.Until(next))
			}
		}()
	}
	time.Sleep(time.Second)
	sent := func() (b int64) {
		for _, t := range lines {
			b += t.Bytes.Load()
		}
		return b
	}
	if f := os.Getenv("SCALE_PROFILE"); f != "" {
		o, _ := os.Create(f)
		pprof.StartCPUProfile(o)
		defer pprof.StopCPUProfile()
	}
	g.measure(5*time.Second, []*World{w}, func() string {
		before := sent()
		time.Sleep(4900 * time.Millisecond)
		st, seen, bad := w.Stats(), 0, int64(0)
		w.Wait(func() {
			for _, p := range ps {
				seen += len(p.seen)
			}
		})
		for _, t := range lines {
			bad += t.Failed.Load()
		}
		over.Store(true)
		return fmt.Sprintf("tick=%.2f ticks=%.0f%% load=%.0f%% seen=%d kB/s=%.0f failed=%d", float64(st.Tick.Microseconds())/1000, st.TickLoad*100, st.Load*100, seen/n,
			float64(sent()-before)/4.9/float64(n)/1000, bad)
	})
}

func (g *gauge) land() *World {
	w, err := g.s.CreateWorld("land", "normal", "", 7)
	if err != nil {
		g.t.Fatal(err)
	}
	return w
}

// arrive puts players into a world and waits until they have all chunks.
func (g *gauge) arrive(w *World, n int, apart float64, limit time.Duration) string {
	begin := time.Now()
	var ps []*Player
	w.Wait(func() {
		for i := range n {
			ps = append(ps, g.player(w, 100+i, Vec3{X: float64(i) * apart, Y: 90, Z: 8}, 8))
		}
	})
	for {
		left := 0
		w.Wait(func() {
			for _, p := range ps {
				left += len(p.wanted) + len(p.loading)
			}
		})
		if d := time.Since(begin); left == 0 || d > limit {
			return fmt.Sprintf("land=%.2f missing=%d", d.Seconds(), left)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (g *gauge) join(n int, apart float64) {
	g.start()
	w, other := g.land(), worlds(g.t, g.s, 2)[1]
	g.measure(7*time.Second, []*World{w, other}, func() string { return g.arrive(w, n, apart, 6500*time.Millisecond) })
}

func (g *gauge) plugin() *Context {
	c := &Context{Server: g.s, Log: g.s.Log}
	c.enabled.Store(true)
	return c
}

var scaleSink atomic.Uint64

func calculate(rounds int) {
	x := 1.0
	for range rounds {
		x = x*1.0000001 + 1
	}
	scaleSink.Store(uint64(x))
}

func (g *gauge) busy(n int) (stop func() int64) {
	var over atomic.Bool
	var done atomic.Int64
	c := g.plugin()
	for range n {
		Async(c, func() int {
			for !over.Load() {
				calculate(3_000_000)
				done.Add(1)
			}
			return 0
		}, nil)
	}
	return func() int64 { over.Store(true); return done.Load() }
}

func (g *gauge) asyncBusy(n int) {
	g.start()
	end := func() int64 { return 0 }
	g.measure(5*time.Second, worlds(g.t, g.s, 2), func() string {
		end = g.busy(n)
		time.Sleep(4900 * time.Millisecond)
		return fmt.Sprintf("pieces=%d", end())
	})
}

func (g *gauge) asyncWait(n int) {
	g.start()
	c := g.plugin()
	g.measure(3*time.Second, worlds(g.t, g.s, 2), func() string {
		var all sync.WaitGroup
		begin := time.Now()
		for range n {
			all.Add(1)
			Async(c, func() int { time.Sleep(20 * time.Millisecond); all.Done(); return 0 }, nil)
		}
		all.Wait()
		return fmt.Sprintf("answers=%.3f", time.Since(begin).Seconds())
	})
}

// flood is work that isn't part of a tick.
func (g *gauge) flood() {
	g.start()
	w := worlds(g.t, g.s, 2)[1]
	g.measure(5*time.Second, []*World{w}, func() string {
		for begin := time.Now(); time.Since(begin) < 4900*time.Millisecond; time.Sleep(80 * time.Millisecond) {
			for range 20 {
				w.Do(func() { calculate(4_000_000) })
			}
		}
		tps, load := w.TPS()
		return fmt.Sprintf("said=%.1f load=%.2f", tps, load)
	})
}

// changed makes chunks that must be saved, and players with things.
func (g *gauge) changed(w *World, players, side int) {
	w.Wait(func() {
		for i := range players {
			p := g.player(w, 200+i, Vec3{X: 8, Y: 5, Z: 8}, 2)
			p.data, _ = loadPlayerData(g.s.Path, p.Name())
			p.inv.Add(item.Must("diamond_sword", 1), item.Must("stone", 640), item.Must("bread", 100))
		}
		for x := range int32(side) {
			for z := range int32(side) {
				at := world.BlockPos{X: x * 16, Y: 9, Z: z * 16}
				w.column(at.Chunk())
				w.SetBlock(at, w.Block(world.BlockPos{Y: 1}))
			}
		}
	})
}

func (g *gauge) autosave() {
	g.start()
	g.s.Conf.SavePlayerData = true
	ws := worlds(g.t, g.s, 2)
	g.changed(ws[1], 50, 45)
	g.measure(3*time.Second, ws, func() string {
		time.Sleep(200 * time.Millisecond)
		begin := time.Now()
		ws[1].Wait(ws[1].saveAll)
		return fmt.Sprintf("held=%.1f", float64(time.Since(begin).Microseconds())/1000)
	})
}

// mixed is an evening on a busy server: games in four worlds, players who come to new land, saving and a plugin that calculates.
func (g *gauge) mixed() {
	g.start()
	g.s.Conf.SavePlayerData = true
	ws := worlds(g.t, g.s, 4)
	for i, w := range ws {
		w.Wait(func() { g.player(w, i, Vec3{X: 8, Y: 5, Z: 8}, 4) })
		g.mobs(w, 3000)
	}
	g.changed(ws[1], 20, 20)
	land := g.land()
	g.measure(8*time.Second, append(ws, land), func() string {
		end := g.busy(4)
		ws[1].Do(ws[1].saveAll)
		out := g.arrive(land, 12, 90, 7*time.Second)
		time.Sleep(500 * time.Millisecond)
		return fmt.Sprintf("%s pieces=%d", out, end())
	})
}
