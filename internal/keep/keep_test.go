package keep

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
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

// Without Finish the tries get rarer, all files share them, and it works by itself when the disk does.
func TestTriesGetRarer(t *testing.T) {
	d := &disk{files: map[string]string{}, broken: true}
	k := files(d, nil)
	for i := range 50 {
		k.Put(fmt.Sprint(i), []byte("x"))
	}
	time.Sleep(900 * time.Millisecond) // at 0, 100, 300 and 700 ms
	d.mu.Lock()
	if d.tries < 100 || d.tries > 250 {
		t.Errorf("%d tries for 50 files", d.tries)
	}
	d.mu.Unlock()
	d.set(false)
	for begin := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		if w, _ := k.Count(); w == 0 {
			break
		} else if time.Since(begin) > 5*time.Second {
			t.Fatalf("%d files still wait", w)
		}
	}
	if len(d.files) != 50 {
		t.Error(len(d.files))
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
	if err := k.Finish(0); err == nil || !strings.Contains(err.Error(), "1 not written (bad)") {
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
