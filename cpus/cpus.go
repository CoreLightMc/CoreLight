// Package cpus finds out how much of the computer's CPUs and memory this program may use.
package cpus

import (
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Budget is what the program may use.
type Budget struct {
	// CPUs is how many logical CPUs may work at the same time, at least 1.
	CPUs int
	// Quota is how much CPU time a container may use, in CPUs, or 0 without a limit. It can be 1.5, for example.
	Quota float64
	// Reason says where the number comes from.
	Reason string
}

// Use finds the budget and makes Go keep to it. want is the number from the settings, or 0 to find it out.
//
// Go looks for the same limits by itself, but only at the innermost container, and it always takes 2 CPUs when the quota is
// smaller. With a quota of 1 that means: both work for half of the time, and then nothing works for the other half. That's
// good for programs without deadlines, but here it would delay the ticks.
func Use(want int) Budget {
	have := runtime.NumCPU() // those that the affinity allows
	now := runtime.GOMAXPROCS(0)
	b := budget(want, have, now, quota("/"))
	// Keep worker counts and the scheduler in sync even if Go would later refresh its own default.
	runtime.GOMAXPROCS(b.CPUs)
	return b
}

func budget(want, have, now int, quota float64) Budget {
	b := Budget{CPUs: have, Quota: quota, Reason: "all CPUs that the system allows"}
	if quota > 0 && quota < float64(have) {
		b.CPUs, b.Reason = max(1, int(math.Ceil(quota-0.05))), "the container's limit"
	}
	switch {
	case want > 0:
		if want > b.CPUs {
			b.Reason = "corelight.yml wants more than there are"
		} else {
			b.CPUs, b.Reason = want, "corelight.yml"
		}
	case os.Getenv("GOMAXPROCS") != "":
		if now <= b.CPUs {
			b.CPUs, b.Reason = now, "GOMAXPROCS"
		}
	case b.CPUs > 4:
		b.CPUs, b.Reason = 4, "auto; set performance.cpu to use more"
	}
	return b
}

// CheckStart runs before starting compilers or the crash monitor. Go needs multiple OS
// threads even with one logical CPU. A cgroup's PID limit includes all of these threads.
func CheckStart() error {
	left, all := Free()
	return checkStart(left, all, threadSlots("/"))
}

func checkStart(left int64, all Memory, slots int64) error {
	if all.Bytes > 0 && left < 256<<20 {
		return fmt.Errorf("only %d MiB of memory available at startup; free at least 256 MiB or increase the container memory limit", left>>20)
	}
	if slots >= 0 && slots < 5 {
		return fmt.Errorf("only %d process/thread slots available for startup and crash monitoring; raise the container's pids.max or stop other processes", slots)
	}
	return nil
}

// threadSlots returns -1 for unknown or unlimited, and zero for a full group.
func threadSlots(root string) int64 {
	left := int64(-1)
	groups(root, "pids", func(dir string, _ bool) {
		read := func(name string) (int64, error) {
			b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(dir), name))
			return strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		}
		limit, a := read("pids.max")
		used, b := read("pids.current")
		if a == nil && b == nil && limit >= 0 && used >= 0 && (left < 0 || limit-used < left) {
			left = max(0, limit-used)
		}
	})
	return left
}

// quota is the smallest limit of the control groups that this process is in, in CPUs, or 0 without any. root is "/" but for tests.
func quota(root string) float64 {
	read := func(p string) string {
		b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		return strings.TrimSpace(string(b))
	}
	least := 0.0
	limit := func(q, period string) {
		a, err1 := strconv.ParseFloat(q, 64) // "max" or -1 is no limit
		b, err2 := strconv.ParseFloat(period, 64)
		if err1 == nil && err2 == nil && a > 0 && b > 0 && (least == 0 || a/b < least) {
			least = a / b
		}
	}
	groups(root, "cpu", func(dir string, v2 bool) {
		if v2 {
			q, period, _ := strings.Cut(read(dir+"/cpu.max"), " ")
			limit(q, period)
		} else {
			limit(read(dir+"/cpu.cfs_quota_us"), read(dir+"/cpu.cfs_period_us"))
		}
	})
	return least
}

// groups calls f with the folder of each control group that this process is in, from the inside out. The older kind of groups
// (not v2) has a tree for each controller, such as cpu or memory.
func groups(root, controller string, f func(dir string, v2 bool)) {
	read := func(p string) string {
		b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		return strings.TrimSpace(string(b))
	}
	mine := strings.Split(read("proc/self/cgroup"), "\n")
	for line := range strings.Lines(read("proc/self/mountinfo")) {
		// 36 35 98:0 /root /mount/point rw,noatime master:1 - cgroup2 source options
		front, back, ok := strings.Cut(strings.TrimSpace(line), " - ")
		m, k := strings.Fields(front), strings.Fields(back)
		if !ok || len(m) < 5 || len(k) < 3 || k[0] != "cgroup2" && k[0] != "cgroup" {
			continue
		}
		v2 := k[0] == "cgroup2"
		if !v2 && !has(k[2], controller) {
			continue
		}
		for _, g := range mine {
			p := strings.SplitN(g, ":", 3) // 0::/path or 4:cpu,cpuacct:/path
			if len(p) != 3 || v2 != (p[1] == "") || !v2 && !has(p[1], controller) {
				continue
			}
			// The mount may show only a part of the tree.
			rel, inside := strings.CutPrefix(path.Clean(p[2]), strings.TrimSuffix(m[3], "/"))
			if !inside || strings.Contains(p[2], "..") {
				rel = ""
			}
			for at := path.Join("/", rel); ; at = path.Dir(at) {
				f(path.Join(m[4], at), v2)
				if at == "/" {
					break
				}
			}
		}
	}
}

func has(list, name string) bool {
	for s := range strings.SplitSeq(list, ",") {
		if s == name {
			return true
		}
	}
	return false
}
