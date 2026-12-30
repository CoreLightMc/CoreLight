package server

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGate(t *testing.T) {
	g := newGate(1)
	begin := time.Now()
	first := newPlace()
	g.enter(first, begin)
	var mu sync.Mutex
	var order []int
	var all sync.WaitGroup
	for _, due := range []int{5, 1, 4, 2, 3} {
		all.Go(func() {
			p := newPlace()
			g.enter(p, begin.Add(time.Duration(due)*time.Millisecond))
			mu.Lock()
			order = append(order, due)
			mu.Unlock()
			g.leave(p)
		})
	}
	for g.wanted.Load() < 5 && time.Since(begin) < lendAfter { // later the first one's place is lent, and there will never be 5
		time.Sleep(time.Millisecond / 10)
	}
	if time.Since(begin) < lendAfter {
		g.leave(first)
	} else {
		t.Skip("the computer is too slow for this")
	}
	all.Wait()
	if !slices.Equal(order, []int{1, 2, 3, 4, 5}) && g.lent.Load() == 0 {
		t.Error("not the one that is due first:", order)
	}
	if g.free != 1 || len(g.holders) != 0 || g.wanted.Load() != 0 {
		t.Errorf("places are lost: %d free, %d used, %d wanted", g.free, len(g.holders), g.wanted.Load())
	}
}

// Many come and go, and some stay too long. No place may get lost or come from nowhere.
func TestGateBusy(t *testing.T) {
	for _, places := range []int{1, 3} {
		g := newGate(places)
		var inside, most atomic.Int32
		var all sync.WaitGroup
		for i := range 12 {
			all.Go(func() {
				p := newPlace()
				for n := range 400 {
					g.enter(p, time.Now())
					if now := inside.Add(1); now > most.Load() {
						most.Store(now)
					}
					if i == 0 && n%100 == 0 {
						time.Sleep(3 * lendAfter)
					}
					inside.Add(-1)
					g.leave(p)
				}
			})
		}
		all.Wait()
		if g.free != places || len(g.holders) != 0 || len(g.queue) != 0 {
			t.Errorf("%d free of %d, %d used, %d wanted", g.free, places, len(g.holders), len(g.queue))
		}
		if m := int(most.Load()); m > places+int(g.lent.Load()) {
			t.Errorf("%d were inside, with %d places and %d lent", m, places, g.lent.Load())
		}
	}
}

// Everything must work with one CPU as well, also when worlds wait for each other, which they must not do.
func TestOneCPU(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "corelight.yml"), []byte("performance:\n  cpu: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := start(t, dir)
	defer stop(t, s)
	ws := worlds(t, s, 6)
	var all sync.WaitGroup
	met := make(chan struct{})
	all.Add(len(ws))
	for _, w := range ws {
		w.Do(func() { all.Done(); <-met })
	}
	ok := make(chan struct{})
	go func() { all.Wait(); close(met); close(ok) }()
	select {
	case <-ok:
	case <-time.After(5 * time.Second):
		t.Fatal("the worlds block each other")
	}
	for _, w := range ws {
		if !w.Wait(func() {}) {
			t.Error("a world has ended")
		}
	}
	if s.worldGate.lent.Load() == 0 {
		t.Error("nobody lent a place")
	}
}

func TestPerformanceSettings(t *testing.T) {
	for in, want := range map[string]int{"auto": 0, "1": 1, "8": 8, "0": -1, "-1": -1, "many": -1, "1.5": -1} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "corelight.yml"), fmt.Appendf(nil, "performance:\n  cpu: %s\n", in), 0o644); err != nil {
			t.Fatal(err)
		}
		c, err := loadConfig(dir)
		if (err != nil) != (want < 0) || err == nil && int(c.Performance.CPU) != want {
			t.Errorf("%s: %d, %v", in, c.Performance.CPU, err)
		}
	}
}
