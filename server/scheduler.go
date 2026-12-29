package server

import (
	"errors"
	"slices"
	"sync/atomic"
	"time"
)

// Task is something a plugin has planned. It runs in the server's loop; use Player.Do and World.Do in it to work with those.
type Task struct {
	ctx    *Context
	next   int64
	period int64
	run    func()
	done   atomic.Bool
}

// Cancel stops the task from running (again).
func (t *Task) Cancel() { t.done.Store(true) }

// TicksPerSecond is how often the server does its work.
const TicksPerSecond = 20

// Later runs f once after a number of ticks.
func (c *Context) Later(ticks int64, f func()) *Task { return c.schedule(ticks, 0, f) }

// Every runs f again and again, with a number of ticks between.
func (c *Context) Every(ticks int64, f func()) *Task { return c.schedule(ticks, max(1, ticks), f) }

// Place is where code can run: a Player, a World or the Server.
type Place interface{ Do(func()) bool }

// LaterFor is Later for work with a player or world: f runs in the right loop, wherever the player is by then. If the
// player has left or the world is closed, f doesn't run.
func (c *Context) LaterFor(at Place, ticks int64, f func()) *Task {
	return c.Later(ticks, func() { at.Do(c.guarded(f)) })
}

// EveryFor is Every for work with a player or world. It ends by itself when the player leaves or the world is closed.
func (c *Context) EveryFor(at Place, ticks int64, f func()) *Task {
	t := &Task{ctx: c, period: max(1, ticks)}
	work := c.guarded(func() {
		if !t.done.Load() {
			f()
		}
	})
	t.run = func() {
		if !at.Do(work) {
			t.Cancel()
		}
	}
	c.add(t, ticks)
	return t
}

func (c *Context) guarded(f func()) func() {
	return func() {
		if c.enabled.Load() {
			c.protect("task", f)
		}
	}
}

func (c *Context) schedule(delay, period int64, f func()) *Task {
	t := &Task{ctx: c, period: period, run: f}
	c.add(t, delay)
	return t
}

func (c *Context) add(t *Task, delay int64) {
	t.next = c.Server.tick.Load() + max(1, delay)
	c.Server.mu.Lock()
	defer c.Server.mu.Unlock()
	c.Server.tasks = append(c.Server.tasks, t)
}

// Async runs work outside all loops, for slow things such as databases and the web, and then passes its
// result to done in the server's loop. work must not touch players or worlds; done may be nil.
func Async[T any](c *Context, work func() T, done func(T)) {
	c.working.Add(1)
	go func() {
		defer c.working.Add(-1)
		var v T
		ok := false
		c.protect("async task", func() { v = work(); ok = true })
		if ok && done != nil {
			c.Server.Do(func() {
				if c.enabled.Load() {
					c.protect("async task", func() { done(v) })
				}
			})
		}
	}()
}

// AsyncFor is Async for work with a player or world: done runs in the right loop, wherever the player is by then. If the player
// has left or the world is closed, it doesn't run. Without done, an error is written to the log.
func AsyncFor[T any](c *Context, at Place, work func() (T, error), done func(T, error)) {
	c.working.Add(1)
	go func() {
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
		at.Do(c.guarded(func() { done(v, err) }))
	}()
}

// finishWork waits for the Async work of all plugins.
func (s *Server) finishWork(plugins []*Context) {
	late := time.Now().Add(15 * time.Second)
	for _, c := range plugins {
		for c.working.Load() > 0 {
			if time.Now().After(late) {
				c.Log.Error("the plugin's async work didn't end in time")
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func (s *Server) runTasks() {
	now := s.tick.Load()
	s.mu.Lock()
	due := slices.Clone(s.tasks)
	s.mu.Unlock()
	for _, t := range due {
		if t.done.Load() || t.next > now {
			continue
		}
		if t.period > 0 {
			t.next = now + t.period
		} else {
			t.done.Store(true)
		}
		t.ctx.protect("task", t.run)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks = slices.DeleteFunc(s.tasks, func(t *Task) bool { return t.done.Load() })
}
