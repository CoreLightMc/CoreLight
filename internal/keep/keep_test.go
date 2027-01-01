package keep

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// disk is one that can fail.
type disk struct {
	mu     sync.Mutex
	files  map[string]string
	broken bool
	tries  int
}

func (d *disk) write(name string, data []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tries++
	if d.broken {
		return errors.New("the disk is full")
	}
	if data == nil {
		delete(d.files, name)
	} else {
		d.files[name] = string(data)
	}
	return nil
}

func (d *disk) set(broken bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.broken = broken
}

func files(d *disk, report func(n int, name string, err error)) *Files {
	if report == nil {
		report = func(int, string, error) {}
	}
	return &Files{Run: func(f func()) { go f() }, Write: d.write, Report: report}
}

func TestFailing(t *testing.T) {
	d := &disk{files: map[string]string{"old": "1", "gone": "1"}, broken: true}
	var mu sync.Mutex
	var said []int
	k := files(d, func(n int, _ string, err error) {
		mu.Lock()
		defer mu.Unlock()
		said = append(said, n)
		if (n == 0) != (err == nil) {
			t.Error(n, err)
		}
	})
	k.Put("old", []byte("2"))
	k.Put("new", []byte("a"))
	k.Put("gone", nil)
	err := k.Finish(600 * time.Millisecond) // longer than the tries that there were in former versions
	if err == nil || !strings.Contains(err.Error(), "3 not written") || !strings.Contains(err.Error(), "the disk is full") {
		t.Fatal(err)
	}
	if b, ok := k.Get("old"); !ok || string(b) != "2" {
		t.Errorf("%q %v", b, ok)
	}
	if b, ok := k.Get("gone"); !ok || b != nil {
		t.Errorf("%q %v", b, ok)
	}
	k.Put("old", []byte("3")) // the newest counts
	if w, f := k.Count(); w != 3 || f != 3 {
		t.Error(w, f)
	}
	d.set(false)
	if err := k.Finish(time.Second); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(d.files) != "map[new:a old:3]" {
		t.Error(d.files)
	}
	if w, f := k.Count(); w != 0 || f != 0 {
		t.Error(w, f)
	}
	mu.Lock()
	defer mu.Unlock()
	if fmt.Sprint(said) != "[1 0]" {
		t.Error("reports:", said)
	}
}

// Without Finish the tries get rarer, and it works by itself when the disk does. Never are there many tries at once.
func TestTriesGetRarer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &disk{files: map[string]string{}, broken: true}
		var now, most atomic.Int32
		k := files(d, nil)
		k.Write = func(name string, data []byte) error {
			if n := now.Add(1); n > most.Load() {
				most.Store(n)
			}
			time.Sleep(time.Millisecond)
			defer now.Add(-1)
			return d.write(name, data)
		}
		for i := range 1000 {
			k.Put(fmt.Sprint(i), []byte("x"))
		}
		tries := func(wait time.Duration) int {
			d.mu.Lock()
			before := d.tries
			d.mu.Unlock()
			time.Sleep(wait)
			d.mu.Lock()
			defer d.mu.Unlock()
			return d.tries - before
		}
		time.Sleep(10 * time.Millisecond)
		most.Store(0)
		if n := tries(3 * time.Second); n < 3000 || n > 6000 {
			t.Errorf("%d tries for 1000 files in the first 3 seconds", n)
		}
		time.Sleep(5 * time.Minute)
		if n := tries(5 * time.Minute); n < 8000 || n > 14000 {
			t.Errorf("%d tries for 1000 files in 5 minutes", n)
		}
		if n := most.Load(); n > Retries {
			t.Errorf("%d tries at once", n)
		}
		d.set(false)
		begin := time.Now()
		for w, _ := k.Count(); w > 0; w, _ = k.Count() {
			time.Sleep(time.Millisecond)
		}
		if all := time.Since(begin); all > 2*time.Second {
			t.Errorf("it took %v to write them when the disk worked again", all)
		}
		if n := tries(time.Hour); n != 0 || len(d.files) != 1000 {
			t.Errorf("%d tries without anything to do, %d files", n, len(d.files))
		}
	})
}

