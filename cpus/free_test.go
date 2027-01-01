package cpus

import (
	"os"
	"path/filepath"
	"testing"
)

// What is left and how often the system has ended programs is found in both kinds of containers.
func TestFreeAndKills(t *testing.T) {
	const mb = 1 << 20
	for name, c := range map[string]struct {
		files           map[string]string
		left, most      int64
		container       bool
		killed, killed2 int64
	}{
		"v2": {map[string]string{
			"proc/self/cgroup": "0::/game.slice/a\n", "proc/self/mountinfo": "30 23 0:26 / /sys/fs/cgroup rw - cgroup2 cgroup2 rw\n",
			"sys/fs/cgroup/game.slice/a/memory.max": "1073741824\n", "sys/fs/cgroup/game.slice/a/memory.current": "1048576000\n",
			"sys/fs/cgroup/game.slice/a/memory.stat": "anon 5\ninactive_file 104857600\n", "sys/fs/cgroup/game.slice/a/memory.events": "low 0\noom 4\noom_kill 3\n",
			"proc/vmstat": "nr 1\noom_kill 7\n"}, 124 * mb, 1024 * mb, true, 3, 7},
		"v2 without a limit": {map[string]string{
			"proc/self/cgroup": "0::/a\n", "proc/self/mountinfo": "30 23 0:26 / /sys/fs/cgroup rw - cgroup2 cgroup2 rw\n",
			"sys/fs/cgroup/a/memory.max": "max\n", "sys/fs/cgroup/a/memory.current": "1048576000\n"}, -1, -1, false, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for f, text := range c.files {
				p := filepath.Join(root, filepath.FromSlash(f))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			left, all := freeIn(root)
			if all.Container != c.container || c.container && (left != c.left || all.Bytes != c.most) {
				t.Errorf("%d MB of %d MB, %v", left/mb, all.Bytes/mb, all.Container)
			}
			if here, everywhere := killsIn(root); here != c.killed || everywhere != c.killed2 {
				t.Error("killed:", here, everywhere)
			}
		})
	}
}
