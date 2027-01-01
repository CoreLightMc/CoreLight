package server

import (
	"sync"
	"time"
)

// pending counts work that isn't done yet, like a sync.WaitGroup, but one can stop waiting for it.
type pending struct {
	mu      sync.Mutex
	n       int
	waiting []waiting
}

type waiting struct {
	most int
	done chan struct{}
}

// Add says that there is more to do.
func (p *pending) Add(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n += n
}

// Done says that something is done.
func (p *pending) Done() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n--
	for i := len(p.waiting) - 1; i >= 0; i-- {
		if w := p.waiting[i]; p.n <= w.most {
			close(w.done)
			last := len(p.waiting) - 1
			p.waiting[i], p.waiting[last] = p.waiting[last], waiting{}
			p.waiting = p.waiting[:last]
		}
	}
}

// left is how much isn't done.
func (p *pending) left() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n
}

// until returns a channel that is closed when not more than the given number is left.
func (p *pending) until(most int) <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	done := make(chan struct{})
	if p.n <= most {
		close(done)
	} else {
		p.waiting = append(p.waiting, waiting{most, done})
	}
	return done
}

// Wait waits until everything is done.
func (p *pending) Wait() { <-p.until(0) }

// await waits for done, but gives up when nothing has moved for the given time. So a slow disk gets the time it needs, and nobody
// waits for ever for one that hangs. moved tells when something was done last.
func await(done <-chan struct{}, patience time.Duration, moved func() time.Time) bool {
	begin := time.Now()
	timer := time.NewTimer(patience)
	defer timer.Stop()
	for {
		rest := patience - min(time.Since(begin), time.Since(moved()))
		if rest <= 0 {
			select {
			case <-done:
				return true
			default:
				return false
			}
		}
		timer.Reset(rest)
		select {
		case <-done:
			return true
		case <-timer.C:
		}
	}
}

// stamp remembers when something was done last.
type stamp struct {
	mu sync.Mutex
	at time.Time
}

func (c *stamp) now() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = time.Now()
}

func (c *stamp) last() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}
