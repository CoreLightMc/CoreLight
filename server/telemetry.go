package server

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

type processSample struct {
	cpu          time.Duration
	valid        bool
	rss, virtual uint64
	threads      int
}
type usage struct {
	processSample
	cpuPercent, upload, download float64
	rates, cpuReady              bool
}
type telemetry struct{ latest atomic.Pointer[usage] }

func (s *Server) reportStartup() {
	info := func(msg string) { s.Log.Info(msg, "category", "NETWORK") }
	v4, v6 := s.listener.RakNetAddresses()
	if v4 == "" {
		v4 = "disabled"
	}
	if v6 == "" {
		v6 = "disabled"
	}
	info("RakNet IPv4: " + v4)
	info("RakNet IPv6: " + v6)
	if a := s.listener.NetherNetAddr(); a != nil {
		n := s.Conf.NetherNet
		udp := "dynamic"
		if n.minPort != 0 {
			udp = fmt.Sprint(n.minPort)
			if n.maxPort != n.minPort {
				udp = fmt.Sprintf("range %d-%d", n.minPort, n.maxPort)
			}
		}
		info(fmt.Sprintf("NetherNet: TCP %s | UDP %s", a, udp))
	} else {
		info("NetherNet: disabled")
	}
	info("Query: unsupported")
	p := processUsage()
	s.telemetry.latest.Store(&usage{processSample: p})
	s.Log.Info("Memory RSS: " + formatMiB(p.rss))
	s.Do(func() {
		s.Log.Info(fmt.Sprintf("Ready in %.3f seconds", time.Since(s.started).Seconds()), "category", "READY")
	})
}

func (s *Server) sampleUsage() {
	last := s.telemetry.latest.Load().processSample
	up, down := s.listener.Bytes()
	at := time.Now()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.Stopped():
			return
		case <-t.C:
			next := processUsage()
			u, d := s.listener.Bytes()
			now := time.Now()
			result := rates(last, next, now.Sub(at), s.budget.CPUs, u-up, d-down)
			s.telemetry.latest.Store(&result)
			last, at, up, down = next, now, u, d
		}
	}
}
func rates(a, b processSample, elapsed time.Duration, cpus int, up, down uint64) usage {
	r := usage{processSample: b}
	if elapsed <= 0 {
		return r
	}
	r.upload = float64(up) / 1024 / elapsed.Seconds()
	r.download = float64(down) / 1024 / elapsed.Seconds()
	r.rates = true
	if a.valid && b.valid && b.cpu >= a.cpu && cpus > 0 {
		r.cpuPercent = 100 * float64(b.cpu-a.cpu) / float64(elapsed) / float64(cpus)
		r.cpuReady = true
	}
	return r
}
func formatMiB(n uint64) string {
	if n == 0 {
		return "N/A"
	}
	whole, frac, _ := strings.Cut(fmt.Sprintf("%.2f", float64(n)/(1<<20)), ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	return whole + "." + frac + " MiB"
}
