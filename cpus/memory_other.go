//go:build !windows

package cpus

import (
	"os"
	"path/filepath"
)

func physical() int64 {
	b, _ := os.ReadFile("/proc/meminfo") // only Linux has it
	return memTotal(b)
}

func unused(root string) (left, all int64) {
	b, _ := os.ReadFile(filepath.Join(root, "proc", "meminfo"))
	return field(b, "MemAvailable") << 10, memTotal(b)
}
