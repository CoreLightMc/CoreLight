// Package keep writes files in the background and loses nothing if that fails: what couldn't be written stays in memory and is
// tried again until it works.
package keep

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	first = 100 * time.Millisecond // before the second try
	// Most is the longest time between two tries.
	Most  = 30 * time.Second
	quick = 250 * time.Millisecond // between two tries while Finish waits
)

// Files are files that are to be written. Only the newest content of each one counts. The fields must be set before anything else
// is used.
type Files struct {
	// Run has work done in the background, soon.
	Run func(func())
	// Write writes a file, or deletes it if there's no data. It's never called for the same file twice at the same time.
	Write func(name string, data []byte) error
	// Report is told when writing begins to fail, now and then while it goes on, and with n == 0 when everything is written after all.
	// n is how many files couldn't be written, and name and err are about the last one of them.
	Report func(n int, name string, err error)

	mu      sync.Mutex
	waiting map[string]*file
	failing int
	name    string // of the last one that failed
	err     error
	delay   time.Duration
	timer   *time.Timer // for the next try, or nil
	hurry   int         // how many wait in Finish
}

type file struct {
	data    []byte // nil to delete it
	version uint64
	running bool
	failing bool
}

// Put has a file written, or deleted if data is nil. It never waits. data must not be changed any more.
func (k *Files) Put(name string, data []byte) {
	k.mu.Lock()
	f := k.waiting[name]
	if f == nil {
		f = &file{}
		if k.waiting == nil {
			k.waiting = map[string]*file{}
		}
		k.waiting[name] = f
	}
	f.data = data
	f.version++
	start := !f.running && !f.failing // or else its turn comes anyway
	f.running = f.running || start
	k.mu.Unlock()
	if start {
		k.Run(func() { k.write(name, f) })
	}
}

// Get returns what is to be written to a file. ok is false if nothing is, so that the disk has the newest content.
func (k *Files) Get(name string) (data []byte, ok bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if f := k.waiting[name]; f != nil {
		return f.data, true
	}
	return nil, false
}

// Each calls f for all files that wait. f must not use the Files.
func (k *Files) Each(f func(name string, data []byte)) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for name, x := range k.waiting {
		f(name, x.data)
	}
}

// Count returns how many files wait, and how many of them couldn't be written so far.
func (k *Files) Count() (waiting, failing int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.waiting), k.failing
}

func (k *Files) write(name string, f *file) {
	for {
		k.mu.Lock()
		data, version := f.data, f.version
		k.mu.Unlock()
		err := k.try(name, data)
		k.mu.Lock()
		if err != nil {
			k.name, k.err = name, err
			f.running = false
			begins := k.failing == 0
			if !f.failing {
				f.failing = true
				k.failing++
			}
			k.plan()
			k.mu.Unlock()
			if begins {
				k.Report(1, name, err)
			}
			return
		}
		works := false
		if f.failing {
			f.failing = false
			k.failing--
			if works = k.failing == 0; works {
				k.delay, k.name, k.err = 0, "", nil
			}
		}
		done := f.version == version // or else there is something newer
		if done {
			delete(k.waiting, name)
		}
		k.mu.Unlock()
		if works {
			k.Report(0, "", nil)
		}
		if done {
			return
		}
	}
}

func (k *Files) try(name string, data []byte) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("it crashed: %v", r)
		}
	}()
	return k.Write(name, data)
}

// plan sets the time of the next try, one for all files. k.mu is locked.
func (k *Files) plan() {
	if k.timer != nil || k.failing == 0 {
		return
	}
	k.delay = min(max(2*k.delay, first), Most)
	wait := k.delay
	if k.hurry > 0 {
		wait = min(wait, quick)
	}
	k.timer = time.AfterFunc(wait, k.again)
}

func (k *Files) again() {
	k.mu.Lock()
	k.timer = nil
	again := map[string]*file{}
	for name, f := range k.waiting {
		if f.failing && !f.running {
			f.running = true
			again[name] = f
		}
	}
	n, name, err, long := k.failing, k.name, k.err, k.delay >= Most
	k.mu.Unlock()
	if n > 0 && long {
		k.Report(n, name, err)
	}
	for name, f := range again {
		k.Run(func() { k.write(name, f) })
	}
}

// Finish waits until everything is written. If the rest still can't be written after the given time, it gives up and returns an
// error that names the files.
func (k *Files) Finish(patience time.Duration) error {
	k.mu.Lock()
	k.hurry++
	if k.timer != nil && k.timer.Stop() {
		k.timer = nil
		k.plan()
	}
	k.mu.Unlock()
	defer func() {
		k.mu.Lock()
		k.hurry--
		k.mu.Unlock()
	}()
	for begin := time.Now(); ; time.Sleep(2 * time.Millisecond) {
		k.mu.Lock()
		n := len(k.waiting)
		if n == 0 {
			k.mu.Unlock()
			return nil
		}
		if n == k.failing && time.Since(begin) >= patience {
			defer k.mu.Unlock()
			var names []string
			for name := range k.waiting {
				if names = append(names, name); len(names) == 10 && n > 10 {
					names = append(names, fmt.Sprintf("and %d more", n-10))
					break
				}
			}
			return fmt.Errorf("%d not written (%s): %w", n, strings.Join(names, ", "), k.err)
		}
		k.mu.Unlock()
	}
}
