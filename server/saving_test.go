package server

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"corelight/block"
	"corelight/item"
	"corelight/world"
)

func TestPool(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	p := &pool{s: s, limit: 3}
	var now, most, done atomic.Int32
	var all sync.WaitGroup
	for i := range 300 {
		all.Add(1)
		p.add(i%2, func() {
			defer all.Done()
			if n := now.Add(1); n > most.Load() {
				most.Store(n)
			}
			time.Sleep(time.Millisecond / 10)
			now.Add(-1)
			if done.Add(1); i == 7 {
				panic("a mistake in the work")
			}
		})
	}
	all.Wait()
	if most.Load() > 3 || done.Load() != 300 {
		t.Errorf("%d at once, %d done", most.Load(), done.Load())
	}
	// What is for later gets its turn even if there's always something urgent.
	var stop atomic.Bool
	var again func()
	again = func() {
		if !stop.Load() {
			p.add(soon, again)
		}
	}
	for range 3 {
		p.add(soon, again)
	}
	came := make(chan struct{})
	p.add(later, func() { close(came) })
	select {
	case <-came:
	case <-time.After(5 * time.Second):
		t.Error("later became never")
	}
	stop.Store(true)
	// One after the other, in order, also when one crashes.
	q := serial{pool: p}
	var order []int
	for i := range 200 {
		all.Add(1)
		q.add(func() {
			defer all.Done()
			order = append(order, i)
			if i == 50 {
				panic("a mistake in the work")
			}
		})
	}
	all.Wait()
	for i, n := range order {
		if i != n {
			t.Fatal("wrong order:", order)
		}
	}
	for begin := time.Now(); ; time.Sleep(time.Millisecond) {
		p.mu.Lock()
		n := p.running
		p.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Since(begin) > 5*time.Second {
			t.Fatalf("%d goroutines stay without work", n)
		}
	}
}

// The newest content wins, and it's there for the next login before the disk has it.
func TestPlayerFiles(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	free := make(chan struct{})
	for range s.disk.limit {
		s.disk.add(soon, func() { <-free }) // the disk hangs
	}
	d, err := s.files.load(s.Path, "Steve")
	if err != nil || !d.new {
		t.Fatal(d, err)
	}
	for i := range 50 {
		d.tag.SetInt("test", int64(i))
		s.files.write(d.path, d.encode())
	}
	d.tag.SetInt("test", 1000) // must not reach what was given before
	if e, err := s.files.load(s.Path, "STEVE"); err != nil || e.new || e.tag.GetInt("test") != 49 {
		t.Error("not the newest before it's written:", e, err)
	}
	if _, err := os.Stat(d.path); err == nil {
		t.Error("it was written already")
	}
	close(free)
	s.files.all.Wait()
	if e, err := loadPlayerData(s.Path, "Steve"); err != nil || e.new || e.tag.GetInt("test") != 49 {
		t.Error("not the newest on the disk:", e, err)
	}
	if len(s.files.waiting) != 0 {
		t.Error("files stay in memory")
	}
}

// Saving everything with a slow disk doesn't stop the world, and nothing is lost, also what changes meanwhile.
func TestSavingALot(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir)
	w := worlds(t, s, 2)[1]
	const side = 40 // more chunks than may wait for the disk
	free := make(chan struct{})
	for range s.disk.limit {
		s.disk.add(soon, func() { <-free })
	}
	at := func(x, z int32) world.BlockPos { return world.BlockPos{X: x * 16, Y: 20, Z: z * 16} }
	put := func(name string) {
		for x := range int32(side) {
			for z := range int32(side) {
				w.SetBlock(at(x, z), block.Of(name))
			}
		}
	}
	w.Wait(func() { put("stone"); w.saveAll() })
	time.Sleep(700 * time.Millisecond)
	st := w.Stats()
	if st.TPS < 15 || st.Missed > 25 {
		t.Errorf("%+v", st) // making the chunks took a moment
	}
	if n := w.writes.waiting(); n > s.maxWrites+2 || n < s.maxWrites/2 {
		t.Errorf("%d writes are waiting", n)
	}
	w.Wait(func() { put("dirt"); w.saveAll() })
	close(free)
	stop(t, s)

	s = start(t, dir)
	defer stop(t, s)
	w, err := s.LoadWorld("w1")
	if err != nil {
		t.Fatal(err)
	}
	w.Wait(func() {
		for x := range int32(side) {
			for z := range int32(side) {
				if id := w.Block(at(x, z)); id != block.Of("dirt") {
					t.Fatalf("chunk %d %d has %v", x, z, id)
				}
			}
		}
	})
}

// Players who leave and come back at once have what they had, even if the disk is slow.
func TestComingBackAtOnce(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	for i := range 40 {
		if i%4 == 0 {
			s.disk.add(soon, func() { time.Sleep(20 * time.Millisecond) })
		}
		p := wanderer(t, s, "Steve")
		p.fetch = nil
		p.fetchData()
		d, err := p.fetch()
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		p.Do(func() {
			defer close(done)
			p.data = d
			d.loadItems(p)
			if n := p.inv.Count(item.Must("diamond", 1)); n != i {
				t.Errorf("%d diamonds, not %d", n, i)
			}
			p.inv.Add(item.Must("diamond", 1))
			p.leave("test")
		})
		<-done
		<-p.hasLeft
	}
}

// Many players who need the same chunk have it made once, and all get it.
func TestChunkIsMadeOnce(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w, err := s.CreateWorld("land", "normal", "", 3)
	if err != nil {
		t.Fatal(err)
	}
	made := &counting{generator: w.gen}
	w.gen = made
	var got atomic.Int32
	seen := map[*column]bool{}
	w.Wait(func() {
		for range 30 {
			for x := range int32(4) {
				w.withColumn(world.ChunkPos{X: x, Z: 9}, func(c *column) { seen[c] = true; got.Add(1) })
			}
		}
	})
	for begin := time.Now(); got.Load() < 120 && time.Since(begin) < 10*time.Second; time.Sleep(time.Millisecond) {
	}
	w.Wait(func() {
		if len(seen) != 4 || got.Load() != 120 || made.n.Load() != 4 || len(w.coming) != 0 {
			t.Errorf("%d chunks were made for %d, %d calls, %d still coming", made.n.Load(), len(seen), got.Load(), len(w.coming))
		}
	})
	if b, err := os.ReadDir(filepath.Join(s.Path, "worlds")); err != nil || len(b) == 0 {
		t.Error(fmt.Sprint(b), err)
	}
}

type counting struct {
	generator
	n atomic.Int32
}

func (c *counting) chunk(p world.ChunkPos) *world.Chunk { c.n.Add(1); return c.generator.chunk(p) }
