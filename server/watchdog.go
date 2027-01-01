package server

import (
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"time"

	"corelight/cpus"
	"corelight/crash"
	"corelight/internal/computer"
)

var ( // tests change them
	stuckAfter = 10 * time.Second // when a piece of work counts as stuck
	saveAnyway = 20 * time.Second // when a plugin that doesn't end keeps the server from stopping
)

const (
	frozenAfter = 5 * time.Second

	// Little disk space is a warning, and then an error.
	littleDisk = 1 << 30
	noDisk     = 200 << 20
)

// watchdog looks from outside whether everything goes on. Something that is stuck can't tell it itself.
type watchdog struct {
	s      *Server
	worlds []*World
	stuck  map[*loop]*stuck
	saved  bool

	memory, disk time.Time // when that was complained about last
}

type stuck struct {
	since int64
	next  time.Duration // when it's told the next time
}

// now is the time since the start, for loop.busy.
func (s *Server) now() int64 { return int64(time.Since(s.started)) }

// begin remembers that the loop begins with something now. With rest it has nothing to do.
func (l *loop) begin(s *Server) { l.busy.Store(s.now()) }
func (l *loop) rest()           { l.busy.Store(0) }

func (s *Server) guard() {
	d := &watchdog{s: s, stuck: map[*loop]*stuck{}}
	t := time.NewTicker(time.Second)
	defer t.Stop()
	d.space(time.Now())
	last := time.Now()
	for n := 1; ; n++ {
		select {
		case <-s.ended:
			return
		case <-t.C:
		}
		now := time.Now()
		if gap := now.Sub(last); gap > frozenAfter {
			s.Log.Warn("the whole server stood still, because the computer was asleep or has far too much to do (CPU, or too little memory)", "for", gap.Round(time.Second))
			last = now
			continue // nobody is to blame for that
		}
		last = now
		d.loops()
		if n%5 == 0 {
			d.room(now)
		}
		if n%60 == 0 {
			d.space(now)
		}
	}
}

func (d *watchdog) loops() {
	if d.s.mu.TryRLock() { // it may be what somebody is stuck with
		d.worlds = mapValues(d.s.worlds)
		d.s.mu.RUnlock()
	}
	alive := map[*loop]*stuck{}
	look := func(l *loop) {
		since, now := l.busy.Load(), d.s.now()
		was := d.stuck[l]
		if was != nil && was.since != since {
			d.s.Log.Warn("goes on after it was stuck", "loop", l.name)
			was = nil
		}
		took := time.Duration(now - since)
		if since == 0 || took < stuckAfter {
			return
		}
		if was == nil {
			was = &stuck{since: since, next: stuckAfter}
		}
		alive[l] = was
		if took >= was.next {
			if was.next = 6 * was.next; was.next > 10*time.Minute {
				was.next = took + 10*time.Minute
			}
			d.report(l, took)
		}
		if l.main && d.s.stopping.Load() && took > saveAnyway && !d.saved {
			d.saved = true
			d.s.Log.Error("the server can't stop because of that, so the worlds are being saved meanwhile. End it with the panel afterwards")
			d.s.SaveAll()
		}
	}
	look(&d.s.loop)
	for _, w := range d.worlds {
		look(&w.loop)
	}
	d.stuck = alive
}

func (d *watchdog) report(l *loop, took time.Duration) {
	at := stackOf(l.id.Load())
	what := "the server"
	if l.world != nil {
		what = "the world " + l.world.folder
	}
	args := []any{"for", took.Round(time.Second)}
	if p := crash.Plugin(at); p != "" {
		args = append(args, "because of the plugin", p)
	}
	d.s.Log.Error(what+" is stuck: one piece of work doesn't end, so nothing moves there any more", append(args, "stack", at)...)
}

// stackOf returns what a goroutine is doing.
func stackOf(id int64) string {
	for size := 256 << 10; size <= 64<<20; size *= 4 {
		b := make([]byte, size)
		b = b[:runtime.Stack(b, true)]
		from := bytes.Index(b, fmt.Appendf(nil, "goroutine %d [", id))
		if from < 0 || from > 0 && b[from-1] != '\n' {
			if len(b) < size {
				return ""
			}
			continue
		}
		text, _, _ := strings.Cut(string(b[from:]), "\n\n")
		return text[:min(len(text), 8192)]
	}
	return ""
}

// room warns before the system ends programs because there's no memory left for any of them.
func (d *watchdog) room(now time.Time) {
	left, all := cpus.Free()
	if all.Bytes == 0 || left >= min(all.Bytes/20, 256<<20) || now.Sub(d.memory) < 10*time.Minute {
		return
	}
	d.memory = now
	where := "the computer"
	if all.Container {
		where = "the container"
	}
	used, limit := d.s.Memory()
	d.s.Log.Error(where+" has almost NO MEMORY LEFT, and then the system ends programs, maybe this server", "MB left", left>>20, "of", all.Bytes>>20,
		"CoreLight needs", used>>20, "its limit", limit>>20)
}

func (d *watchdog) space(now time.Time) {
	n := computer.FreeDisk(d.s.Path)
	if n < 0 || n >= littleDisk {
		return
	}
	if n < noDisk && now.Sub(d.disk) > 10*time.Minute {
		d.s.Log.Error("the disk is almost FULL, and then nothing can be saved any more", "MB left", n>>20)
		d.disk = now
	} else if d.disk.IsZero() {
		d.s.Log.Warn("there isn't much space left on the disk", "MB left", n>>20)
		d.disk = now
	}
}
