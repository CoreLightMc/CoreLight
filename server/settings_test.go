package server

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"corelight/cpus"

	"gopkg.in/yaml.v3"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// What is missing in the files must have the same value as in the files that a new server gets.
func TestDefaultSettings(t *testing.T) {
	fresh, sparse := t.TempDir(), t.TempDir()
	write(t, sparse, "server.properties", "server-port=19132")
	write(t, sparse, settingsFile, "worlds: []\n")
	a, err := loadConfig(fresh)
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadConfig(sparse)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.notes)+len(b.notes) > 0 {
		t.Error(a.notes, b.notes)
	}
	// Empty and nil lists mean the same.
	for _, c := range []*Config{&a, &b} {
		c.LevelSeed = 0
		for _, l := range []*[]string{&c.Worlds, &c.ReadOnlyWorlds, &c.Proxies, &c.DisabledPlugins, &c.Ticking.Worlds, &c.Ticking.Not, &c.NetherNet.Addresses} {
			if len(*l) == 0 {
				*l = nil
			}
		}
	}
	a.MySQL, a.Redis = b.MySQL, b.Redis // these have their defaults elsewhere
	if !reflect.DeepEqual(a, b) {
		t.Errorf("%+v\n%+v", a, b)
	}
	if a.Motd != "CoreLight" || a.SubMotd != "CoreLight" || len(a.Protocols) != 0 {
		t.Errorf("%q %q %v", a.Motd, a.SubMotd, a.Protocols)
	}
	// The new settings can be found in an old file, once.
	p := read(t, sparse, "server.properties")
	if !strings.HasPrefix(p, "server-port=19132\n#") || !strings.Contains(p, "\nsub-motd=CoreLight\n") || !strings.Contains(p, "protocol=766-975") || !strings.HasSuffix(p, "\nprotocol=all\n") || strings.Contains(p, "\npvp") {
		t.Error(p)
	}
	if _, err := loadConfig(sparse); err != nil || read(t, sparse, "server.properties") != p {
		t.Error("the settings were added again", err)
	}
}

const oldSettings = `# my own notes
worlds: [lobby, mine]   # two of them
proxies:
  - 127.0.0.1
compression-level: 3
# this one is important
save-player-data: false
performance:
  cpu: 2
  workers: 5 # measured
mysql:
  host: db.example
  user: me
  password: "p#ss: word"
chunk-ticking:
  worlds: ["*"]
`

func TestSettingsMove(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, oldSettingsFile, oldSettings)
	c, err := loadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	check := func(c Config) {
		t.Helper()
		if !reflect.DeepEqual(c.Worlds, []string{"lobby", "mine"}) || !reflect.DeepEqual(c.Proxies, []string{"127.0.0.1"}) || c.CompressionLevel != 3 || c.CompressionThreshold != 256 || c.SavePlayerData ||
			c.Performance.CPU != 2 || c.Performance.Workers != (workerNumbers{Chunks: 5}) || c.MySQL.Password != "p#ss: word" || c.MySQL.Host != "db.example" || !reflect.DeepEqual(c.Ticking.Worlds, []string{"*"}) || c.Ticking.Radius != 3 {
			t.Errorf("%+v", c)
		}
	}
	check(c)
	if len(c.notes) != 1 {
		t.Error(c.notes)
	}
	if read(t, dir, oldSettingsFile+".old") != oldSettings {
		t.Error("the old file isn't kept as it was")
	}
	now := read(t, dir, settingsFile)
	for _, want := range []string{"# my own notes", "# two of them", "# this one is important", "# measured", "chunks: 5", "memory: auto", "slow-players: auto", "moves-per-tick: 150", "transports: [raknet]", "# Making and encoding chunks."} {
		if strings.Count(now, want) != 1 {
			t.Errorf("%q is there %d times", want, strings.Count(now, want))
		}
	}
	if t.Failed() {
		t.Log(now)
	}
	// The next start uses the new file alone, and says so if someone puts an old one next to it.
	if c, err = loadConfig(dir); err != nil || len(c.notes) != 0 {
		t.Error(err, c.notes)
	}
	check(c)
	write(t, dir, oldSettingsFile, "worlds: [other]\n")
	if c, err = loadConfig(dir); err != nil || len(c.notes) != 1 {
		t.Error(err, c.notes)
	}
	check(c)
}

