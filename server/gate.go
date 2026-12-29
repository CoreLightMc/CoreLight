package server

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// gate lets only as many worlds work at the same time as there are CPUs, and those first whose tick is due the longest.
//
// Without it, all worlds that have something to do would share the CPUs in small pieces, so that all of them end late, and Go
// would choose by chance who comes next. It doesn't matter as long as there are enough CPUs. Calculations in the background need
// a place as well, and come after the ticks that are due.
//
// A place is only lent. Who keeps it for longer than lendAfter while others wait goes on working, but no longer counts: maybe it
// doesn't work at all, but waits for something, even for another world. So worlds can never block each other here.
type gate struct {
	mu      sync.Mutex
	free    int
	holders []*place
	queue   []*place // sorted by due
	timer   *time.Timer
	wanted  atomic.Int32 // the length of queue
	lent    atomic.Int64 // how often a place was given to another, since the start
}

const lendAfter = 20 * time.Millisecond

// place is what a loop has in the gate.
type place struct {
	due   time.Time
	since time.Time
	lent  bool
	ready chan struct{}
}

func newGate(places int) *gate {
	g := &gate{free: max(1, places)}
	g.timer = time.AfterFunc(time.Hour, g.lend)
	g.timer.Stop()
	return g
}

func newPlace() *place { return &place{ready: make(chan struct{}, 1)} }

// enter waits for a place. due is when the next tick should be.
func (g *gate) enter(p *place, due time.Time) {
	g.mu.Lock()
	p.due, p.lent = due, false
	if g.free > 0 && len(g.queue) == 0 {
		g.free--
		p.since = time.Now()
		g.holders = append(g.holders, p)
		g.mu.Unlock()
		return
	}
	at, _ := slices.BinarySearchFunc(g.queue, p, func(a, b *place) int {
		if a.due.After(b.due) {
			return 1
		}
		return -1 // who came first stays first
	})
	g.queue = slices.Insert(g.queue, at, p)
	g.next()
	g.mu.Unlock()
	<-p.ready
}

func (g *gate) leave(p *place) {
	g.mu.Lock()
	if i := slices.Index(g.holders, p); i >= 0 {
		g.holders = slices.Delete(g.holders, i, i+1)
	}
	if !p.lent {
		g.free++
	}
	g.next()
	g.mu.Unlock()
}

// next gives the free places away, and has someone look again if there aren't enough.
func (g *gate) next() {
	now := time.Now()
	for g.free > 0 && len(g.queue) > 0 {
		p := g.queue[0]
		g.queue = slices.Delete(g.queue, 0, 1)
		g.free--
		p.since = now
		g.holders = append(g.holders, p)
		p.ready <- struct{}{}
	}
	g.wanted.Store(int32(len(g.queue)))
	if len(g.queue) == 0 {
		return
	}
	for _, p := range g.holders { // the first is the one that has been there the longest
		if !p.lent {
			g.timer.Reset(max(time.Millisecond, lendAfter-now.Sub(p.since)))
			return
		}
	}
}

func (g *gate) lend() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.queue) == 0 {
		return
	}
	now := time.Now()
	for _, p := range g.holders {
		if !p.lent && now.Sub(p.since) >= lendAfter {
			p.lent = true
			g.free++
			g.lent.Add(1)
			break // one at a time
		}
	}
	g.next()
}
