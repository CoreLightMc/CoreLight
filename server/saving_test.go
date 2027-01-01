package server

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"corelight/block"
	"corelight/internal/keep"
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
		s.files.Put(d.path, d.encode())
	}
	d.tag.SetInt("test", 1000) // must not reach what was given before
	if e, err := s.files.load(s.Path, "STEVE"); err != nil || e.new || e.tag.GetInt("test") != 49 {
		t.Error("not the newest before it's written:", e, err)
	}
	if _, err := os.Stat(d.path); err == nil {
		t.Error("it was written already")
	}
	close(free)
	s.files.Finish(5 * time.Second)
	if e, err := loadPlayerData(s.Path, "Steve"); err != nil || e.new || e.tag.GetInt("test") != 49 {
		t.Error("not the newest on the disk:", e, err)
	}
	if n, _ := s.files.Count(); n != 0 {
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

// obstruct makes writing a file impossible, until the function it returns is called.
func obstruct(t *testing.T, path string) (free func()) {
	t.Helper()
	if err := os.MkdirAll(path+".tmp", 0o755); err != nil {
		t.Fatal(err)
	}
	return func() { os.Remove(path + ".tmp") }
}

// What couldn't be written isn't forgotten: who comes back has the newest, and it's written when the disk works again.
func TestPlayerDataSurvivesFailures(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	for _, name := range []string{"Known", "Fresh"} {
		d, err := s.files.load(s.Path, name)
		if err != nil {
			t.Fatal(err)
		}
		if name == "Known" {
			d.tag.SetInt("test", 1)
			s.files.Put(d.path, d.encode())
			if err := s.files.Finish(5 * time.Second); err != nil {
				t.Fatal(err)
			}
		}
		free := obstruct(t, d.path)
		d.tag.SetInt("test", 2)
		s.files.Put(d.path, d.encode())
		if err := s.files.Finish(800 * time.Millisecond); err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(name)) {
			t.Error("the failure isn't reported:", err)
		}
		if e, err := s.files.load(s.Path, name); err != nil || e.new || e.tag.GetInt("test") != 2 {
			t.Errorf("%s comes back with %v %v", name, e, err)
		}
		free()
		if err := s.files.Finish(5 * time.Second); err != nil {
			t.Error(err)
		}
		if e, err := loadPlayerData(s.Path, name); err != nil || e.new || e.tag.GetInt("test") != 2 {
			t.Errorf("%s on the disk: %v %v", name, e, err)
		}
	}
}

// The memory isn't used up when the disk doesn't work: at some point nobody new comes in, but who was there does.
func TestTooManyUnsaved(t *testing.T) {
	s := start(t, t.TempDir())
	broken := atomic.Bool{}
	broken.Store(true)
	write := s.files.Write
	s.files.Write = func(path string, b []byte) error {
		if broken.Load() {
			return errors.New("the disk is full")
		}
		return write(path, b)
	}
	d, _ := s.files.load(s.Path, "Steve")
	s.files.Put(d.path, d.encode())
	for i := range mostUnsaved {
		s.files.Put(filepath.Join(s.Path, "players", fmt.Sprint("p", i, ".dat")), d.encode())
	}
	s.files.Finish(300 * time.Millisecond)
	if _, err := s.files.load(s.Path, "Alex"); err == nil {
		t.Error("someone new came in")
	}
	if _, err := s.files.load(s.Path, "Steve"); err != nil {
		t.Error(err)
	}
	broken.Store(false)
	if err := s.files.Finish(5 * time.Second); err != nil {
		t.Error(err)
	}
	if _, err := s.files.load(s.Path, "Alex"); err != nil {
		t.Error(err)
	}
	stop(t, s)
}

