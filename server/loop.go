package server

import (
	"bytes"
	"math"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// loop is a goroutine that does one piece of work after the other, and a tick 20 times a second. The server has one and
// every world has one, so worlds run at the same time on different cores.
type loop struct {
	mu    sync.Mutex
	queue []func()
	shut  bool // takes no more work
	wake  chan struct{}
	ended chan struct{}

	moving []*Player    // those who leave this loop when the current piece of work is done
	main   bool         // the server's
	id     atomic.Int64 // of the goroutine
	times  [100]time.Duration
	ticks  int64
	busy   atomic.Uint64 // float64
}

func (l *loop) init() { l.wake, l.ended = make(chan struct{}, 1), make(chan struct{}) }

// Do runs f in this loop, soon. It can be called from any goroutine and doesn't wait. It returns false if the loop has ended.
func (l *loop) Do(f func()) bool {
	l.mu.Lock()
	if l.shut {
		l.mu.Unlock()
		return false
	}
	l.queue = append(l.queue, f)
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
	return true
}

// Wait is Do that waits until f is done. It returns false if the loop has ended.
//
// A world must never wait for the server or another world: if both waited, they would do so forever. That's why Wait panics
// there. Only the server's loop and goroutines of a plugin's own may wait for a world.
func (l *loop) Wait(f func()) bool {
	if in, ok := loops.Load(goroutine()); ok {
		if in == l { // we're there already
			f()
			return true
		}
		if !in.(*loop).main {
			panic("a world's loop must not wait for another loop; use Do")
		}
	}
	done := make(chan struct{})
	if !l.Do(func() { defer close(done); f() }) {
		return false
	}
	select {
	case <-done:
		return true
	case <-l.ended:
		return false
	}
}

func (l *loop) run(s *Server, tick func(), over func() bool) {
	l.id.Store(goroutine())
	loops.Store(l.id.Load(), l)
	t := time.NewTicker(time.Second / TicksPerSecond)
	defer t.Stop()
	for !over() {
		select {
		case <-l.wake:
			l.work(s)
		case <-t.C:
			begin := time.Now()
			s.protect("tick", tick)
			l.depart(s)
			d := time.Since(begin)
			l.times[l.ticks%int64(len(l.times))] = d
			if l.ticks++; l.ticks%TicksPerSecond == 0 {
				var sum time.Duration
				for _, d := range l.times {
					sum += d
				}
				l.busy.Store(math.Float64bits(sum.Seconds() / float64(min(l.ticks, int64(len(l.times)))) * TicksPerSecond))
			}
			if d > time.Second {
				s.Log.Warn("a tick took very long", "took", d.Round(time.Millisecond))
			}
		}
	}
}

func (l *loop) work(s *Server) (any bool) {
	l.mu.Lock()
	q := l.queue
	l.queue = nil
	l.mu.Unlock()
	for _, f := range q {
		s.protect("work", f)
		l.depart(s)
	}
	return len(q) > 0
}

// finish does what is left and then takes no more work.
func (l *loop) finish(s *Server) {
	for {
		l.mu.Lock()
		if len(l.queue) == 0 {
			l.shut = true
			l.mu.Unlock()
			return
		}
		l.mu.Unlock()
		l.work(s)
	}
}

// depart sends the players away who are to go to another world.
func (l *loop) depart(s *Server) {
	for len(l.moving) > 0 {
		ps := l.moving
		l.moving = nil
		for _, p := range ps {
			s.protect("world change", p.cross)
		}
	}
}

// TPS is how many ticks per second the loop manages, and load how much of its time it needs (0 to 1).
func (l *loop) TPS() (tps, load float64) {
	load = math.Float64frombits(l.busy.Load())
	return min(TicksPerSecond, TicksPerSecond/max(load, 1e-9)), load
}

// ---- where players are

// mailbox holds the work for a player, in order, wherever the player is.
type mailbox struct {
	mu     sync.Mutex
	queue  []func()
	called bool // a loop has been told to look into it
	moving bool // between two worlds
	shut   bool
}

// Do runs f in the world that the player is in, soon. It can be called from any goroutine and doesn't wait.
// It returns false if the player has left.
//
// Most of a player's methods may only be used there. Those that work everywhere are Name, UUID, XUID, IP, Client, Protocol,
// Ping, ID, Online, World, Server, DisplayName, IsOp, Send, Disconnect, Transfer and what shows something only to this player:
// messages, titles, forms, the sidebar and the boss bar.
func (p *Player) Do(f func()) bool {
	m := &p.mail
	m.mu.Lock()
	if m.shut {
		m.mu.Unlock()
		return false
	}
	m.queue = append(m.queue, f)
	call := !m.called && !m.moving
	m.called = m.called || call
	m.mu.Unlock()
	if call {
		p.call()
	}
	return true
}

// loop is where the player is: in a world, or in the server's own loop before the first world.
func (p *Player) loop() *loop {
	if w := p.home.Load(); w != nil {
		return &w.loop
	}
	return &p.s.loop
}

// in tells whether the player is in a world. In that world's loop, true means that the player may be used.
func (p *Player) in(w *World) bool { return !p.away.Load() && p.home.Load() == w } // in this order; see arrive

func (p *Player) call() {
	l := p.loop()
	l.Do(func() { p.readMail(l) })
}

func (p *Player) readMail(l *loop) {
	m := &p.mail
	for {
		m.mu.Lock()
		if m.moving || len(m.queue) == 0 {
			m.called = false
			m.mu.Unlock()
			return
		}
		if p.loop() != l { // the player was faster
			m.mu.Unlock()
			p.call()
			return
		}
		f := m.queue[0]
		m.queue = m.queue[1:]
		m.mu.Unlock()
		p.s.protect("work", f)
		l.depart(p.s)
	}
}

// goTo takes the player to another world, as soon as the current piece of work is done. Until then nothing changes.
func (p *Player) goTo(to Location) {
	if p.to == nil {
		l := p.loop()
		l.moving = append(l.moving, p)
	}
	p.to = &to
}

func (p *Player) stay() {
	if p.to != nil {
		p.to = nil
		l := p.loop()
		l.moving = slices.DeleteFunc(l.moving, func(o *Player) bool { return o == p })
	}
}

// cross takes the player out of this loop. After it nothing here may touch the player any more.
func (p *Player) cross() {
	to := p.to
	if p.to = nil; to == nil || p.left {
		return
	}
	if p.home.Load() != nil {
		p.s.protect("world change", p.disappear) // whatever happens, the player must arrive somewhere
	}
	p.mail.mu.Lock()
	p.mail.moving = true
	p.mail.mu.Unlock()
	p.away.Store(true)
	p.deliver(*to)
}

func (p *Player) deliver(to Location) {
	if to.World.Do(func() { p.arrive(to) }) {
		return
	}
	if d := p.s.defaultWorld; to.World != d {
		p.deliver(d.SpawnLocation())
		return
	}
	p.home.Store(nil)
	p.leave("Server closed") // all worlds have ended
}

// arrive runs in the new world.
func (p *Player) arrive(to Location) {
	w := to.World
	if w.closed.Load() && w != p.s.defaultWorld {
		p.deliver(p.s.defaultWorld.SpawnLocation())
		return
	}
	m := &p.mail
	m.mu.Lock()
	from := p.home.Swap(w)
	p.away.Store(false)
	m.moving = false
	call := !m.called && len(m.queue) > 0
	m.called = m.called || call
	m.mu.Unlock()
	if call {
		defer p.call()
	}
	w.players = append(w.players, p)
	p.stay()
	if to.spawn {
		to = w.SafeSpawn()
	}
	p.loc, p.headYaw, p.moved, p.fallen = to, to.Yaw, false, 0
	switch {
	case p.s.stopping.Load():
		p.leave("Server closed")
	case p.stage == stagePacks:
		p.enter()
	default:
		p.appear()
		if p.joined.Load() {
			Call(p.s, &PlayerChangeWorldEvent{Player: p, From: from, To: w})
		}
	}
	if f := p.arrived; f != nil && !p.left && p.to == nil {
		p.arrived = nil
		f()
	}
}

// ---- finding mistakes

// checkLoops makes the server look whether worlds and players are only used in the right loop. It's slow.
var checkLoops atomic.Bool

var loops sync.Map // goroutine -> *loop

// strays counts what was used in the wrong loop.
var (
	strays  atomic.Int64
	strayed func(string) // for the tests
)

func goroutine() int64 {
	var b [64]byte
	f := bytes.Fields(b[:runtime.Stack(b[:], false)])
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.ParseInt(string(f[1]), 10, 64)
	return n
}

func (l *loop) check(s *Server, what string) {
	if checkLoops.Load() && l.id.Load() != 0 && l.id.Load() != goroutine() {
		strays.Add(1)
		if strayed != nil {
			strayed(what + " was used in the wrong loop\n" + stack())
		}
	}
}

func (w *World) mine()  { w.check(w.s, "a world") }
func (p *Player) mine() { p.loop().check(p.s, "a player") }
