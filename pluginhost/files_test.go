package pluginhost

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"corelight/server"
)

// What a plugin has written or deleted counts, also while the disk doesn't work, and reaches it afterwards.
func TestFilesSurviveFailures(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "server.properties"), []byte("server-ip=127.0.0.1\nserver-port=0\n"), 0o644)
	var ctx *server.Context
	name := fmt.Sprint("files", len(server.Registered())) // plugins stay registered if the test is repeated
	server.Register(server.Plugin{Name: name, Version: "1.0.0", Enable: func(c *server.Context) error { ctx = c; return nil }})
	s, err := server.Start(dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Stop(); <-s.Stopped() }()
	f := &files{dir: filepath.Join(dir, "plugin_data", "files"), shared: &unsaved{patience: patience}}
	f.shared.budget.Limit = 1 << 20
	content := func(name string) string {
		b, err := f.read(name)
		if errors.Is(err, os.ErrNotExist) {
			return "-"
		} else if err != nil {
			t.Error(err)
		}
		return string(b)
	}
	change := func(name string, data []byte) {
		t.Helper()
		if err := f.change(ctx, name, data); err != nil {
			t.Error(err)
		}
	}
	change("old.txt", []byte("1"))
	change("gone/x.txt", []byte("1"))
	if err := f.waiting.Finish(5 * time.Second); err != nil {
		t.Fatal(err)
	}

	// Neither writing nor deleting works: a folder is in the way of each.
	block := filepath.Join(f.dir, "old.txt"+temporary)
	os.Mkdir(block, 0o755)
	gone := filepath.Join(f.dir, "gone", "x.txt")
	os.Remove(gone)
	os.MkdirAll(filepath.Join(gone, "y"), 0o755)
	change("old.txt", []byte("2"))
	change("gone/x.txt", nil)
	if err := f.waiting.Finish(700 * time.Millisecond); err == nil {
		t.Error("the failure isn't reported")
	}
	if got := content("old.txt") + content("gone/x.txt"); got != "2-" {
		t.Error("read", got)
	}
	change("old.txt", []byte("3"))
	if err := f.change(ctx, "old.txt", make([]byte, 1<<20)); err == nil || content("old.txt") != "3" {
		t.Error("too much was accepted:", err)
	}
	if got, err := f.list(""); err != nil || fmt.Sprint(got) != "[gone/ old.txt old.txt.tmp/]" {
		t.Error(got, err)
	}
	os.Remove(block)
	os.Remove(filepath.Join(gone, "y"))
	f.finish(ctx)
	if n, _ := f.waiting.Count(); n != 0 {
		t.Error(n, "files still wait")
	}
	if got := content("old.txt") + content("gone/x.txt"); got != "3-" {
		t.Error("on the disk:", got)
	}
}
