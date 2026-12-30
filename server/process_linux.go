package server

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func processUsage() processSample {
	var p processSample
	var r syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &r) == nil {
		p.cpu = time.Duration(r.Utime.Nano() + r.Stime.Nano())
		p.valid = true
	}
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return p
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		key, value, _ := strings.Cut(line, ":")
		switch key {
		case "VmRSS", "VmSize", "Threads":
			parts := strings.Fields(value)
			if len(parts) == 0 {
				continue
			}
			n, err := strconv.ParseUint(parts[0], 10, 64)
			if err != nil {
				continue
			}
			switch key {
			case "VmRSS":
				p.rss = n << 10
			case "VmSize":
				p.virtual = n << 10
			case "Threads":
				p.threads = int(n)
			}
		}
	}
	return p
}
