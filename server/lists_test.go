package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Lists that were written by hand work whatever the editor does, and only what changes is written.
func TestLists(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"ops.txt": "\xef\xbb\xbfSteve\r\n# a note\r\n\r\nAlex=true\r\n", "bans.json": "\xef\xbb\xbf[]"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var l lists
	if err := l.load(dir); err != nil {
		t.Fatal(err)
	}
	if !l.isOp("steve") || !l.isOp("ALEX") || l.isOp("# a note") || l.isOp("") {
		t.Error(l.ops)
	}
	if err := l.change(func() {
		l.bans = append(l.bans, Ban{Name: "Bad", Date: time.Now()}, Ban{Name: "Late", Until: time.Now().Add(-time.Second)})
	}); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(filepath.Join(dir, "bans.json"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if err := l.change(func() { l.ops = toggleName(l.ops, "New", true) }); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(filepath.Join(dir, "bans.json")); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Error("the bans were written although they didn't change", err)
	}
	var again lists
	if err := again.load(dir); err != nil {
		t.Fatal(err)
	}
	if _, yes := again.banned("bad"); !yes || !again.isOp("new") || !again.isOp("steve") {
		t.Error(again.ops, again.bans)
	}
	if _, yes := again.banned("late"); yes {
		t.Error("that ban is over")
	}
	// If the disk refuses, the old file stays.
	if err := os.Mkdir(filepath.Join(dir, "bans.json.tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := l.change(func() { l.pardon("Bad") }); err == nil {
		t.Error("nobody says that the file couldn't be written")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "bans.json")); !strings.Contains(string(b), "Bad") {
		t.Error("the old file is gone")
	}
}
