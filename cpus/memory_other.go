//go:build !windows

package cpus

import (
	"bytes"
	"os"
	"path/filepath"
)

func physical() int64 {
	b, _ := os.ReadFile("/proc/meminfo") // only Linux has it
	return memTotal(b)
}

func unused(root string) (left, all int64) {
	b, _ := os.ReadFile(filepath.Join(root, "proc", "meminfo"))
	if !bytes.Contains(b, []byte("MemAvailable:")) {
		return 0, 0
	}
	return field(b, "MemAvailable") << 10, memTotal(b)
}
