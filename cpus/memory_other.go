//go:build !windows

package cpus

import "os"

func physical() int64 {
	b, _ := os.ReadFile("/proc/meminfo") // only Linux has it
	return memTotal(b)
}
