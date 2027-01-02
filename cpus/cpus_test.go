package cpus

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestQuota(t *testing.T) {
	const v2mount = "30 23 0:26 / /sys/fs/cgroup rw,nosuid - cgroup2 cgroup2 rw,nsdelegate\n"
	for _, c := range []struct {
		name  string
		files map[string]string
		want  float64
	}{
		{"no control groups", nil, 0},
		{"no limit", map[string]string{"proc/self/cgroup": "0::/", "proc/self/mountinfo": v2mount, "sys/fs/cgroup/cpu.max": "max 100000"}, 0},
		{"container", map[string]string{"proc/self/cgroup": "0::/", "proc/self/mountinfo": v2mount, "sys/fs/cgroup/cpu.max": "150000 100000"}, 1.5},
		{"limit further out", map[string]string{"proc/self/cgroup": "0::/panel/server/game", "proc/self/mountinfo": v2mount,
			"sys/fs/cgroup/panel/server/game/cpu.max": "max 100000", "sys/fs/cgroup/panel/server/cpu.max": "400000 100000", "sys/fs/cgroup/panel/cpu.max": "50000 100000"}, 0.5},
		{"part of the tree", map[string]string{"proc/self/cgroup": "0::/docker/abc/in", "proc/self/mountinfo": "30 23 0:26 /docker/abc /sys/fs/cgroup ro - cgroup2 cgroup rw\n",
			"sys/fs/cgroup/in/cpu.max": "200000 100000", "sys/fs/cgroup/cpu.max": "300000 100000"}, 2},
		{"old kind", map[string]string{"proc/self/cgroup": "5:memory:/x\n4:cpu,cpuacct:/x\n0::/", "proc/self/mountinfo": "31 23 0:27 / /sys/fs/cgroup/memory rw - cgroup cgroup rw,memory\n32 23 0:28 / /sys/fs/cgroup/cpu,cpuacct rw - cgroup cgroup rw,cpu,cpuacct\n",
			"sys/fs/cgroup/cpu,cpuacct/x/cpu.cfs_quota_us": "250000", "sys/fs/cgroup/cpu,cpuacct/x/cpu.cfs_period_us": "100000", "sys/fs/cgroup/cpu,cpuacct/cpu.cfs_quota_us": "-1"}, 2.5},
		{"another container's path", map[string]string{"proc/self/cgroup": "0::/../other", "proc/self/mountinfo": v2mount, "sys/fs/cgroup/cpu.max": "100000 100000"}, 1},
		{"nonsense", map[string]string{"proc/self/cgroup": "a\n::\n0::", "proc/self/mountinfo": "x - cgroup2\n - \n" + v2mount, "sys/fs/cgroup/cpu.max": "a b c"}, 0},
	} {
		dir := t.TempDir()
		for name, content := range c.files {
			p := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := quota(dir); got != c.want {
			t.Errorf("%s: %v, not %v", c.name, got, c.want)
		}
	}
}

func TestUse(t *testing.T) {
	before := runtime.GOMAXPROCS(0)
	defer runtime.GOMAXPROCS(before)
	if b := Use(1); b.CPUs != 1 || runtime.GOMAXPROCS(0) != 1 {
		t.Errorf("%+v", b)
	}
	if b := Use(1000000); b.CPUs > runtime.NumCPU() || b.CPUs < 1 || b.Quota == 0 && b.CPUs != runtime.NumCPU() || runtime.GOMAXPROCS(0) != b.CPUs {
		t.Errorf("%+v", b)
	}
	t.Setenv("GOMAXPROCS", "1")
	runtime.GOMAXPROCS(1)
	if b := Use(0); b.CPUs != 1 || b.Reason != "GOMAXPROCS" {
		t.Errorf("%+v", b)
	}
}

func TestAutoBudget(t *testing.T) {
	t.Setenv("GOMAXPROCS", "")
	for _, c := range []struct {
		want, have int
		quota      float64
		expect     int
	}{{0, 64, 0, 4}, {0, 64, 8, 4}, {0, 8, 1.5, 2}, {0, 2, 0.2, 1}, {0, 1, 0, 1}, {8, 16, 0, 8}, {6, 16, 2, 2}} {
		if got := budget(c.want, c.have, c.have, c.quota); got.CPUs != c.expect {
			t.Errorf("%+v: %+v", c, got)
		}
	}
}

func TestStartupResources(t *testing.T) {
	root := t.TempDir()
	write := func(name, data string) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("proc/self/cgroup", "0::/panel/world")
	write("proc/self/mountinfo", "30 23 0:26 / /sys/fs/cgroup rw - cgroup2 cgroup2 rw")
	write("sys/fs/cgroup/panel/world/pids.max", "max")
	write("sys/fs/cgroup/panel/pids.max", "128")
	write("sys/fs/cgroup/panel/pids.current", "126")
	if n := threadSlots(root); n != 2 || checkStart(0, Memory{}, n) == nil {
		t.Errorf("parent group with 2 slots left: %d", n)
	}
	if checkStart(0, Memory{}, -1) != nil || checkStart(0, Memory{Bytes: 1 << 30}, -1) == nil {
		t.Error("unknown memory and zero available memory must be distinct")
	}
	if err := checkStart(256<<20, Memory{Bytes: 1 << 30}, 5); err != nil {
		t.Fatal(err)
	}
}
