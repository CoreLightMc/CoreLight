package server

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Timings show where the time goes: which world, which part of the game, which plugin and which of its events. They are only
// taken while someone asks for them. Otherwise all this costs is a look at a pointer that is nil.

// part is something that needs time: what it belongs to, and what it is.
type part struct{ group, name string }

func (p part) String() string { return p.group + ": " + p.name }

// spent is how long a part took, without other parts that ran within it.
type spent struct {
	calls          int64
	total, longest time.Duration
}

func (s *spent) add(d time.Duration) {
	s.calls++
	s.total += d
	s.longest = max(s.longest, d)
}

func of(m map[part]*spent, p part) *spent {
	s := m[p]
	if s == nil {
		s = &spent{}
		m[p] = s
	}
	return s
}

// clock takes the timings of one loop. Only the loop uses it, until it's handed over, so it needs no lock. All methods work with
// nil, which is what loops have most of the time.
type clock struct {
	name         string
	began, ended time.Time
	parts        map[part]*spent
	open         []openPart
	last         openPart           // so that a thousand zombies in a row are looked up once
	waited       map[string]*waited // for plugins that were in use elsewhere

	ticks, long      int64 // long ones took more time than there is for a tick
	ticking, slowest time.Duration
}

type openPart struct {
	part
	spent *spent
	begun time.Time
	inner time.Duration // of the parts within it
}

// waited is how long a loop has waited for a plugin.
type waited struct {
	spent
	who, in string // the loop that waited the longest at once, and the one that it waited for
}

// waits starts a part that lasts until a plugin is free, which is in use in another loop.
func (c *clock) waits(plugin, in string) (over func()) {
	at, begun := c.begin("waiting", "for plugin "+plugin), time.Now()
	return func() {
		c.end(at)
		if c.waited == nil {
			c.waited = map[string]*waited{}
		}
		w := c.waited[plugin]
		if w == nil {
			w = &waited{}
			c.waited[plugin] = w
		}
		took := time.Since(begun)
		if took >= w.longest {
			w.who, w.in = title(c.name), in
		}
		w.add(took)
	}
}

// begin starts a part, within the one that is running. Its result is for end.
func (c *clock) begin(group, name string) int {
	if c == nil {
		return 0
	}
	if p := (part{group, name}); c.last.spent == nil || c.last.part != p {
		c.last = openPart{part: p, spent: of(c.parts, p)}
	}
	c.last.begun = time.Now()
	c.open = append(c.open, c.last)
	return len(c.open) - 1
}

// end ends a part, and those within it that a crash has left open.
func (c *clock) end(at int) {
	if c == nil {
		return
	}
	for now := time.Now(); len(c.open) > at; {
		n := len(c.open) - 1
		o := c.open[n]
		c.open = c.open[:n]
		took := now.Sub(o.begun)
		o.spent.add(took - o.inner)
		if n > 0 {
			c.open[n-1].inner += took
		}
	}
}

func (c *clock) ticked(took time.Duration) {
	if c == nil {
		return
	}
	c.ticks++
	c.ticking += took
	c.slowest = max(c.slowest, took)
	if took > tickTime {
		c.long++
	}
}

// recording is the time during which timings are taken.
type recording struct {
	began  time.Time
	length time.Duration
	stop   chan struct{} // closed to end it early
	once   sync.Once

	mu     sync.Mutex
	over   bool
	open   int // loops that still have their clock
	clocks []*clock
	aside  map[part]*spent // outside the loops
}

func (r *recording) end() { r.once.Do(func() { close(r.stop) }) }

func (r *recording) join(name string) *clock {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.over {
		return nil
	}
	r.open++
	return &clock{name: name, began: time.Now(), parts: map[part]*spent{}}
}

func (r *recording) take(c *clock) {
	c.ended = time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.open--
	if !r.over {
		r.clocks = append(r.clocks, c)
	}
}

func (r *recording) outside(p part, d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.over {
		of(r.aside, p).add(d)
	}
}

// keepTime gives the loop a clock while there is a recording. It's called between two pieces of work, when no part is open.
func (l *loop) keepTime(s *Server) {
	r := s.recording.Load()
	if r == l.recording {
		return
	}
	l.stopTime()
	if l.recording = r; r != nil {
		l.clock = r.join(l.name)
	}
}

func (l *loop) stopTime() {
	if l.clock != nil {
		l.recording.take(l.clock)
	}
	l.recording, l.clock = nil, nil
}

// timed runs f as a part of the loop that this is called in, or as work outside the loops.
func (s *Server) timed(group, name string, f func()) { s.timedIn(nil, group, name, f) }

// timedIn is timed in a loop that is known. To find it out takes longer than most of what is measured.
func (s *Server) timedIn(l *loop, group, name string, f func()) {
	r := s.recording.Load()
	if r == nil {
		f()
		return
	}
	if l != nil {
		l.check(s, "a clock")
	} else if in, ok := loops.Load(goroutine()); ok {
		l = in.(*loop)
	}
	if l != nil {
		c := l.clock
		at := c.begin(group, name)
		f()
		c.end(at)
		return
	}
	begun := time.Now()
	f()
	r.outside(part{group, name}, time.Since(begun))
}

