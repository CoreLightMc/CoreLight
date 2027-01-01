// Package keep writes files in the background and loses nothing if that fails: what couldn't be written stays in memory and is
// tried again until it works.
package keep

import (
	"container/heap"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	first = 100 * time.Millisecond // before the second try
	// Most is the longest time between two tries of a file, apart from a quarter more or less, so that they spread out.
	Most  = 30 * time.Second
	quick = 250 * time.Millisecond // between two tries while Finish waits

	// Retries is how many files are tried again at the same time. New content doesn't wait for more than these.
	Retries = 8

	overhead = 512 // about what a waiting file needs besides its name and content
)

var (
	// ErrUnfinished is the error for files that were still being written, or waited for that, when the time was up. They may reach
	// the disk later, or not.
	ErrUnfinished = errors.New("writing didn't finish in time")
	// ErrFull is the error of Offer.
	ErrFull = errors.New("too much is waiting to be written already")
)

// Budget limits the memory that waiting files take. Several Files can share one.
type Budget struct {
	Limit int64 // in bytes

	used atomic.Int64
}

// Used is how many bytes wait, with what is being written and something for the bookkeeping.
func (b *Budget) Used() int64 { return b.used.Load() }

// Full tells whether nothing more should be accepted.
func (b *Budget) Full() bool { return b.used.Load() >= b.Limit }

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
	// Budget is what these files have to do with, together with others. Share is how much of it they may take alone.
	Budget *Budget
	Share  int64
	// Moved may tell when something else was written last that uses the same disk, so that Finish doesn't take a slow disk for one
	// that hangs.
	Moved func() time.Time

	mu      sync.Mutex
	waiting map[string]*file
	used    int64
	failed  queue // those that wait for the next try
	failing int
	trying  int    // how many are being tried again
	name    string // of the last one that failed
	err     error
	told    time.Time // when Report was called last
	moved   time.Time // when a file was written last
	timer   *time.Timer
	hurry   int           // how many wait in Finish
	empty   chan struct{} // closed when nothing waits any more, if somebody wants to know
	stopped bool
}

type file struct {
	name    string
	data    []byte // nil to delete it
	size    int64  // what data is charged with
	version uint64
	writing uint64 // the version that is being written, or 0
	old     int64  // what is charged for the data that is being written, if there's something newer
	since   time.Time
	running bool // it's being written or will be soon
	failing bool
	held    int  // how many wait for something else first, see Hold
	parked  bool // it waits for that, and nothing else will start it
	tries   int  // that failed, one after the other
	next    time.Time
}

// Put has a file written, or deleted if data is nil. It never waits and never refuses, even if the budget is used up. data must not
// be changed any more.
func (k *Files) Put(name string, data []byte) { k.put(name, data, true, false) }

// Hold is Put, but the file isn't written before release is called, which must happen once. Get returns the new content at once, and
// newer content has to wait as well.
func (k *Files) Hold(name string, data []byte) (release func()) {
	k.put(name, data, true, true)
	return func() {
		k.mu.Lock()
		f := k.waiting[name] // it can't be gone
		f.held--
		start := f.held == 0 && f.parked
		if start {
			f.parked, f.running = false, true
		}
		k.mu.Unlock()
		if start {
			k.Run(func() { k.write(f, false) })
		}
	}
}

// Offer is Put, but if the budget is used up, it changes nothing and returns ErrFull. What is smaller than the content that it
// replaces is always accepted.
func (k *Files) Offer(name string, data []byte) error {
	if !k.put(name, data, false, false) {
		return ErrFull
	}
	return nil
}

