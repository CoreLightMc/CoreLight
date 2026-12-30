package server

import (
	"sync"
	"time"
)

const meterTicks = 5 * TicksPerSecond // the last 5 seconds

// meter watches how a loop does. The loop writes to it, everyone may read.
type meter struct {
	history [60 * TicksPerSecond]sampleTick
	mu      sync.Mutex
	started time.Time
	ticks   int64 // since the start
	missed  int64
	ring    [meterTicks]tickRecord
	work    time.Duration // since the last tick
	wait    time.Duration
	warned  time.Time
}

type tickRecord struct {
	at         time.Time
	late, took time.Duration
	work, wait time.Duration // before this tick
}

// LoopStats tells how the server's loop or a world does. Apart from Queue and Missed, it's about the last 5 seconds.
type LoopStats struct {
	// TPS is how many ticks per second there really were, up to 20.
	TPS float64
	// Load is the part of the time that the loop was busy, from 0 to 1. TickLoad is how much of it was for ticks; the rest
	// was other work, such as what players do and what was given to Do.
	Load, TickLoad float64
	// Tick is how long a tick took on average, and SlowestTick the longest.
	Tick, SlowestTick time.Duration
	// Late is how much too late the worst tick began.
	Late time.Duration
	// Wait is the longest time that something given to Do had to wait.
	Wait time.Duration
	// Queue is how much is waiting now.
	Queue int
	// Missed is how many ticks were left out since the start, because the loop was too far behind.
	Missed int64
}

func (m *meter) start(first time.Time) {
	m.mu.Lock()
	m.started = first.Add(-tickTime)
	m.mu.Unlock()
}

func (m *meter) tick(due, at time.Time, took time.Duration, missed int64) {
	m.mu.Lock()
	m.ring[m.ticks%meterTicks] = tickRecord{at: at, late: at.Sub(due), took: took, work: m.work, wait: m.wait}
	m.history[m.ticks%int64(len(m.history))] = sampleTick{at.Add(took).Sub(m.started), took}
	m.ticks++
	m.missed += missed
	m.work, m.wait = 0, 0
	m.mu.Unlock()
}

// behind tells whether someone should know that work waits for seconds. It says so only once in a minute.
func (m *meter) behind(now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ring[(m.ticks-1)%meterTicks].wait < 3*time.Second || now.Sub(m.warned) < time.Minute {
		return false
	}
	m.warned = now
	return true
}

func (m *meter) worked(d time.Duration) {
	m.mu.Lock()
	m.work += d
	m.mu.Unlock()
}

func (m *meter) waited(d time.Duration) {
	m.mu.Lock()
	m.wait = max(m.wait, d)
	m.mu.Unlock()
}

func (m *meter) read(now time.Time) LoopStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := LoopStats{Missed: m.missed, Wait: m.wait}
	if m.started.IsZero() {
		return st
	}
	from := now.Add(-meterTicks * tickTime)
	if m.started.After(from) {
		from = m.started
	}
	var n int64
	var first, last time.Time
	work, ticks := m.work, time.Duration(0)
	for i := m.ticks - 1; i >= max(0, m.ticks-meterTicks); i-- {
		r := m.ring[i%meterTicks]
		if r.at.Before(from) {
			break
		}
		if first = r.at; n == 0 {
			last = r.at
		}
		n++
		work += r.work
		ticks += r.took
		st.SlowestTick, st.Late, st.Wait = max(st.SlowestTick, r.took), max(st.Late, r.late), max(st.Wait, r.wait)
	}
	if n > 0 {
		st.Tick = ticks / time.Duration(n)
	}
	if over := now.Sub(from); over > 0 {
		st.Load, st.TickLoad = min(1, float64(work+ticks)/float64(over)), min(1, float64(ticks)/float64(over))
	}
	// From the first to the last tick there is one step less than there are ticks. If the last one is long ago, the loop is stuck
	// or something else needs all its time, and what is missing since then counts as well.
	switch gap := now.Sub(last); {
	case n == 0 && now.Sub(from) < 3*tickTime:
		st.TPS = TicksPerSecond // it has only begun
	case n == 0:
	case gap > 3*tickTime:
		st.TPS = float64(n) / now.Sub(first).Seconds()
	case n == 1:
		st.TPS = TicksPerSecond
	default:
		st.TPS = float64(n-1) / last.Sub(first).Seconds()
	}
	st.TPS = min(TicksPerSecond, st.TPS)
	return st
}

// Stats tells how the loop does. It can be called from anywhere.
func (l *loop) Stats() LoopStats {
	st := l.meter.read(time.Now())
	l.mu.Lock()
	st.Queue = len(l.queue)
	if st.Queue > 0 {
		st.Wait = max(st.Wait, time.Since(l.oldest))
	}
	l.mu.Unlock()
	return st
}

// TPS is how many ticks per second the loop really does, and load how much of its time it needs (0 to 1).
func (l *loop) TPS() (tps, load float64) {
	st := l.Stats()
	return st.TPS, st.Load
}