// callback runs something that a plugin has left with a form, a menu or an NPC. callee is the plugin's function.
func (s *Server) callback(what string, callee any, run func()) {
	if s.recording.Load() == nil {
		run()
		return
	}
	s.timed(s.ownerOf(callee), what, run)
}

// ownerOf finds out which plugin a function belongs to, by its package.
func (s *Server) ownerOf(f any) string {
	of := packageOf(f)
	s.mu.RLock()
	defer s.mu.RUnlock()
	owner := ""
	for _, c := range s.plugins {
		if packageOf(c.Plugin.Enable) == of {
			if owner != "" { // a host for several plugins, which says itself whose it is
				return "package " + of
			}
			owner = pluginGroup + c.Plugin.Name
		}
	}
	if owner != "" {
		return owner
	}
	return "package " + of
}

const pluginGroup = "plugin "

func packageOf(f any) string {
	name := runtime.FuncForPC(reflect.ValueOf(f).Pointer()).Name()
	slash := strings.LastIndexByte(name, '/') + 1
	if dot := strings.IndexByte(name[slash:], '.'); dot >= 0 {
		name = name[:slash+dot]
	}
	return name
}

var errRecording = errors.New("timings are being taken already; /timings stop ends that")

// takeTimings measures for some time and then calls done, outside the loops, with a short report and the file of the whole one.
func (s *Server) takeTimings(length time.Duration, done func(short, file string, err error)) error {
	r := &recording{began: time.Now(), length: length, stop: make(chan struct{}), aside: map[part]*spent{}}
	if !s.recording.CompareAndSwap(nil, r) {
		return errRecording
	}
	go func() {
		wait := time.NewTimer(length)
		defer wait.Stop()
		select {
		case <-wait.C:
		case <-r.stop:
		case <-s.Stopped():
		}
		took := time.Since(r.began)
		s.recording.Store(nil)
		// The loops hand over their clocks before the next piece of work. One that hangs mustn't keep the others' from being seen.
		for late := time.Now().Add(3 * time.Second); time.Now().Before(late); time.Sleep(5 * time.Millisecond) {
			r.mu.Lock()
			open := r.open
			r.mu.Unlock()
			if open == 0 {
				break
			}
		}
		r.mu.Lock()
		r.over = true
		r.mu.Unlock() // nothing changes any more
		short, long := s.report(r, took)
		file := filepath.Join("timings", r.began.Format("2006-01-02_15-04-05")+".txt")
		err := os.MkdirAll(filepath.Join(s.Path, "timings"), 0o755)
		if err == nil {
			err = writeFile(filepath.Join(s.Path, file), []byte(long))
		}
		done(short, filepath.ToSlash(file), err)
	}()
	return nil
}

const aboutTimings = `How to read this
  Every world has its own loop, and what happens in it happens one after the other. A world has 50 ms for a tick. When it is
  close to 100% busy, it gets slow; other worlds don't notice.
  Time      how much of the time the loop was occupied with this part, without other parts that ran within it
  ms/tick   the same, spread over the ticks
  Longest   the longest single call. A plugin that takes long in one call delays everyone in that world.
  Waiting   a WebAssembly plugin does one thing at a time. While another world uses it, a world that needs it stands still.
  The parts of a loop add up to its "busy". What the network does outside the loops isn't measured.

`

