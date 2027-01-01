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
func memTotal(b []byte) int64 { return field(b, "MemTotal") << 10 }

// KeepTo makes Go collect garbage in time to stay below a limit. What is really in use can still become more than that.
func KeepTo(bytes int64) { debug.SetMemoryLimit(bytes) }

// Kept is the limit that Go keeps to now, or 0 if there's none.
func Kept() int64 {
	if n := debug.SetMemoryLimit(-1); n < 1<<62 {
		return n
	}
	return 0
}

// Free finds out how much memory is left for the program, and of how much: in the computer, or in the container if there's less.
// Bytes is 0 if nobody knows it.
func Free() (left int64, all Memory) { return freeIn("/") }

func freeIn(root string) (left int64, all Memory) {
	left, total := unused(root)
	all = Memory{Bytes: total}
	read := func(dir, name string) int64 {
		b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(dir), name))
		n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		if err != nil || n < 0 || n >= 1<<60 {
			return -1
		}
		return n
	}
	groups(root, "memory", func(dir string, v2 bool) {
		limit, used, cache := "memory.limit_in_bytes", "memory.usage_in_bytes", "total_inactive_file"
		if v2 {
			limit, used, cache = "memory.max", "memory.current", "inactive_file"
		}
		most, now := read(dir, limit), read(dir, used)
		if most <= 0 || now < 0 {
			return
		}
		// Files that were read count as well, but the system takes them back as soon as somebody needs the memory.
		b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(dir), "memory.stat"))
		if n := max(0, most-now+field(b, cache)); all.Bytes == 0 || n < left {
			left, all = n, Memory{most, true}
		}
	})
	return left, all
}

// field returns the number behind a name in a file with a name and a number in every line.
func field(b []byte, name string) int64 {
	for line := range strings.Lines(string(b)) {
		if f := strings.Fields(line); len(f) >= 2 && strings.TrimSuffix(f[0], ":") == name {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			return n
		}
	}
	return 0
}

// Kills is how many programs the system has ended because there was no memory left, since it was started: in the containers that this
// program is in, and altogether. Only Linux counts them.
func Kills() (here, all int64) { return killsIn("/") }

func killsIn(root string) (here, all int64) {
	b, _ := os.ReadFile(filepath.Join(root, "proc", "vmstat"))
	all = field(b, "oom_kill")
	groups(root, "memory", func(dir string, v2 bool) {
		name := "memory.oom_control"
		if v2 {
			name = "memory.events"
		}
		b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(dir), name))
		here = max(here, field(b, "oom_kill")) // the outer ones count the inner ones as well
	})
	return here, all
}
