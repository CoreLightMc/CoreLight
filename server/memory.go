package server

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"runtime/metrics"
	"sync/atomic"

	"corelight/cpus"
	"corelight/crash"
)

const leastMemory = 256 << 20

// memory keeps the server within a limit. Go only collects garbage in time for that. What is really needed grows with the chunks
// that players see, so when it becomes tight, the server does with less of them, step by step:
//
//	tight   chunks that nobody sees leave the memory after 2 seconds instead of 30
//	scarce  players see half as far, but at least 4 chunks
//	full    players see at most 4 chunks far, and nobody can join
//
// It goes back when there is clearly enough again. Things aren't thrown away, and nobody is disconnected.
type memory struct {
	limit  int64
	reason string
	level  atomic.Int32
	need   atomic.Int64 // what is really in use, without garbage

	samples []metrics.Sample
	since   int64  // the tick of the last change
	cycles  uint64 // how often garbage was collected until the last look
	looked  int64  // the tick when that number last changed
	told    int64  // the tick of the last report
}

const (
	enough = iota
	tight
	scarce
	full
)

// memorySteps is which part of the limit is in use when each level begins. It ends 10% below.
var memorySteps = [...]float64{tight: 0.7, scarce: 0.8, full: 0.9}

// A container can be shared by several processes, including plugin compilers.
const autoMemory = 2 << 30

func newMemory(want memorySize, have cpus.Memory) *memory {
	m := &memory{samples: []metrics.Sample{{Name: "/gc/heap/live:bytes"}, {Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"},
		{Name: "/memory/classes/heap/free:bytes"}, {Name: "/memory/classes/heap/unused:bytes"}, {Name: "/memory/classes/heap/objects:bytes"}, {Name: "/gc/cycles/total:gc-cycles"}}}
	m.limit, m.reason = memoryLimit(want, have)
	if m.limit > 0 {
		cpus.KeepTo(m.limit)
	} else { // nobody knows how much there is
		m.reason = "unknown"
		cpus.KeepTo(math.MaxInt64)
	}
	used, _ := m.used()
	m.need.Store(used)
	return m
}

// memoryLimit is how much memory the server should use, and why. It's 0 if nobody knows how much there is.
func memoryLimit(want memorySize, have cpus.Memory) (limit int64, reason string) {
	var free int64
	if want == (memorySize{}) {
		free, _ = cpus.Free()
	}
	return memoryLimitAt(want, have, free)
}

func memoryLimitAt(want memorySize, have cpus.Memory, free int64) (limit int64, reason string) {
	auto, why := have.Bytes/2, "half of total memory"
	if free > 0 && (free < have.Bytes || have.Bytes == 0) {
		auto, why = free/2, "half of available memory at startup"
	}
	if auto > autoMemory {
		auto, why = autoMemory, "auto; set performance.memory to use more"
	}
	if n := cpus.Kept(); want == (memorySize{}) && os.Getenv("GOMEMLIMIT") != "" && n > 0 {
		return n, "GOMEMLIMIT"
	}
	limit, reason = want.of(have.Bytes, auto), "corelight.yml"
	switch most := have.Bytes / 100 * 95; {
	case want == memorySize{}:
		reason = why
	case most > 0 && limit > most:
		limit, reason = most, "corelight.yml wants more than there is"
	}
	if limit > 0 && limit < leastMemory {
		limit, reason = leastMemory, "minimum memory budget"
	}
	return limit, reason
}

// used is what can't be given back: objects that are in use, stacks, and what Go needs itself.
func (m *memory) used() (bytes int64, cycles uint64) {
	metrics.Read(m.samples)
	v := func(i int) int64 { return int64(m.samples[i].Value.Uint64()) }
	return v(0) + max(0, v(1)-v(2)-v(3)-v(4)-v(5)), m.samples[6].Value.Uint64()
}

// watchMemory is called once a second in the server's loop.
func (s *Server) watchMemory() {
	m, now := s.memory, s.tick.Load()
	n, cycles := m.used()
	m.need.Store(n)
	if m.limit == 0 {
		return
	}
	if cycles != m.cycles {
		m.cycles, m.looked = cycles, now
	}
	was := int(m.level.Load())
	part := float64(n) / float64(m.limit)
	level := was
	for level < full && part >= memorySteps[level+1] {
		level++
	}
	// Going back takes longer, or else it would swing to and fro: every step frees memory, which looks like enough for the last one.
	if level == was && was > enough && part < memorySteps[was]-0.1 && now-m.since >= 20*TicksPerSecond {
		level--
	}
	if level != was {
		m.since = now
		m.level.Store(int32(level))
		switch {
		case level > was && level > tight:
			s.Log.Warn("memory is running out, so players see less far", "MB", n>>20, "limit", m.limit>>20, "nobody can join", level == full)
			if level == full && (m.told == 0 || now-m.told > 10*60*TicksPerSecond) {
				m.told = now
				state := s.statusLines()
				go s.protect("the report about the memory", func() {
					file, most, err := crash.Memory(s.Path, state)
					if err != nil {
						s.Log.Error("the report about the memory couldn't be written", "err", err)
						return
					}
					s.Log.Warn("what needs the memory is in "+file, "the most", most)
				})
			}
		case level == enough:
			s.Log.Info("Memory pressure cleared", "category", "SYSTEM", "MB", n>>20, "limit", m.limit>>20)
		}
		for _, p := range s.onlineNow() {
			p.Do(func() {
				if p.viewDistance > 0 && p.sight(p.askedView) != p.viewDistance {
					p.setViewDistance(p.askedView)
				}
			})
		}
	}
	if level > enough && now-m.looked > 10*TicksPerSecond { // it only shows what became free when garbage is collected
		m.looked = now
		go runtime.GC()
	}
}

// sight is how far a player may see who wants to see so far.
func (p *Player) sight(chunks int) int {
	most := p.s.Conf.ViewDistance
	switch p.s.memory.level.Load() {
	case scarce:
		most = min(most, max(4, most/2))
	case full:
		most = min(most, 4)
	}
	return max(2, min(chunks, most))
}

// Memory returns how much memory is really in use, without garbage, and how much there may be, in bytes. The limit is 0 if
// nobody knows it. It can be called from anywhere.
func (s *Server) Memory() (used, limit int64) { return s.memory.need.Load(), s.memory.limit }

func (m *memory) String() string {
	out := fmt.Sprintf("%d MB", m.need.Load()>>20)
	if m.limit > 0 {
		out += fmt.Sprintf(" of %d MB", m.limit>>20)
	}
	return out + [...]string{"", " §e(tight)", " §e(scarce: players see less far)", " §c(full: nobody can join)"}[m.level.Load()]
}