// report describes a recording: in short for the chat, and in full for the file.
func (s *Server) report(r *recording, took time.Duration) (short, long string) {
	var chat, file strings.Builder
	fmt.Fprintf(&chat, "§6Timings of %.0f s", took.Seconds())
	fmt.Fprintf(&file, "CoreLight %s timings\nFrom %s, for %.1f s\nCPUs: %d   Memory: %s   Players at the end: %d\n\n", Version, r.began.Format("2006-01-02 15:04:05"), took.Seconds(),
		s.budget.CPUs, Clean(s.memory.String()), len(s.onlineNow()))
	file.WriteString(aboutTimings)

	slices.SortStableFunc(r.clocks, func(a, b *clock) int { return cmp.Compare(b.load(), a.load()) })
	plugins, waits := map[string]time.Duration{}, map[string]*waited{}
	for i, c := range r.clocks {
		head := fmt.Sprintf("%.1f TPS, %.1f%% busy", c.tps(), c.load()*100)
		fmt.Fprintf(&file, "%s: %s, %d ticks, %.2f ms on average, %.2f ms at most, %d longer than 50 ms\n", c.title(), head, c.ticks, ms(c.ticking)/float64(max(1, c.ticks)), ms(c.slowest), c.long)
		file.WriteString("     Time   ms/tick      Calls   Average ms   Longest ms   Part\n")
		list := byTime(c.parts)
		for _, p := range list {
			v := c.parts[p]
			fmt.Fprintf(&file, "  %6.2f%%  %8.3f  %9d  %11.4f  %11.3f   %s\n", c.share(v.total)*100, ms(v.total)/float64(max(1, c.ticks)), v.calls, ms(v.total)/float64(v.calls), ms(v.longest), p)
			if name, ok := strings.CutPrefix(p.group, pluginGroup); ok {
				plugins[name] += v.total
			}
		}
		file.WriteByte('\n')
		for name, v := range c.waited {
			w := waits[name]
			if w == nil {
				w = &waited{}
				waits[name] = w
			}
			if v.longest >= w.longest {
				w.who, w.in = v.who, v.in
			}
			w.calls, w.total, w.longest = w.calls+v.calls, w.total+v.total, max(w.longest, v.longest)
		}
		if i < 5 {
			fmt.Fprintf(&chat, "\n§6%s:§f %s", c.title(), head)
			for _, p := range list[:min(3, len(list))] {
				if n := c.share(c.parts[p].total) * 100; n >= 0.05 {
					fmt.Fprintf(&chat, "\n  §7%.1f%%§f %s", n, p)
				}
			}
		}
	}
	if r.open > 0 {
		fmt.Fprintf(&chat, "\n§cWorlds that didn't answer: %d", r.open)
		fmt.Fprintf(&file, "Loops that didn't answer within 3 s and are missing here: %d. Something in them hangs or takes very long.\n\n", r.open)
	}

	file.WriteString("Plugins, in all loops together (100% is one CPU)\n")
	names := slices.SortedFunc(maps.Keys(plugins), func(a, b string) int {
		return cmp.Or(cmp.Compare(plugins[b], plugins[a]), strings.Compare(a, b))
	})
	for i, n := range names {
		share := plugins[n].Seconds() / took.Seconds() * 100
		fmt.Fprintf(&file, "  %6.2f%%   %s\n", share, n)
		switch {
		case i == 0:
			fmt.Fprintf(&chat, "\n§6Plugins:§f %s %.1f%%", n, share)
		case i < 5:
			fmt.Fprintf(&chat, ", %s %.1f%%", n, share)
		}
	}
	if len(names) == 0 {
		file.WriteString("  none had anything to do\n")
	}

	if len(waits) > 0 {
		file.WriteString("\nWaiting for plugins that another world was using, in all loops together\n     Total ms      Calls   Average ms   Longest ms   Plugin\n")
		names := slices.SortedFunc(maps.Keys(waits), func(a, b string) int {
			return cmp.Or(cmp.Compare(waits[b].total, waits[a].total), strings.Compare(a, b))
		})
		for i, n := range names {
			w := waits[n]
			fmt.Fprintf(&file, "  %11.3f  %9d  %11.3f  %11.3f   %s", ms(w.total), w.calls, ms(w.total)/float64(w.calls), ms(w.longest), n)
			if w.in != "" {
				fmt.Fprintf(&file, " (the longest: %s waited for %s)", w.who, w.in)
			}
			file.WriteByte('\n')
			if i < 3 && w.longest >= time.Millisecond { // less than that, nobody can notice
				fmt.Fprintf(&chat, "\n§6Worlds waited for plugin %s:§f %.1f ms, %.1f ms at most", n, ms(w.total), ms(w.longest))
			}
		}
	}

	file.WriteString("\nOutside the loops. This doesn't hold up a world, and with plugins and files much of it is waiting.\n    Total s      Calls   Average ms   Longest ms   Part\n")
	for _, p := range byTime(r.aside) {
		v := r.aside[p]
		fmt.Fprintf(&file, "  %9.3f  %9d  %11.3f  %11.3f   %s\n", v.total.Seconds(), v.calls, ms(v.total)/float64(v.calls), ms(v.longest), p)
	}
	return chat.String(), file.String()
}

func byTime(m map[part]*spent) []part {
	return slices.SortedFunc(maps.Keys(m), func(a, b part) int {
		return cmp.Or(cmp.Compare(m[b].total, m[a].total), strings.Compare(a.String(), b.String()))
	})
}

func (c *clock) title() string { return title(c.name) }

func title(loop string) string {
	if loop == "server" {
		return "The server's own loop"
	}
	return "World " + loop
}

func (c *clock) share(d time.Duration) float64 {
	if all := c.ended.Sub(c.began); all > 0 {
		return float64(d) / float64(all)
	}
	return 0
}

func (c *clock) load() float64 {
	var sum time.Duration
	for _, v := range c.parts {
		sum += v.total
	}
	return min(1, c.share(sum))
}

// tps counts one tick more, because the recording begins and ends between two of them.
func (c *clock) tps() float64 {
	if all := c.ended.Sub(c.began).Seconds(); all > 0 && c.ticks > 0 {
		return min(TicksPerSecond, float64(c.ticks+1)/all)
	}
	return 0
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
