package cpus

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAvailable(t *testing.T) {
	const v2 = "30 23 0:26 / /sys/fs/cgroup rw,nosuid - cgroup2 cgroup2 rw,nsdelegate\n"
	const v1 = "31 23 0:27 / /sys/fs/cgroup/memory rw - cgroup cgroup rw,memory\n32 23 0:28 / /sys/fs/cgroup/cpu,cpuacct rw - cgroup cgroup rw,cpu,cpuacct\n"
	const all = 16 << 30
	for _, c := range []struct {
		name  string
		files map[string]string
		all   int64
		want  Memory
	}{
		{"no control groups", nil, all, Memory{all, false}},
		{"unknown", nil, 0, Memory{}},
		{"no limit", map[string]string{"proc/self/cgroup": "0::/", "proc/self/mountinfo": v2, "sys/fs/cgroup/memory.max": "max"}, all, Memory{all, false}},
		{"container", map[string]string{"proc/self/cgroup": "0::/", "proc/self/mountinfo": v2, "sys/fs/cgroup/memory.max": "2147483648"}, all, Memory{2 << 30, true}},
		{"container of an unknown computer", map[string]string{"proc/self/cgroup": "0::/", "proc/self/mountinfo": v2, "sys/fs/cgroup/memory.max": "2147483648"}, 0, Memory{2 << 30, true}},
		{"more than there is", map[string]string{"proc/self/cgroup": "0::/", "proc/self/mountinfo": v2, "sys/fs/cgroup/memory.max": "34359738368"}, all, Memory{all, false}},
		{"limit further out", map[string]string{"proc/self/cgroup": "0::/panel/game", "proc/self/mountinfo": v2, "sys/fs/cgroup/panel/game/memory.max": "max",
			"sys/fs/cgroup/panel/memory.max": "1073741824"}, all, Memory{1 << 30, true}},
		{"old kind", map[string]string{"proc/self/cgroup": "5:memory:/x\n4:cpu,cpuacct:/x", "proc/self/mountinfo": v1, "sys/fs/cgroup/memory/x/memory.limit_in_bytes": "3221225472",
			"sys/fs/cgroup/memory/memory.limit_in_bytes": "9223372036854771712"}, all, Memory{3 << 30, true}},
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
		if got := available(dir, c.all); got != c.want {
			t.Errorf("%s: %+v, not %+v", c.name, got, c.want)
		}
	}
	if n := memTotal([]byte("MemTotal:       16304480 kB\nMemFree:  1 kB\n")); n != 16304480<<10 {
		t.Error(n)
	}
	if m := Available(); m.Bytes < 256<<20 || m.Bytes > 1<<50 {
		t.Errorf("this computer has %d bytes?", m.Bytes)
	}
}