// Unloading a world says whether everything was saved, and a short trouble does no harm.
func TestUnloadWithFailures(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	s.patience = 700 * time.Millisecond
	unload := func(w *World) error {
		gone := make(chan error, 2)
		if err := s.UnloadWorld(w, func(err error) { gone <- err }); err != nil {
			t.Fatal(err)
		}
		err := <-gone
		time.Sleep(20 * time.Millisecond)
		if len(gone) > 0 {
			t.Error("the result came twice")
		}
		return err
	}
	make := func(name string) (*World, string) {
		w, err := s.CreateWorld(name, "flat", "", 1)
		if err != nil {
			t.Fatal(err)
		}
		w.disk.Wait()
		w.Wait(func() { w.SetTime(4321) })
		return w, filepath.Join(w.storage.Path, "level.dat")
	}
	w, path := make("bad")
	obstruct(t, path)
	if err := unload(w); err == nil || !strings.Contains(err.Error(), "level.dat") {
		t.Error("the failure isn't reported:", err)
	}
	w, path = make("short")
	free := obstruct(t, path)
	time.AfterFunc(150*time.Millisecond, free)
	if err := unload(w); err != nil {
		t.Error("it would have worked at the second try:", err)
	}
	w, err := s.LoadWorld("short")
	if err != nil {
		t.Fatal(err)
	}
	w.Wait(func() {
		if w.Time() < 4321 || w.Time() > 4400 {
			t.Error("the time was lost:", w.Time())
		}
	})
	w, _ = make("good")
	if err := unload(w); err != nil {
		t.Error(err)
	}
}

