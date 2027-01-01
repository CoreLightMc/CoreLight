package server

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type records struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (r *records) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.b.Write(b)
}

func (r *records) has(parts ...string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for line := range strings.Lines(r.b.String()) {
		all := true
		for _, p := range parts {
			all = all && strings.Contains(line, p)
		}
		if all {
			return true
		}
	}
	return false
}

func startLogged(t *testing.T, plugins ...Plugin) (*Server, *records) {
	t.Helper()
	dir, log := t.TempDir(), &records{}
	os.WriteFile(filepath.Join(dir, "server.properties"), []byte("server-ip=127.0.0.1\nserver-port=0\nlevel-name=home\n"), 0o644)
	registered = plugins
	s, err := Start(dir, slog.New(slog.NewTextHandler(log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return s, log
}

func hangHere(until chan struct{}) { <-until }

// Something that doesn't end keeps its world from telling anything, so somebody else must.
func TestStuck(t *testing.T) {
	was, wasSave := stuckAfter, saveAnyway
	stuckAfter, saveAnyway = time.Second, 2*time.Second
	defer func() { stuckAfter, saveAnyway = was, wasSave }()
	until, end := make(chan struct{}), make(chan struct{})
	s, log := startLogged(t, Plugin{Name: "Slow", Enable: func(*Context) error { return nil }, Disable: func(*Context) { hangHere(end) }})
	time.Sleep(1500 * time.Millisecond)
	if log.has("stuck") {
		t.Fatal("nothing is stuck yet")
	}
	s.defaultWorld.Do(func() { hangHere(until) })
	eventually(t, "nobody tells that the world is stuck", func() bool { return log.has("level=ERROR", "the world home is stuck", "hangHere") })
	if log.has("the server is stuck") {
		t.Error("the server isn't stuck")
	}
	close(until)
	eventually(t, "nobody tells that it goes on", func() bool { return log.has("goes on after it was stuck", "loop=home") })

	s.StopBecause("the test is over")
	eventually(t, "nobody tells that the plugin doesn't end", func() bool { return log.has("the server is stuck", "hangHere") })
	eventually(t, "the worlds aren't saved meanwhile", func() bool { return log.has("the worlds are being saved meanwhile") })
	close(end)
	stop(t, s)
	if !log.has("Stopping CoreLight: the test is over") {
		t.Error("the log doesn't say why it was stopped")
	}
}

// When memory is nearly used up, a file tells what has it.
func TestMemoryReport(t *testing.T) {
	s, log := startLogged(t)
	defer stop(t, s)
	s.Do(func() { n, _ := s.memory.used(); s.memory.limit = n })
	eventually(t, "there's no report", func() bool { return log.has("what needs the memory is in crashes/memory-") })
	files, _ := filepath.Glob(filepath.Join(s.Path, "crashes", "memory-*.txt"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	if b, _ := os.ReadFile(files[0]); !strings.Contains(string(b), "what has the memory") || !strings.Contains(string(b), " MB  ") || !strings.Contains(string(b), "Uptime") {
		t.Error(string(b))
	}
}