// A file that never works doesn't keep others from being written, neither new ones nor those that failed for a while.
func TestNoStarving(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &disk{files: map[string]string{}, broken: true}
		k := files(d, nil)
		bad := 0
		k.Write = func(name string, data []byte) error {
			if strings.HasPrefix(name, "bad") {
				bad++
				return errors.New("never")
			}
			return d.write(name, data)
		}
		k.Run = func(f func()) { f() }
		for i := range 5 * Retries {
			k.Put(fmt.Sprint("bad", i), nil)
		}
		for i := range 100 {
			k.Put(fmt.Sprint(i), []byte("x"))
		}
		time.Sleep(2 * time.Minute)
		d.set(false)
		k.Put("new", []byte("x"))
		synctest.Wait()
		if d.files["new"] != "x" {
			t.Error("a new file had to wait")
		}
		time.Sleep(Most * 5 / 4)
		synctest.Wait()
		if len(d.files) != 101 {
			t.Errorf("only %d files are written", len(d.files))
		}
		synctest.Wait()
		bad = 0
		for range 1000 { // healthy files don't have the bad ones tried all the time
			k.Put("new", []byte("y"))
		}
		synctest.Wait()
		if bad > 0 {
			t.Errorf("%d tries of bad files", bad)
		}
		k.Stop()
		time.Sleep(time.Hour)
		synctest.Wait()
		if bad > 0 {
			t.Errorf("%d tries after the end", bad)
		}
	})
}

// The disk may hang instead of failing. Nobody waits for it for ever, and nothing is lost if it comes back.
func TestHanging(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &disk{files: map[string]string{}}
		k := files(d, nil)
		free := make(chan struct{})
		k.Write = func(name string, data []byte) error {
			if name == "hangs" && string(data) == "1" {
				<-free
			} else if name == "fails" && free != nil {
				return errors.New("no")
			}
			return d.write(name, data)
		}
		k.Put("hangs", []byte("1"))
		k.Put("fails", []byte("1"))
		k.Put("works", []byte("1"))
		for range 20 { // and several at once
			begin := time.Now()
			var all sync.WaitGroup
			for i := range 3 {
				all.Go(func() {
					patience := time.Duration(i+1) * time.Second
					err := k.Finish(patience)
					if all := time.Since(begin); all < patience || all > patience+10*time.Millisecond {
						t.Errorf("it gave up after %v instead of %v", all, patience)
					}
					if !errors.Is(err, ErrUnfinished) || !strings.Contains(err.Error(), "2 not written") || !strings.Contains(err.Error(), "1 failed: no") {
						t.Error(err)
					}
				})
			}
			all.Wait()
		}
		if d.files["works"] != "1" {
			t.Error("one that works had to wait")
		}
		k.Put("hangs", []byte("2"))
		close(free)
		synctest.Wait()
		free = nil
		if err := k.Finish(time.Second); err != nil || fmt.Sprint(d.files) != "map[fails:1 hangs:2 works:1]" {
			t.Error(err, d.files)
		}
	})
}

// A slow disk gets the time it needs, as long as it gets on, also with other things than these files.
func TestSlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &disk{files: map[string]string{}}
		one := make(chan struct{}, 1)
		k := files(d, nil)
		k.Write = func(name string, data []byte) error {
			one <- struct{}{}
			defer func() { <-one }()
			time.Sleep(900 * time.Millisecond)
			return d.write(name, data)
		}
		other := time.Now().Add(5 * time.Second)
		k.Moved = func() time.Time {
			if now := time.Now(); now.Before(other) {
				return now
			}
			return other
		}
		one <- struct{}{}
		time.AfterFunc(5500*time.Millisecond, func() { <-one })
		for i := range 50 {
			k.Put(fmt.Sprint(i), []byte("x"))
		}
		if err := k.Finish(time.Second + 500*time.Millisecond); err != nil || len(d.files) != 50 {
			t.Error(err, len(d.files))
		}
	})
}

