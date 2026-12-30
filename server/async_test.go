package server

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"corelight/block"
	"corelight/world"
)

func testPlugin(s *Server) *Context {
	c := &Context{Server: s, Log: s.Log}
	c.enabled.Store(true)
	return c
}

// eventually waits until something is true.
func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for begin := time.Now(); !f(); time.Sleep(time.Millisecond) {
		if time.Since(begin) > 20*time.Second {
			t.Fatal(what)
		}
	}
}

func TestAsyncWaiting(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	c := testPlugin(s)
	var now, most, results atomic.Int32
	free := make(chan struct{})
	const n = 3 * defaultAsync / 2
	for i := range n {
		Async(c, func() int {
			if m := now.Add(1); m > most.Load() {
				most.Store(m)
			}
			<-free
			now.Add(-1)
			if i == 3 {
				panic("a mistake in the plugin")
			}
			return i
		}, func(int) { results.Add(1) })
	}
	eventually(t, "work that only waits doesn't run side by side", func() bool { return now.Load() == defaultAsync })
	time.Sleep(20 * time.Millisecond)
	if now.Load() > defaultAsync {
		t.Errorf("%d at once", now.Load())
	}
	close(free)
	eventually(t, "not everything was done", func() bool { return results.Load() == n-1 && c.working.Load() == 0 })
	s.async.mu.Lock()
	defer s.async.mu.Unlock()
	if s.async.running != 0 || len(s.async.queue) != 0 {
		t.Errorf("%d running, %d waiting", s.async.running, len(s.async.queue))
	}
}

// Calculations in Async don't take all CPUs, but each gets its turn.
func TestAsyncCalculating(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	c := testPlugin(s)
	q := newAsyncQueue(1, 0, defaultAsync) // as if the CPUs were always busy
	q.first, q.age = 100*time.Millisecond, 100*time.Millisecond
	var now, most, done atomic.Int32
	for range 4 {
		q.add(func() {
			if m := now.Add(1); m > most.Load() {
				most.Store(m)
			}
			time.Sleep(400 * time.Millisecond)
			now.Add(-1)
			done.Add(1)
		})
	}
	time.Sleep(50 * time.Millisecond)
	if now.Load() != 1 {
		t.Errorf("%d at once", now.Load())
	}
	eventually(t, "some never got their turn", func() bool { return done.Load() == 4 })
	if m := most.Load(); m < 2 || m > 3 {
		t.Errorf("%d at once", m)
	}

	now.Store(0)
	most.Store(0)
	var all sync.WaitGroup
	fail := errors.New("no")
	var errs, sum atomic.Int32
	w := s.defaultWorld
	for i := range 40 {
		all.Add(1)
		Compute(c, w, func() (int, error) {
			if m := now.Add(1); m > most.Load() {
				most.Store(m)
			}
			time.Sleep(time.Millisecond)
			now.Add(-1)
			if i == 5 {
				return 0, fail
			}
			return i, nil
		}, func(n int, err error) {
			w.mine()
			if err != nil {
				errs.Add(1)
			}
			sum.Add(int32(n))
			all.Done()
		})
	}
	all.Wait()
	if int(most.Load()) > s.calculations.limit || errs.Load() != 1 || sum.Load() != 39*40/2-5 {
		t.Errorf("%d at once, %d errors, sum %d", most.Load(), errs.Load(), sum.Load())
	}
}

func TestTasksAreInOrder(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	c := testPlugin(s)
	var got []int
	var again *Task
	count := 0
	done := make(chan struct{})
	s.Wait(func() {
		for i := range 30 {
			c.Later(int64(3-i%3), func() { got = append(got, (3-i%3)*100+i) })
		}
		again = c.Every(2, func() {
			if count++; count == 3 {
				again.Cancel()
				again.Cancel()
				c.Later(4, func() { close(done) })
			}
		})
	})
	<-done
	s.Wait(func() {
		if len(got) != 30 || !slices.IsSorted(got) {
			t.Error("wrong order:", got)
		}
		if count != 3 {
			t.Errorf("ran %d times", count)
		}
		for range 5000 {
			c.Later(1_000_000, func() { t.Error("was cancelled") }).Cancel()
		}
	})
	eventually(t, "cancelled tasks stay in memory", func() bool {
		s.mu.RLock()
		defer s.mu.RUnlock()
		return len(s.tasks) < 200
	})
}

// Players of one version share the work for a chunk, and everybody gets even a chunk that changes all the time.
func TestChunkIsEncodedOnce(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := s.defaultWorld
	pos := world.ChunkPos{X: 3, Z: 3}
	var ps []*Player
	hold := make(chan struct{})
	for range s.workers.limit {
		s.workers.add(soon, func() { <-hold })
	}
	eventually(t, "the workers don't start", func() bool { return s.workers.waiting() == 0 })
	w.Wait(func() {
		w.column(pos)
		for range 6 {
			p := ghost(s, 766, nil)
			delete(p.known, pos)
			p.viewDistance, p.wanted = 8, nil
			p.center = pos
			p.loading = map[world.ChunkPos]struct{}{pos: {}}
			w.withColumn(pos, func(c *column) { p.encodeAndSend(w, pos, c) })
			ps = append(ps, p)
		}
		if n := s.workers.waiting(); n != 1 {
			t.Errorf("%d times", n)
		}
	})
	close(hold)
	changes, over := 0, false
	var change func()
	change = func() { // more often than it can be encoded
		if !over {
			changes++
			w.SetBlock(world.BlockPos{X: 50, Y: 9, Z: 50}, block.Of([]string{"stone", "dirt"}[changes%2]))
			w.Do(change)
		}
	}
	w.Do(change)
	eventually(t, "a chunk that changes all the time never comes", func() bool {
		n := 0
		w.Wait(func() {
			for _, p := range ps {
				if _, ok := p.known[pos]; ok {
					n++
				}
			}
		})
		return n == len(ps)
	})
	w.Wait(func() {
		over = true
		if c := w.chunks[pos]; len(c.encoding) != 0 || len(c.viewers) < len(ps) {
			t.Errorf("%d are still being encoded, %d viewers", len(c.encoding), len(c.viewers))
		}
	})
}