func (k *Files) put(name string, data []byte, always, hold bool) bool {
	k.mu.Lock()
	f := k.waiting[name]
	size := int64(cap(data)+len(name)) + overhead
	var back int64 // what the old content gives back
	if f != nil && f.writing != f.version {
		back = f.size
	}
	if !k.charge(size-back, always) {
		k.mu.Unlock()
		return false
	}
	if f == nil {
		f = &file{name: name, since: time.Now()}
		if k.waiting == nil {
			k.waiting = map[string]*file{}
		}
		k.waiting[name] = f
	} else if back == 0 {
		f.old = f.size // it's in use until the writing ends
	}
	f.data, f.size = data, size
	f.version++
	if hold {
		f.held++
	}
	start := !f.running && !f.failing && !f.parked // or else its turn comes anyway
	if start && f.held > 0 {
		f.parked, start = true, false
	}
	f.running = f.running || start
	k.mu.Unlock()
	if start {
		k.Run(func() { k.write(f, false) })
	}
	return true
}

// charge takes n bytes of the budget, or gives them back. k.mu is locked.
func (k *Files) charge(n int64, always bool) bool {
	if k.Budget != nil {
		all := k.Budget.used.Add(n)
		if n > 0 && !always && (all > k.Budget.Limit || k.Share > 0 && k.used+n > k.Share) {
			k.Budget.used.Add(-n)
			return false
		}
	}
	k.used += n
	return true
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

// State is how things are.
type State struct {
	Waiting, Failing int
	Bytes            int64
	Oldest           time.Duration // for how long the oldest one has been waiting
	Err              error         // why the last one failed, if some do
}

// State looks at all files that wait, so it's not for every tick.
func (k *Files) State() State {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := State{Waiting: len(k.waiting), Failing: k.failing, Bytes: k.used, Err: k.err}
	for _, f := range k.waiting {
		s.Oldest = max(s.Oldest, time.Since(f.since))
	}
	return s
}

func (k *Files) write(f *file, again bool) {
	for {
		k.mu.Lock()
		if f.held > 0 {
			f.running, f.parked = false, true
			if again {
				k.trying--
			}
			k.plan()
			k.mu.Unlock()
			return
		}
		data, version := f.data, f.version
		f.writing = version
		k.mu.Unlock()
		err := k.try(f.name, data)
		k.mu.Lock()
		f.writing = 0
		k.charge(-f.old, true)
		f.old = 0
		retried := again
		if again {
			again = false
			k.trying--
		}
		if err != nil {
			k.failure(f, err)
			return
		}
		k.moved = time.Now()
		works := false
		if f.failing {
			f.failing, f.tries = false, 0
			k.failing--
			if works = k.failing == 0; works {
				k.name, k.err = "", nil
			}
		}
		done := f.version == version // or else there is something newer
		if done {
			delete(k.waiting, f.name)
			k.charge(-f.size, true)
			if len(k.waiting) == 0 && k.empty != nil {
				close(k.empty)
				k.empty = nil
			}
		}
		var more []*file
		if retried { // what made them fail is over, it seems, so the others needn't wait for their time
			more = k.take(2, true)
		}
		k.plan()
		k.mu.Unlock()
		if works {
			k.Report(0, "", nil)
		}
		k.start(more)
		if done {
			return
		}
	}
}

// failure is called with k.mu locked, and unlocks it.
func (k *Files) failure(f *file, err error) {
	k.name, k.err = f.name, err
	f.running = false
	if !f.failing {
		f.failing = true
		k.failing++
	}
	wait := min(first<<min(f.tries, 20), Most)
	f.tries++
	wait = time.Duration(float64(wait) * (0.75 + rand.Float64()/2))
	if k.hurry > 0 {
		wait = min(wait, quick)
	}
	f.next = time.Now().Add(wait)
	heap.Push(&k.failed, f)
	n, tell := k.failing, k.told.IsZero() || k.failing == 1 && f.tries == 1 || time.Since(k.told) >= Most
	if tell {
		k.told = time.Now()
	}
	k.plan()
	k.mu.Unlock()
	if tell {
		k.Report(n, f.name, err)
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

// take returns up to n files that are to be tried again now. k.mu is locked.
func (k *Files) take(n int, early bool) (out []*file) {
	for now := time.Now(); len(out) < n && k.trying < Retries && len(k.failed) > 0 && !k.stopped; {
		if !early && k.failed[0].next.After(now) {
			break
		}
		f := heap.Pop(&k.failed).(*file)
		f.running = true
		k.trying++
		out = append(out, f)
	}
	return out
}

func (k *Files) start(files []*file) {
	for _, f := range files {
		k.Run(func() { k.write(f, true) })
	}
}

// plan sets the time of the next try, with one timer for all files. k.mu is locked.
func (k *Files) plan() {
	if len(k.failed) == 0 || k.trying >= Retries || k.stopped {
		return // who ends a try plans again
	}
	wait := max(0, time.Until(k.failed[0].next))
	if k.timer == nil {
		k.timer = time.AfterFunc(wait, k.again)
	} else {
		k.timer.Reset(wait)
	}
}

func (k *Files) again() {
	k.mu.Lock()
	more := k.take(Retries, false)
	k.plan()
	k.mu.Unlock()
	k.start(more)
}

// Finish waits until everything is written. It gives up when nothing at all was written for the given time, whether the disk
// returns errors, hangs, or never gets to it, and returns an error that names files. A slow disk that gets on is waited for. What
// wasn't written goes on waiting and is tried again, so Finish can be called again.
func (k *Files) Finish(patience time.Duration) error {
	k.mu.Lock()
	k.hurry++
	for _, f := range k.failed {
		f.next = time.Now()
	}
	k.plan()
	k.mu.Unlock()
	defer func() {
		k.mu.Lock()
		k.hurry--
		k.mu.Unlock()
	}()
	begin := time.Now()
	timer := time.NewTimer(patience)
	defer timer.Stop()
	for {
		k.mu.Lock()
		if len(k.waiting) == 0 {
			k.mu.Unlock()
			return nil
		}
		last := begin
		if k.moved.After(last) {
			last = k.moved
		}
		if k.Moved != nil {
			if t := k.Moved(); t.After(last) {
				last = t
			}
		}
		rest := patience - time.Since(last)
		if rest <= 0 {
			defer k.mu.Unlock()
			return k.unfinished()
		}
		if k.empty == nil {
			k.empty = make(chan struct{})
		}
		empty := k.empty
		k.mu.Unlock()
		timer.Reset(rest)
		select {
		case <-empty:
		case <-timer.C:
		}
	}
}

func (k *Files) unfinished() error {
	n := len(k.waiting)
	var names []string
	var oldest time.Duration
	open := 0 // how many haven't failed, so nobody knows what becomes of them
	for name, f := range k.waiting {
		if len(names) < 10 {
			names = append(names, name)
		}
		if !f.failing {
			open++
			oldest = max(oldest, time.Since(f.since))
		}
	}
	if n > 10 {
		names = append(names, fmt.Sprintf("and %d more", n-10))
	}
	list := strings.Join(names, ", ")
	if open == 0 {
		return fmt.Errorf("%d not written (%s): %w", n, list, k.err)
	}
	err := fmt.Errorf("%d not written (%s), %d of them without an answer from the disk for up to %v: %w", n, list, open, oldest.Round(time.Millisecond), ErrUnfinished)
	if k.err != nil {
		err = fmt.Errorf("%w; %d failed: %w", err, n-open, k.err)
	}
	return err
}

// Stop ends the tries, when nobody can use the files any more. What is being written still ends.
func (k *Files) Stop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.stopped = true
	if k.timer != nil {
		k.timer.Stop()
	}
}

// queue has the file first whose next try comes first.
type queue []*file

func (q queue) Len() int           { return len(q) }
func (q queue) Less(i, j int) bool { return q[i].next.Before(q[j].next) }
func (q queue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(f any)        { *q = append(*q, f.(*file)) }
func (q *queue) Pop() any {
	n := len(*q) - 1
	f := (*q)[n]
	(*q)[n] = nil
	*q = (*q)[:n]
	return f
}