// Whatever an old file looks like, its values stay.
func TestRenewSettings(t *testing.T) {
	for _, old := range []string{"", "# nothing\n", "{}", "debug: true", "performance: {cpu: auto, workers: auto}\n", "performance: {workers: 3}\r\nworlds: [a]\r\n", "performance:\n", "mysql:\n  user: x\n", defaultYAML,
		"a: &x [lobby]\nworlds: *x\n", "worlds: [\"ünï\"]\nmystery: {deep: [1, 2]}\n"} {
		b, err := renewSettings([]byte(old))
		if err != nil {
			t.Errorf("%q: %v", old, err)
			continue
		}
		var before, after Config
		yaml.Unmarshal([]byte(defaultYAML), &before)
		if err := yaml.Unmarshal([]byte(old), &before); err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal([]byte(defaultYAML), &after); err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(b, &after); err != nil || !reflect.DeepEqual(before, after) {
			t.Errorf("%q became %s: %v", old, b, err)
		}
		if strings.Contains(old, "mystery") && !bytes.Contains(b, []byte("mystery")) {
			t.Error("something unknown was lost")
		}
	}
	dir := t.TempDir()
	write(t, dir, oldSettingsFile, "worlds: [a\n")
	if _, err := loadConfig(dir); err == nil || !strings.Contains(err.Error(), oldSettingsFile) {
		t.Error("a broken file is taken:", err)
	}
	if read(t, dir, oldSettingsFile) != "worlds: [a\n" {
		t.Error("the broken file was changed")
	}
	if _, err := os.Stat(filepath.Join(dir, settingsFile)); err == nil {
		t.Error("a new file was made from a broken one")
	}
}

func TestWrongSettings(t *testing.T) {
	for _, in := range []string{"performance: {memory: 100M}", "performance: {memory: lots}", "performance: {memory: 0%}", "performance: {memory: 101%}", "performance: {memory: -5}", "performance: {memory: NaN}",
		"performance: {workers: 0}", "performance: {workers: {chunks: 1000}}", "performance: {workers: {files: -1}}", "performance: {queues: {async: 100000}}", "performance: {queues: {chunk-writes: 2}}", "performance: {queues: {slow-player: 1K}}"} {
		dir := t.TempDir()
		write(t, dir, settingsFile, in)
		if _, err := loadConfig(dir); err == nil {
			t.Errorf("%s is taken", in)
		}
	}
	dir := t.TempDir()
	write(t, dir, "server.properties", "protocol=767\n")
	if _, err := loadConfig(dir); err == nil || !strings.Contains(err.Error(), "766") {
		t.Error("an unknown protocol is taken:", err)
	}
	dir = t.TempDir()
	write(t, dir, settingsFile, "worlsd: [a]\nperformance:\n  cpus: 2\n")
	c, err := loadConfig(dir)
	if err != nil || len(c.notes) != 2 || !strings.Contains(c.notes[0], "line 1: there is no setting worlsd") {
		t.Error(err, c.notes)
	}
}

func TestMemorySetting(t *testing.T) {
	t.Setenv("GOMEMLIMIT", "")
	before := cpus.Kept()
	defer func() {
		if before == 0 {
			before = 1<<63 - 1
		}
		cpus.KeepTo(before)
	}()
	const gb = 1 << 30
	for _, c := range []struct {
		set  string
		have cpus.Memory
		want int64
	}{
		{"auto", cpus.Memory{Bytes: 4 * gb}, 2 * gb},
		{"auto", cpus.Memory{Bytes: 128 * gb}, 2 * gb},
		{"auto", cpus.Memory{Bytes: 20 * gb, Container: true}, 2 * gb},
		{"auto", cpus.Memory{Bytes: 2000 << 20, Container: true}, 1000 << 20},
		{"auto", cpus.Memory{}, 0},
		{"3G", cpus.Memory{Bytes: 8 * gb}, 3 * gb},
		{"3GB", cpus.Memory{}, 3 * gb},
		{"1024", cpus.Memory{Bytes: 8 * gb}, gb},
		{"1.5g", cpus.Memory{Bytes: 8 * gb}, gb * 3 / 2},
		{"50%", cpus.Memory{Bytes: 8 * gb}, 4 * gb},
		{"16G", cpus.Memory{Bytes: 8 * gb}, 8 * gb / 100 * 95}, // there isn't more
	} {
		var m memorySize
		if err := yaml.Unmarshal([]byte(c.set), &m); err != nil {
			t.Fatal(c.set, err)
		}
		if got, why := memoryLimitAt(m, c.have, 0); got != c.want {
			t.Errorf("%s of %+v: %d (%s), expected %d", c.set, c.have, got, why, c.want)
		}
		if got := newMemory(m, c.have); got.limit != cpus.Kept() {
			t.Errorf("Go keeps to %d, expected %d", cpus.Kept(), got.limit)
		}
	}
	have := cpus.Memory{Bytes: 8 * gb, Container: true}
	if n, _ := memoryLimitAt(memorySize{}, have, 768<<20); n != 384<<20 {
		t.Errorf("shared container budget: %d", n)
	}
	if n, _ := memoryLimitAt(memorySize{}, have, 300<<20); n != leastMemory {
		t.Errorf("minimum budget: %d", n)
	}
	if n, _ := memoryLimitAt(memorySize{share: 0.5}, have, gb); n != 4*gb {
		t.Errorf("explicit percentage: %d", n)
	}
}
