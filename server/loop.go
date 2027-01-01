package server

import (
	"bytes"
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
	mu     sync.Mutex
	queue  []func()
	oldest time.Time // when the first of the queue came
	shut   bool      // takes no more work
	wake   chan struct{}
	ended  chan struct{}

	doing  []func()     // what the loop has taken from the queue
	at     int          // the next of these
	came   time.Time    // the oldest of when they came
	moving []*Player    // those who leave this loop when the current piece of work is done
	main   bool         // the server's
	world  *World       // whose it is, or nil
	kept   any          // for hosts; see Spot.Kept
	name   string       // for the log
	id     atomic.Int64 // of the goroutine
	busy   atomic.Int64 // since when it does the current piece of work, or 0; see watchdog
	meter  meter
	gate   *gate // nil if the loop needs no place
	place  *place

	recording *recording // that the clock belongs to
	clock     *clock     // nil if nobody wants to know
}

func (l *loop) init() { l.wake, l.ended = make(chan struct{}, 1), make(chan struct{}) }

// Do runs f in this loop, soon. It can be called from any goroutine and doesn't wait. It returns false if the loop has ended.
func (l *loop) Do(f func()) bool {
	l.mu.Lock()
	if l.shut {
		l.mu.Unlock()
		return false
	}
	if len(l.queue) == 0 {
		l.oldest = time.Now()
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

// tickTime is the time from one tick to the next.
const tickTime = time.Second / TicksPerSecond

func (l *loop) run(s *Server, tick func(), over func() bool) {
	l.id.Store(goroutine())
	loops.Store(l.id.Load(), l)
	next := time.Now().Add(tickTime)
	l.meter.start(next)
	alarm := time.NewTimer(tickTime)
	defer alarm.Stop()
	for !over() {
		now := time.Now()
		if now.Before(next) {
			if l.waiting() == 0 {
				select {
				case <-l.wake:
				case <-alarm.C:
				}
				continue
			}
			l.enter(next)
			l.keepTime(s)
			l.work(s, next, true)
			l.leave()
			continue
		}
		l.enter(next)
		l.keepTime(s)
		now = time.Now()
		l.begin(s)
		at := l.clock.begin("other", "the rest of the ticks")
		s.protect("tick", tick)
		l.depart(s)
		l.clock.end(at)
		end := time.Now()
		took := end.Sub(now)
		l.clock.ticked(took)
		due := next
		// One tick that is late is made up for. If there are more, the time for them is lost.
		next = next.Add(tickTime)
		missed := max(0, end.Sub(next)/tickTime)
		next = next.Add(missed * tickTime)
		l.meter.tick(due, now, took, int64(missed))
		if l.meter.behind(end) {
			s.Log.Warn("work has to wait for very long", "loop", l.name, "waited", l.meter.read(end).Wait.Round(time.Millisecond), "waiting", l.waiting())
		}
		if took > time.Second {
			s.Log.Warn("a tick took very long", "loop", l.name, "took", took.Round(time.Millisecond))
		}
		alarm.Reset(time.Until(next))
		if !end.Before(next) { // there's no time left, but the work must go on as well
			l.work(s, end.Add(max(tickTime/10, min(tickTime, took))), false)
		}
		l.leave()
	}
	l.stopTime()
}

func (l *loop) enter(due time.Time) {
	if l.gate != nil {
		l.gate.enter(l.place, due)
	}
}

func (l *loop) leave() {
	l.rest()
	if l.gate != nil {
		l.gate.leave(l.place)
	}
}

// yieldAfter is how long a world may do other work than ticks while another world waits for a CPU.
const yieldAfter = 2 * time.Millisecond

// work does what is in the queue, until a time if there's one. If yield is set, it also ends when other worlds need the CPU.
func (l *loop) work(s *Server, until time.Time, yield bool) {
	any, begin := false, time.Now()
	now := begin
	if l.at < len(l.doing) { // left from the last time
		l.meter.waited(now.Sub(l.came))
	}
	for {
		if l.at == len(l.doing) {
			if cap(l.doing) > 4096 { // after a rush
				l.doing = nil
			}
			l.mu.Lock()
			l.doing, l.queue, l.at, l.came = l.queue, l.doing[:0], 0, l.oldest
			l.mu.Unlock()
			if len(l.doing) == 0 {
				break
			}
			l.meter.waited(now.Sub(l.came))
		}
		f := l.doing[l.at]
		l.doing[l.at] = nil
		l.at++
		any = true
		l.begin(s)
		at := l.clock.begin("other", "work between the ticks")
		s.protect("work", f)
		l.depart(s)
		l.clock.end(at)
		if now = time.Now(); !until.IsZero() && !now.Before(until) {
			break
		}
		if yield && l.gate != nil && l.gate.wanted.Load() > 0 && now.Sub(begin) > yieldAfter {
			break
		}
	}
	if any {
		l.meter.worked(now.Sub(begin))
	}
}

// waiting is how many pieces of work are in the queue. It's only right in the loop itself.
func (l *loop) waiting() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.queue) + len(l.doing) - l.at
}

// finish does what is left and then takes no more work.
func (l *loop) finish(s *Server) {
	for {
		l.work(s, time.Time{}, false)
		l.mu.Lock()
		if len(l.queue) == 0 {
			l.shut = true
			l.mu.Unlock()
			return
		}
		l.mu.Unlock()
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

// ---- where players are

// mailTime is how long a player's work may go on before it's the turn of others.
const mailTime = 2 * time.Millisecond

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
	for begin := time.Now(); ; {
		if time.Since(begin) > mailTime { // others want something as well
			p.call()
			return
		}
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
		if p.home.Load().settleMoves(); len(p.exchanged)+len(p.with) > 0 {
			p.s.protect("saving a player", p.save)
		}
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
	p.trail = &trail{owner: p, id: p.id} // every world counts its ticks by itself, and the last one may still look at the old one
	p.stay()
	to = p.landing(to)
	p.setPlace(to)
	p.headYaw, p.moved, p.fallen, p.behind = to.Yaw, false, 0, true
	switch {
	case p.s.stopping.Load():
		p.leave("Server closed")
	case p.stage == stagePacks:
		p.enter()
	default:
		p.appear()
		if p.joined.Load() {
			emit(p, &PlayerChangeWorldEvent{Player: p, From: from, To: w})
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