// What waits is counted rightly, also what is being written while there's something newer, and the limit holds.
func TestBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &disk{files: map[string]string{}}
		b := &Budget{Limit: 100_000}
		free := make(chan struct{})
		k, l := files(d, nil), files(d, nil)
		for _, k := range []*Files{k, l} {
			k.Budget, k.Share = b, 60_000
			k.Write = func(name string, data []byte) error { <-free; return d.write(name, data) }
		}
		used := func(n int64) {
			t.Helper()
			synctest.Wait()
			if b.Used() != n || k.State().Bytes+l.State().Bytes != n {
				t.Errorf("%d bytes are used, %d and %d, not %d", b.Used(), k.State().Bytes, l.State().Bytes, n)
			}
		}
		offer := func(k *Files, name string, n int, want error) {
			t.Helper()
			synctest.Wait()
			if err := k.Offer(name, make([]byte, n, n+10)); err != want {
				t.Errorf("%s with %d bytes: %v", name, n, err)
			}
		}
		const each = overhead + 10 + 1
		offer(k, "a", 200_000, ErrFull)
		used(0)
		offer(k, "a", 30_000, nil)
		used(30_000 + each)
		offer(k, "a", 20_000, nil) // the first is being written
		used(50_000 + 2*each)
		offer(k, "a", 25_000, nil)
		used(55_000 + 2*each)
		offer(k, "b", 10_000, ErrFull) // for one alone
		offer(k, "a", 35_000, ErrFull)
		if data, _ := k.Get("a"); len(data) != 25_000 {
			t.Error("the last one that was accepted is gone")
		}
		offer(l, "a", 40_000, nil)
		offer(l, "b", 10_000, ErrFull) // for both
		offer(l, "b", 0, nil)
		used(95_000 + 4*each)
		k.Put("c", make([]byte, 50_000)) // must be kept in any case
		if !b.Full() {
			t.Error("it isn't full")
		}
		offer(k, "a", 24_000, nil)
		close(free)
		synctest.Wait()
		used(0)
		if len(d.files["a"]) == 0 || len(d.files["c"]) != 50_000 {
			t.Error("something is missing")
		}
	})
	// Many at once, and a disk that fails now and then.
	d := &disk{files: map[string]string{}}
	b := &Budget{Limit: 50_000}
	k := files(d, nil)
	k.Budget = b
	var all sync.WaitGroup
	var over atomic.Int64
	last := make([]string, 8)
	for f := range last {
		all.Go(func() {
			for i := range 2000 {
				d.set(i%5 == 0)
				data := bytes.Repeat([]byte{byte('a' + i%26)}, 1+i*7%15_000)
				if i%50 == 0 {
					data = nil
				}
				if k.Offer(fmt.Sprint(f), data) == nil {
					last[f] = string(data)
				}
				if n := b.Used(); n > b.Limit+8*20_000 { // Used may see an attempt for a moment
					over.Store(n)
				}
			}
		})
	}
	all.Wait()
	d.set(false)
	if err := k.Finish(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	for f := range last {
		if d.files[fmt.Sprint(f)] != last[f] {
			t.Errorf("file %d isn't what was accepted last", f)
		}
	}
	if b.Used() != 0 || k.State() != (State{}) || over.Load() > 0 {
		t.Error(b.Used(), k.State(), over.Load())
	}
}

// One file that can't be written doesn't hold up the others, and crashing counts as failing.
func TestOneBadFile(t *testing.T) {
	var good atomic.Int32
	k := &Files{Run: func(f func()) { go f() }, Report: func(int, string, error) {}, Write: func(name string, _ []byte) error {
		if name == "bad" {
			panic("oh")
		}
		good.Add(1)
		return nil
	}}
	k.Put("bad", nil)
	for i := range 20 {
		k.Put(fmt.Sprint(i), nil)
	}
	if err := k.Finish(300 * time.Millisecond); err == nil || !strings.Contains(err.Error(), "1 not written (bad)") {
		t.Error(err)
	}
	if good.Load() != 20 {
		t.Error(good.Load())
	}
}

// What is written last is what was put last, however the two meet.
func TestNewestWins(t *testing.T) {
	d := &disk{files: map[string]string{}}
	k := files(d, nil)
	var wait sync.WaitGroup
	for f := range 8 {
		wait.Go(func() {
			for i := range 500 {
				d.set(i%7 == 0)
				k.Put(fmt.Sprint(f), fmt.Append(nil, i))
			}
		})
	}
	wait.Wait()
	d.set(false)
	if err := k.Finish(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	for f := range 8 {
		if d.files[fmt.Sprint(f)] != "499" {
			t.Error(f, d.files[fmt.Sprint(f)])
		}
	}
}

// What is held isn't written before it may be, whatever else happens to the file, but it's there to read.
func TestHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &disk{files: map[string]string{}}
		k := files(d, nil)
		on := func(want string) {
			t.Helper()
			synctest.Wait()
			d.mu.Lock()
			defer d.mu.Unlock()
			if d.files["a"] != want {
				t.Errorf("the disk has %q, not %q", d.files["a"], want)
			}
		}
		one := k.Hold("a", []byte("1"))
		two := k.Hold("a", []byte("2"))
		k.Put("a", []byte("3"))
		if b, ok := k.Get("a"); !ok || string(b) != "3" {
			t.Errorf("%q %v", b, ok)
		}
		on("")
		two()
		on("")
		one()
		on("3")
		if n, _ := k.Count(); n != 0 {
			t.Errorf("%d are left", n)
		}
		d.set(true) // held while it's waiting for the next try
		k.Put("a", []byte("4"))
		synctest.Wait()
		free := k.Hold("a", []byte("5"))
		d.set(false)
		time.Sleep(time.Minute)
		on("3")
		if err := k.Finish(time.Second); !errors.Is(err, ErrUnfinished) && err == nil {
			t.Error("finished with a file that is held")
		}
		free()
		on("5")
		if err := k.Finish(time.Second); err != nil {
			t.Error(err)
		}
		if n, failing := k.Count(); n+failing != 0 {
			t.Error(n, failing)
		}
	})
}