// Chunks that couldn't be written are written later, with everything in them, and closing says if that didn't work.
func TestChunksSurviveFailures(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	s.patience = 300 * time.Millisecond
	w, err := s.CreateWorld("lost", "flat", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	at := world.BlockPos{X: 5, Y: 20, Z: 5}
	w.Wait(func() {
		w.SetBlock(at, block.Of("stone"))
		w.chunks[at.Chunk()].BiomesChanged = true
		w.storage.Close() // now every write fails, and it can't be opened again either
		if err := os.Rename(filepath.Join(w.storage.Path, "db"), filepath.Join(w.storage.Path, "gone")); err != nil {
			t.Error(err)
		}
		w.Save()
	})
	w.disk.Wait()
	w.Wait(func() {})
	w.Wait(func() {
		if c := w.chunks[at.Chunk()]; !c.BlocksChanged || !c.BiomesChanged || !c.OtherChanged || c.saving != 0 || c.Stored {
			t.Errorf("it isn't tried again: %v %v %v %d", c.BlocksChanged, c.BiomesChanged, c.OtherChanged, c.saving)
		}
	})
	gone := make(chan error, 1)
	if err := s.UnloadWorld(w, func(err error) { gone <- err }); err != nil {
		t.Fatal(err)
	}
	if err := <-gone; err == nil || !strings.Contains(err.Error(), "a chunk") {
		t.Error("the failure isn't reported:", err)
	}
}

// hang makes the disk hang: what is being written or read doesn't end until the function it returns is called.
func hang(t *testing.T, s *Server) (free func()) {
	t.Helper()
	hung := make(chan struct{})
	free = sync.OnceFunc(func() { close(hung) })
	t.Cleanup(free)
	var in sync.WaitGroup
	for range s.disk.limit {
		in.Add(1)
		s.disk.add(soon, func() { in.Done(); <-hung })
	}
	in.Wait()
	return free
}

// The server stops in time even if the disk hangs, whatever is waiting for it, and says what isn't saved.
func TestStopWithHangingDisk(t *testing.T) {
	var log strings.Builder
	var mu sync.Mutex
	s := start(t, t.TempDir())
	s.Log = slog.New(slog.NewTextHandler(writer(func(b []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return log.Write(b)
	}), nil))
	ws := worlds(t, s, 5)
	d, err := s.files.load(s.Path, "Steve")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range ws {
		w.disk.Wait()
		w.Wait(func() { w.SetBlock(world.BlockPos{X: 5, Y: 20, Z: 5}, block.Of("stone")) })
	}
	free := hang(t, s)
	s.files.Put(d.path, d.encode())
	s.patience = time.Second
	begin := time.Now()
	s.Stop()
	select {
	case <-s.Stopped():
	case <-time.After(20 * time.Second):
		t.Fatal("it doesn't stop")
	}
	if all := time.Since(begin); all < time.Second || all > 4*time.Second {
		t.Errorf("stopping took %v", all)
	}
	mu.Lock()
	said := log.String()
	log.Reset()
	mu.Unlock()
	for _, want := range []string{"steve.dat", "world=w1", "world=w4", keep.ErrUnfinished.Error()} {
		if !strings.Contains(strings.ToLower(said), want) {
			t.Errorf("the log doesn't have %q:\n%s", want, said)
		}
	}
	// If the process lives on, the files are closed when the disk works again, and what it was given is written.
	free()
	for _, w := range ws {
		for begin := time.Now(); ; time.Sleep(5 * time.Millisecond) {
			if !s.folderOpen(w.folder) {
				break
			} else if time.Since(begin) > 5*time.Second {
				t.Fatal(w.folder, "stays open")
			}
		}
	}
	if d, err := loadPlayerData(s.Path, "Steve"); err != nil || d.new {
		t.Error("the player's file wasn't written:", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if log.Len() > 0 {
		t.Error("later the log says:", log.String())
	}
}

type writer func([]byte) (int, error)

func (w writer) Write(b []byte) (int, error) { return w(b) }

// Unloading a world whose disk hangs ends too. What was given to the disk is written when it works again, and only then the world
// can be loaded.
func TestUnloadWithHangingDisk(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w, err := s.CreateWorld("slow", "flat", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	at := world.BlockPos{X: 5, Y: 20, Z: 5}
	w.disk.Wait()
	w.Wait(func() { w.SetBlock(at, block.Of("stone")) })
	free := hang(t, s)
	w.Wait(w.Save)
	s.patience = 500 * time.Millisecond
	gone := make(chan error, 2)
	begin := time.Now()
	if err := s.UnloadWorld(w, func(err error) { gone <- err }); err != nil {
		t.Fatal(err)
	}
	if err := <-gone; !errors.Is(err, keep.ErrUnfinished) {
		t.Error("the failure isn't reported:", err)
	}
	if all := time.Since(begin); all > 2*time.Second {
		t.Errorf("it took %v", all)
	}
	if _, err := s.LoadWorld("slow"); err == nil || !strings.Contains(err.Error(), "still being closed") {
		t.Fatal("it was loaded although the old one still writes:", err)
	}
	free()
	s.patience = defaultPatience
	for begin := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		if w, err = s.LoadWorld("slow"); err == nil {
			break
		} else if time.Since(begin) > 5*time.Second {
			t.Fatal(err)
		}
	}
	w.Wait(func() {
		if id := w.Block(at); id != block.Of("stone") {
			t.Error("what was given to the disk is lost:", id)
		}
	})
	if len(gone) > 0 {
		t.Error("the result came twice")
	}
}

// Closing a big world doesn't copy everything at once, and a slow disk gets the time it needs.
func TestClosingSlowly(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir)
	w, err := s.CreateWorld("big", "flat", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	s.maxWrites = 20
	s.patience = 400 * time.Millisecond
	at := func(i int) world.BlockPos { return world.BlockPos{X: int32(i%20) * 16, Y: 20, Z: int32(i/20) * 16} }
	const chunks = 300
	w.Wait(func() {
		for i := range chunks {
			w.SetBlock(at(i), block.Of("stone"))
		}
	})
	w.disk.Wait()
	slow, most := atomic.Bool{}, 0
	slow.Store(true)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for slow.Load() { // half of the time the disk does something else
			w.writes.add(func() { time.Sleep(5 * time.Millisecond) })
			most = max(most, w.disk.left())
			time.Sleep(10 * time.Millisecond)
		}
	}()
	gone := make(chan error, 1)
	if err := s.UnloadWorld(w, func(err error) { gone <- err }); err != nil {
		t.Fatal(err)
	}
	if err := <-gone; err != nil {
		t.Error(err)
	}
	slow.Store(false)
	<-done
	if most > s.maxWrites+3 {
		t.Errorf("%d writes waited at once", most)
	}
	if w, err = s.LoadWorld("big"); err != nil {
		t.Fatal(err)
	}
	w.Wait(func() {
		for i := range chunks {
			if w.Block(at(i)) != block.Of("stone") {
				t.Fatalf("chunk %d is lost", i)
			}
		}
	})
	stop(t, s)
}

// What the status says about saving.
func TestSavingStatus(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	s.defaultWorld.disk.Wait()
	s.files.Finish(5 * time.Second)
	if got := s.savingLine(); got != "nothing waits for the disk" {
		t.Error(got)
	}
	free := hang(t, s)
	s.files.Put(filepath.Join(s.Path, "players", "steve.dat"), make([]byte, 3000))
	if got := s.savingLine(); !strings.HasPrefix(got, "1 files of players wait (4 KiB, up to ") {
		t.Error(got)
	}
	s.files.Budget.Limit = 3000
	if _, err := s.files.load(s.Path, "Alex"); err == nil || !strings.Contains(s.savingLine(), "nobody new can join") {
		t.Error("someone new can come in:", s.savingLine())
	}
	free()
	if err := s.files.Finish(5 * time.Second); err != nil {
		t.Error(err)
	}
	if _, err := s.files.load(s.Path, "Alex"); err != nil {
		t.Error(err)
	}
}
