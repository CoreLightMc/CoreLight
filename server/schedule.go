package server

import "slices"

// Task is something a plugin has planned.
type Task struct {
	ctx    *Context
	next   int64
	period int64
	run    func()
	done   bool
}

// Cancel stops the task from running (again).
func (t *Task) Cancel() { t.done = true }

// TicksPerSecond is how often the server does its work.
const TicksPerSecond = 20

// Later runs f once after a number of ticks.
func (c *Context) Later(ticks int64, f func()) *Task { return c.schedule(ticks, 0, f) }

// Every runs f again and again, with a number of ticks between.
func (c *Context) Every(ticks int64, f func()) *Task { return c.schedule(ticks, max(1, ticks), f) }

func (c *Context) schedule(delay, period int64, f func()) *Task {
	t := &Task{ctx: c, next: c.Server.tick + max(1, delay), period: period, run: f}
	c.Server.tasks = append(c.Server.tasks, t)
	return t
}

// Async runs work outside the main loop, for slow things such as databases and the web, and then passes its
// result to done in the main loop. work must not touch players or worlds; done may be nil.
func Async[T any](c *Context, work func() T, done func(T)) {
	go func() {
		var v T
		ok := false
		c.protect("async task", func() { v = work(); ok = true })
		if ok && done != nil {
			c.Server.Do(func() {
				if c.enabled {
					c.protect("async task", func() { done(v) })
				}
			})
		}
	}()
}

func (s *Server) runTasks() {
	due := s.tasks
	for _, t := range due {
		if t.done || t.next > s.tick {
			continue
		}
		if t.period > 0 {
			t.next = s.tick + t.period
		} else {
			t.done = true
		}
		t.ctx.protect("task", t.run)
	}
	s.tasks = slices.DeleteFunc(s.tasks, func(t *Task) bool { return t.done })
}
