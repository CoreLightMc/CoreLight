package server

import (
	"fmt"
	"runtime"
	"runtime/metrics"
	"slices"
	"strings"
	"time"
)

type sampleTick struct{ end, took time.Duration }
type tickReport struct {
	tps, load float64
	avg, p99  time.Duration
	count     int
	observed  bool
}

// Copy only the requested window under the meter lock. Sort outside it.
func (m *meter) report(now time.Time, window time.Duration) tickReport {
	var durations [60 * TicksPerSecond]time.Duration
	var total time.Duration
	n := 0
	m.mu.Lock()
	started := !m.started.IsZero()
	age := now.Sub(m.started)
	span := min(window, age)
	for i := m.ticks - 1; i >= max(0, m.ticks-int64(len(m.history))); i-- {
		t := m.history[i%int64(len(m.history))]
		if t.end <= age-span {
			break
		}
		if t.end > age {
			continue
		}
		durations[n] = t.took
		total += t.took
		n++
	}
	m.mu.Unlock()
	var r tickReport
	if span <= 0 {
		return r
	}
	r.observed = started && (n > 0 || span >= 3*tickTime)
	r.count = n
	r.tps = min(float64(TicksPerSecond), float64(n)/span.Seconds())
	r.load = min(100, 100*float64(total)/float64(span))
	if n != 0 {
		r.avg = total / time.Duration(n)
		if window == time.Minute {
			slices.Sort(durations[:n])
			r.p99 = durations[(99*n-1)/100]
		}
	}
	return r
}

func (r tickReport) text() string {
	if !r.observed {
		return "N/A"
	}
	return fmt.Sprintf("%.2f (%.2f%%)", r.tps, r.load)
}
func (r tickReport) times() string {
	if r.count == 0 {
		return "N/A"
	}
	return fmt.Sprintf("%.2fms / %.2fms", float64(r.avg)/1e6, float64(r.p99)/1e6)
}

func (s *Server) statusLines() string {
	now := time.Now()
	current := s.meter.report(now, 5*time.Second)
	minute := s.meter.report(now, time.Minute)
	var worlds strings.Builder
	for _, w := range s.Worlds() {
		c := w.meter.report(now, 5*time.Second)
		a := w.meter.report(now, time.Minute)
		if c.observed && (!current.observed || c.tps < current.tps || c.tps == current.tps && c.load > current.load) {
			current = c
		}
		if a.observed && (!minute.observed || a.tps < minute.tps || a.tps == minute.tps && a.load > minute.load) {
			minute = a
		}
		fmt.Fprintf(&worlds, "\nWorld %q: %d players, %d loaded chunks, %d ticking chunks, %d entities", w.Name(), len(w.Players()), w.chunkCount.Load(), w.tickingCount.Load(), w.entityCount.Load())
		fmt.Fprintf(&worlds, "\nWorld %q: ", w.Name())
		if c.count == 0 {
			if c.observed {
				worlds.WriteString("0.00 TPS | N/A")
			} else {
				worlds.WriteString("N/A")
			}
		} else {
			fmt.Fprintf(&worlds, "%.2f TPS | %.2fms/tick", c.tps, float64(c.avg)/1e6)
		}
		if st := w.Stats(); st.Late > tickTime || st.Wait > tickTime {
			fmt.Fprintf(&worlds, "\nWorld %q: ticks up to %dms late, work waited up to %dms", w.Name(), st.Late.Milliseconds(), st.Wait.Milliseconds())
		}
	}
	u := s.telemetry.latest.Load()
	if u == nil {
		u = &usage{}
	}
	cpu, network, threads := "N/A", "N/A", "N/A"
	if u.cpuReady {
		cpu = fmt.Sprintf("%.2f%% of %d logical CPUs", u.cpuPercent, s.budget.CPUs)
	}
	if u.rates {
		network = fmt.Sprintf("Upload %.2f KiB/s | Download %.2f KiB/s", u.upload, u.download)
	}
	if u.threads > 0 {
		threads = fmt.Sprint(u.threads)
	}
	heap := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(heap)
	uptime := now.Sub(s.started).Truncate(time.Second)
	return strings.Join([]string{
		"Uptime: " + strings.NewReplacer("h", "h ", "m", "m ").Replace(uptime.String()),
		fmt.Sprintf("Players: %d/%d", len(s.onlineNow()), s.Conf.MaxPlayers),
		"Current TPS: " + current.text(),
		"Average TPS (1m): " + minute.text(),
		"Tick time (avg / p99): " + minute.times(),
		"CPU: " + cpu,
		"Network: " + network,
		fmt.Sprintf("OS threads: %s | Goroutines: %d", threads, runtime.NumGoroutine()),
		"Memory: RSS " + formatMiB(u.rss) + " | Go heap " + formatMiB(heap[0].Value.Uint64()),
		"Virtual memory: " + formatMiB(u.virtual),
		"Saving: " + s.savingLine(),
	}, "\n") + worlds.String()
}

// savingLine says what waits for the disk.
func (s *Server) savingLine() string {
	var parts []string
	if f := s.files.State(); f.Waiting > 0 {
		part := fmt.Sprintf("%d files of players wait (%d KiB, up to %v)", f.Waiting, (f.Bytes+1023)>>10, f.Oldest.Round(100*time.Millisecond))
		if f.Failing > 0 {
			part += fmt.Sprintf(", %d of them failed: %v", f.Failing, f.Err)
		}
		parts = append(parts, part)
	}
	for _, w := range s.Worlds() {
		if n := w.writes.waiting(); n > 0 {
			parts = append(parts, fmt.Sprintf("%d writes of world %s wait", n, w.Name()))
		}
	}
	if s.files.full() != nil {
		parts = append(parts, "nobody new can join until the disk works")
	}
	if len(parts) == 0 {
		return "nothing waits for the disk"
	}
	return strings.Join(parts, " | ")
}
