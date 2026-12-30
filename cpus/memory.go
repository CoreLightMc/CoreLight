package cpus

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
)

// Memory is how much memory there is for the program.
type Memory struct {
	// Bytes is what there is altogether, or 0 if nobody knows.
	Bytes int64
	// Container tells that it's the limit of a container and not all memory of the computer.
	Container bool
}

// Available finds out how much memory there is.
func Available() Memory { return available("/", physical()) }

func available(root string, all int64) Memory {
	m := Memory{Bytes: all}
	limit := func(s string) {
		// Without a limit it's "max", or a number that no computer has.
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil && n > 0 && n < 1<<60 && (m.Bytes == 0 || n < m.Bytes) {
			m = Memory{n, true}
		}
	}
	groups(root, "memory", func(dir string, v2 bool) {
		name := "memory.limit_in_bytes"
		if v2 {
			name = "memory.max"
		}
		b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(dir), name))
		limit(string(b))
	})
	return m
}

// memTotal reads /proc/meminfo.
func memTotal(b []byte) int64 {
	for line := range strings.Lines(string(b)) {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemTotal:" {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			return n << 10
		}
	}
	return 0
}

// KeepTo makes Go collect garbage in time to stay below a limit. What is really in use can still become more than that.
func KeepTo(bytes int64) { debug.SetMemoryLimit(bytes) }

// Kept is the limit that Go keeps to now, or 0 if there's none.
func Kept() int64 {
	if n := debug.SetMemoryLimit(-1); n < 1<<62 {
		return n
	}
	return 0
}
