package server

import (
	"testing"
	"time"
)

func TestStatusRates(t *testing.T) {
	r := rates(processSample{valid: true}, processSample{valid: true, cpu: time.Second}, 2*time.Second, 4, 4096, 1024)
	if !r.cpuReady || r.cpuPercent != 12.5 || r.upload != 2 || r.download != 0.5 {
		t.Fatal(r)
	}
	if rates(processSample{}, processSample{}, 0, 0, 0, 0).rates {
		t.Fatal("missing interval")
	}
	if formatMiB(3087<<20) != "3,087.00 MiB" || formatMiB(0) != "N/A" {
		t.Fatal("memory")
	}
}
func TestStatusWindows(t *testing.T) {
	var m meter
	start := time.Now()
	m.start(start.Add(tickTime))
	if m.report(start, time.Minute).text() != "N/A" {
		t.Fatal("no samples")
	}
	for i := range 100 {
		d := time.Millisecond
		if i == 99 {
			d = 10 * time.Millisecond
		}
		at := start.Add(time.Duration(i) * tickTime)
		m.tick(at, at, d, 0)
	}
	r := m.report(start.Add(5*time.Second), time.Minute)
	if r.tps != 20 || r.p99 != time.Millisecond || r.avg != 1090*time.Microsecond || r.load != 2.18 {
		t.Fatal(r)
	}
	if got := m.report(start.Add(10*time.Second), 5*time.Second); got.count != 0 || got.text() != "0.00 (0.00%)" {
		t.Fatal(got)
	}
	if got := m.report(start.Add(10*time.Second), time.Minute); got.tps != 10 {
		t.Fatal(got)
	}
}
