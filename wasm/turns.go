package wasm

import (
	"errors"
	"sync"
	"time"
)

// Caller is someone who calls plugins and only does one thing at a time, such as the loop of a world.
type Caller struct {
	Name  string // for whoever has to wait for this one; it must not change
	waits *turn  // what it waits for
}

// turn lets one Caller at a time into a plugin, because a module can't do two things at once.
//
// Plugins can cause events that go to other plugins. So the world A may be in plugin P and need plugin Q while the world B is in Q
// and needs P. With locks both would wait forever. But A can't go on in P before B is out of Q, so nothing is in the way of B using
// P in the meantime: its call lies on top of A's and is over before A comes back. That's the rule: a plugin is free if nobody is in
// it, or if the one who is in it waits for the caller, maybe through others.
type turn struct {
	in []*Caller // the last one is on top
}

var turns struct {
	sync.Mutex
	free    sync.Cond
	waiting int
}

func init() { turns.free.L = &turns.Mutex }

// ErrBusy is returned if a plugin was busy for too long.
var ErrBusy = errors.New("the plugin is busy")

// mostWait is longer than anything in a plugin may take. It only counts if there's a mistake.
const mostWait = 15 * time.Second

// try is take if that's possible at once. If not, it returns the name of the one that is in the way.
func (t *turn) try(c *Caller) (in string, ok bool) {
	turns.Lock()
	defer turns.Unlock()
	if t.freeFor(c) {
		t.in = append(t.in, c)
		return "", true
	}
	for range 1000 { // the last one in the row is the one that does something
		if len(t.in) == 0 {
			break
		}
		top := t.in[len(t.in)-1]
		in = top.Name
		if top.waits == nil {
			break
		}
		t = top.waits
	}
	return in, false
}

func (t *turn) take(c *Caller) error {
	turns.Lock()
	defer turns.Unlock()
	if t.freeFor(c) {
		t.in = append(t.in, c)
		return nil
	}
	late := time.Now().Add(mostWait)
	alarm := time.AfterFunc(mostWait, func() {
		turns.Lock()
		turns.free.Broadcast()
		turns.Unlock()
	})
	defer alarm.Stop()
	c.waits = t
	turns.waiting++
	defer func() { c.waits = nil; turns.waiting-- }()
	for !t.freeFor(c) {
		if !time.Now().Before(late) {
			return ErrBusy
		}
		turns.free.Wait()
	}
	t.in = append(t.in, c)
	return nil
}

func (t *turn) freeFor(c *Caller) bool {
	for n := range 1000 { // there are never so many, but this must not hang
		if len(t.in) == 0 {
			return n == 0 // else the one who waits for it hasn't noticed yet, and will go on at any moment
		}
		top := t.in[len(t.in)-1]
		if top == c {
			return true
		}
		if top.waits == nil {
			return false
		}
		t = top.waits
	}
	return false
}

func (t *turn) leave() {
	turns.Lock()
	t.in[len(t.in)-1] = nil
	t.in = t.in[:len(t.in)-1]
	wake := turns.waiting > 0
	turns.Unlock()
	if wake {
		turns.free.Broadcast()
	}
}
