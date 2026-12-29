package server

import (
	"sync"
	"time"
)

// pool does work outside the loops with a limited number of goroutines. They only exist while there is something to do.
type pool struct {
	s       *Server
	gate    *gate // for calculations: worlds whose tick is due go first
	mu      sync.Mutex
	limit   int
	running int
	queues  [2][]func()
	turn    uint
}

// The kinds of work in a pool.
const (
	soon  = iota // somebody waits for it
	later        // it only has to be done some time
)

// add never waits.
func (p *pool) add(kind int, f func()) {
	p.mu.Lock()
	p.queues[kind] = append(p.queues[kind], f)
	start := p.running < p.limit
	if start {
		p.running++
	}
	p.mu.Unlock()
	if start {
		go p.work()
	}
}

func (p *pool) work() {
	at := newPlace()
	for {
		p.mu.Lock()
		kind := soon
		if p.turn++; len(p.queues[soon]) == 0 || p.turn%4 == 0 && len(p.queues[later]) > 0 { // later must not become never
			kind = later
		}
		q := p.queues[kind]
		if len(q) == 0 {
			p.running--
			p.mu.Unlock()
			return
		}
		f := q[0]
		q[0] = nil
		if p.queues[kind] = q[1:]; len(q) == 1 {
			p.queues[kind] = nil
		}
		p.mu.Unlock()
		if p.gate == nil {
			p.s.protect("background work", f)
			continue
		}
		p.gate.enter(at, time.Now().Add(tickTime)) // after so long it's as important as a tick
		p.s.protect("background work", f)
		p.gate.leave(at)
	}
}

// waiting is how much hasn't begun yet.
func (p *pool) waiting() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.queues[soon]) + len(p.queues[later])
}

// serial does work in a pool, but one piece after the other.
type serial struct {
	pool  *pool
	mu    sync.Mutex
	queue []func()
	busy  bool
}

func (q *serial) add(f func()) {
	q.mu.Lock()
	q.queue = append(q.queue, f)
	start := !q.busy
	q.busy = true
	q.mu.Unlock()
	if start {
		q.pool.add(later, q.next)
	}
}

func (q *serial) next() {
	q.mu.Lock()
	f := q.queue[0]
	q.queue[0] = nil
	q.queue = q.queue[1:]
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		if q.busy = len(q.queue) > 0; !q.busy {
			q.queue = nil
		}
		again := q.busy
		q.mu.Unlock()
		if again {
			q.pool.add(later, q.next)
		}
	}()
	f()
}

func (q *serial) waiting() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.queue)
}
