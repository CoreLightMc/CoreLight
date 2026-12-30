package server

import (
	"errors"
	"runtime/metrics"
	"sync"
	"time"
)

// Async runs work outside all loops, for slow things such as databases and the web, and then passes its
// result to done in the server's loop. work must not touch players or worlds; done may be nil.
//
// Much of it can go on at the same time as long as it mostly waits. For long calculations, use Compute.
func Async[T any](c *Context, work func() T, done func(T)) {
	c.working.Add(1)
	c.Server.async.add(func() {
		defer c.working.Add(-1)
		var v T
		ok := false
		c.protect("async task", func() { v = work(); ok = true })
		if ok && done != nil {
			c.Server.Do(func() {
				if c.enabled.Load() {
					c.protectIn(&c.Server.loop, "async task", func() { done(v) })
				}
			})
		}
	})
}

// AsyncFor is Async for work with a player or world: done runs in the right loop, wherever the player is by then. If the player
// has left or the world is closed, it doesn't run. Without done, an error is written to the log.
func AsyncFor[T any](c *Context, at Place, work func() (T, error), done func(T, error)) {
	c.working.Add(1)
	c.Server.async.add(func() { outside(c, at, work, done) })
}

// Compute is AsyncFor for calculations, such as making a map or looking for the best of many things. Only as many run at the
// same time as the CPUs allow, and the others wait, so that the worlds keep their speed. Don't use it for anything that waits,
// such as a database, because it would keep the others from their turn. at may be the Server.
func Compute[T any](c *Context, at Place, work func() (T, error), done func(T, error)) {
	c.working.Add(1)
	c.Server.calculations.add(later, func() { outside(c, at, work, done) })
}

func outside[T any](c *Context, at Place, work func() (T, error), done func(T, error)) {
	defer c.working.Add(-1)
	var v T
	err := errors.New("the plugin crashed")
	c.protect("async task", func() { v, err = work() })
	if done == nil {
		if err != nil {
			c.Log.Error("async task failed", "err", err)
		}
		return
	}
	at.Do(c.guarded(at, func() { done(v, err) }))
}

const (
	defaultAsync = 1024             // at the same time
	asyncBatch   = 32               // so many start at once before the CPUs are looked at again
	asyncLook    = time.Millisecond // the time between two looks
	asyncAge     = 2 * time.Second  // who has waited for so long may start even if the CPUs are busy: maybe others wait for it. If
	asyncAges    = 30 * time.Second // they stay busy, the next one may after twice the time, up to this.
)

// asyncQueue starts the Async work of plugins. Nobody can know beforehand whether it waits for something, so that hundreds may
// run at the same time, or calculates, so that a few take all CPUs from the worlds. So it starts some, and more only while
// there are CPUs without work.
type asyncQueue struct {
	few  int // may always run
	cpus int // that may be busy
	most int // at the same time

	mu      sync.Mutex
	queue   []asyncJob
	running int
	timer   *time.Timer
	waits   bool // for the timer
	looked  time.Time
	aged    time.Time     // when the last one started because of its age
	age     time.Duration // the time until the next one may
	first   time.Duration
	samples []metrics.Sample
}

type asyncJob struct {
	f    func()
	came time.Time
}

func newAsyncQueue(few, cpus, most int) *asyncQueue {
	q := &asyncQueue{few: few, cpus: cpus, most: most, age: asyncAge, first: asyncAge, samples: []metrics.Sample{{Name: "/sched/goroutines/running:goroutines"}, {Name: "/sched/goroutines/runnable:goroutines"}}}
	q.timer = time.AfterFunc(time.Hour, func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		q.waits = false
		q.start()
	})
	q.timer.Stop()
	return q
}

func (q *asyncQueue) add(f func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.queue = append(q.queue, asyncJob{f, time.Now()})
	q.start()
}

func (q *asyncQueue) start() {
	next := func() {
		f := q.queue[0].f
		q.queue[0] = asyncJob{}
		if q.queue = q.queue[1:]; len(q.queue) == 0 {
			q.queue = nil
		}
		q.running++
		go func() {
			defer func() {
				q.mu.Lock()
				defer q.mu.Unlock()
				q.running--
				q.start()
			}()
			f()
		}()
	}
	for len(q.queue) > 0 && q.running < q.few {
		next()
	}
	if len(q.queue) == 0 || q.running >= q.most {
		return // or whoever ends starts the next one
	}
	if now := time.Now(); now.Sub(q.looked) >= asyncLook {
		q.looked = now
		if q.idle() {
			q.age = q.first
			for n := 0; n < asyncBatch && len(q.queue) > 0 && q.running < q.most; n++ {
				next()
			}
		} else if now.Sub(q.queue[0].came) > q.first && now.Sub(q.aged) > q.age {
			q.aged, q.age = now, min(asyncAges, 2*q.age)
			next()
		}
	}
	if len(q.queue) > 0 && !q.waits {
		q.waits = true
		q.timer.Reset(asyncLook)
	}
}

// idle tells whether there are CPUs without work.
func (q *asyncQueue) idle() bool {
	metrics.Read(q.samples)
	busy := -1 // this goroutine
	for _, s := range q.samples {
		if s.Value.Kind() != metrics.KindUint64 {
			return true // this version of Go doesn't tell
		}
		busy += int(s.Value.Uint64())
	}
	return busy < q.cpus
}
