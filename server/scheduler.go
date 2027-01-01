package server

import (
	"container/heap"
	"slices"
	"sync/atomic"
	"time"
)

// Task is something a plugin has planned. It runs in the server's loop; use Player.Do and World.Do in it to work with those.
type Task struct {
	ctx    *Context
	at     Place // what the work is for, if it's only for that
	next   int64
	number int64 // those of the same tick run in the order in which they were made
	period int64
	run    func()
	done   atomic.Bool
}

// Cancel stops the task from running (again).
func (t *Task) Cancel() {
	if !t.done.Swap(true) {
		t.ctx.Server.cancelled.Add(1)
	}
}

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
	t := &Task{ctx: c, at: at, run: func() { at.Do(c.guarded(at, f)) }}
	c.add(t, ticks)
	return t
}

// EveryFor is Every for work with a player or world. It ends by itself when the player leaves or the world is closed.
func (c *Context) EveryFor(at Place, ticks int64, f func()) *Task {
	t := &Task{ctx: c, at: at, period: max(1, ticks)}
	work := c.guarded(at, func() {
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

// guarded is what at.Do gets for a task.
func (c *Context) guarded(at Place, f func()) func() {
	return func() {
		if c.enabled.Load() {
			c.protectIn(loopOf(at), "task", f)
		}
	}
}

// loopOf is the loop where at.Do runs, for what runs there. It's nil if nobody knows.
func loopOf(at Place) *loop {
	switch at := at.(type) {
	case *Player:
		return at.loop()
	case *World:
		return &at.loop
	case *Server:
		return &at.loop
	}
	return nil
}

func (c *Context) schedule(delay, period int64, f func()) *Task {
	t := &Task{ctx: c, period: period, run: f}
	c.add(t, delay)
	return t
}

func (c *Context) add(t *Task, delay int64) {
	s := c.Server
	t.next = s.tick.Load() + max(1, delay)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.taskNumber++
	t.number = s.taskNumber
	heap.Push(&s.tasks, t)
}

// forgetTasks drops the tasks for a player who has left or a world that is closed. They couldn't run any more, but would keep it in
// memory until they are due.
func (s *Server) forgetTasks(at Place) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.tasks)
	s.tasks = slices.DeleteFunc(s.tasks, func(t *Task) bool {
		if t.at != at {
			return false
		}
		t.done.Store(true)
		return true
	})
	if len(s.tasks) < before {
		heap.Init(&s.tasks)
	}
}

// finishWork waits for the Async and Compute work of all plugins.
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

// taskHeap has the task that is due first at the front.
type taskHeap []*Task

func (h taskHeap) Len() int      { return len(h) }
func (h taskHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h taskHeap) Less(i, j int) bool {
	return h[i].next < h[j].next || h[i].next == h[j].next && h[i].number < h[j].number
}
func (h *taskHeap) Push(t any) { *h = append(*h, t.(*Task)) }
func (h *taskHeap) Pop() any {
	n := len(*h) - 1
	t := (*h)[n]
	(*h)[n] = nil
	*h = (*h)[:n]
	return t
}

func (s *Server) runTasks() {
	now := s.tick.Load()
	s.mu.Lock()
	if n := s.cancelled.Load(); n > 100 && n > int64(len(s.tasks)/2) { // or they would stay in memory until they are due
		s.tasks = slices.DeleteFunc(s.tasks, func(t *Task) bool { return t.done.Load() })
		heap.Init(&s.tasks)
		s.cancelled.Store(0)
	}
	due := s.due[:0]
	for len(s.tasks) > 0 && s.tasks[0].next <= now {
		due = append(due, heap.Pop(&s.tasks).(*Task))
	}
	s.mu.Unlock()
	for _, t := range due {
		if t.done.Load() {
			continue
		}
		if t.period == 0 {
			t.done.Store(true)
		}
		t.ctx.protectIn(&s.loop, "task", t.run)
	}
	s.mu.Lock()
	for _, t := range due {
		if !t.done.Load() {
			t.next = now + t.period
			heap.Push(&s.tasks, t)
		}
	}
	s.mu.Unlock()
	clear(due)
	s.due = due
}
