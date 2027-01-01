package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestConsoleAndFile(t *testing.T) {
	for _, color := range []bool{false, true} {
		var file, console bytes.Buffer
		h := &logger{mu: new(sync.Mutex), out: &file, console: &console, color: color, level: new(slog.LevelVar)}
		r := slog.NewRecord(time.Date(2026, 12, 30, 1, 2, 3, 456789000, time.UTC), slog.LevelInfo, "Current TPS: 20.00 (0.50%)\r\n\x1b[31mCPU: 1%\x1b[0m", 0)
		r.Add("category", "STATUS")
		if err := h.Handle(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		want := "[01:02:03] [STATUS] Current TPS: 20.00 (0.50%)\n[01:02:03] [STATUS] CPU: 1%\n"
		if file.String() != strings.ReplaceAll(want, "01:02:03", "2026-12-30 01:02:03.456") || escapes.ReplaceAllString(console.String(), "") != want {
			t.Fatal(file.String(), console.String())
		}
		for _, code := range []string{purple, green, cyan, white, clockColor} {
			if strings.Contains(console.String(), code) != color {
				t.Fatal(console.String())
			}
		}
	}
}
func TestReportPalette(t *testing.T) {
	for _, test := range []struct{ tag, line, part string }{
		{"SYSTEM", "CoreLight stopped. Bye!", purple + "Bye!"},
		{"JOIN", "Alex Smith joined the game", cyan + "Alex Smith"},
		{"LEAVE", "Alex Smith left the game", cyan + "Alex Smith"},
		{"STATUS", "Current TPS: 17.00 (5.00%)", palette["WARN"] + "17.00"},
		{"STATUS", "Current TPS: 12.00 (3.00%)", palette["ERROR"] + "12.00"},
		{"VERSION", "CoreLight: v0.7.8", purple + "CoreLight"},
	} {
		got := paint(test.tag, test.line)
		if !strings.Contains(got, test.part) || escapes.ReplaceAllString(got, "") != test.line {
			t.Fatal(got)
		}
	}
}

func TestTerminalFallback(t *testing.T) {
	t.Setenv("FORCE_COLOR", "1")
	t.Setenv("TERM", "dumb")
	if terminalColor() {
		t.Fatal("dumb terminal")
	}
	t.Setenv("TERM", "xterm")
	t.Setenv("NO_COLOR", "1")
	if terminalColor() {
		t.Fatal("NO_COLOR")
	}
}
func TestConcurrentRecords(t *testing.T) {
	var file, console bytes.Buffer
	log := slog.New(&logger{mu: new(sync.Mutex), out: &file, console: &console, level: new(slog.LevelVar)})
	var g sync.WaitGroup
	for i := range 32 {
		g.Go(func() { log.Info(fmt.Sprintf("%d\n%d", i, i)) })
	}
	g.Wait()
	lines := strings.Split(strings.TrimSpace(console.String()), "\n")
	if len(lines) != 64 {
		t.Fatal(len(lines))
	}
	for i := 0; i < len(lines); i += 2 {
		if lines[i] != lines[i+1] {
			t.Fatal(lines)
		}
	}
}

func testLog(t *testing.T) (log *slog.Logger, done func() (all, problems string)) {
	t.Helper()
	dir := t.TempDir()
	out, closeLog, err := openLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	return slog.New(out), func() (string, string) {
		closeLog()
		a, err := os.ReadFile(filepath.Join(dir, "server.log"))
		b, err2 := os.ReadFile(filepath.Join(dir, "errors.log"))
		if err != nil || err2 != nil {
			t.Fatal(err, err2)
		}
		return string(a), string(b)
	}
}

// Problems are in a file of their own as well, with what to do, and the same one doesn't fill the log.
func TestProblems(t *testing.T) {
	log, done := testLog(t)
	crash := func() {
		defer func() {
			if r := recover(); r != nil {
				log.Error("tick crashed", "panic", r, "stack", string(debug.Stack()))
			}
		}()
		panicHere()
	}
	log.Info("nothing special")
	log.Warn("the file couldn't be written", "err", errors.New("write x: no space left on device"))
	for i := range 300 {
		crash()
		log.Error("another one", "chunk", i)
	}
	log.Error("different")
	all, bad := done()
	if !strings.Contains(all, "nothing special") || strings.Contains(bad, "nothing special") {
		t.Error("errors.log is for problems only")
	}
	for _, text := range []string{all, bad} {
		if !strings.Contains(text, "[WARN] What to do: THE DISK IS FULL") || !strings.Contains(text, "different") {
			t.Error("there's no advice:", text)
		}
		if n := strings.Count(text, "[ERROR] tick crashed"); n != mostAlike {
			t.Error("the same crash is written", n, "times")
		}
		if !strings.Contains(text, "the same happened 295 more times: tick crashed") || !strings.Contains(text, "the same happened 295 more times: another one") {
			t.Error("nobody says how often it happened:", text)
		}
		if n := strings.Count(text, "log_test.go"); n < mostAlike || n > 4*mostAlike {
			t.Error("the stacks aren't readable:", text)
		}
	}
	if _, after, _ := strings.Cut(bad, "tick crashed"); !strings.Contains(strings.SplitN(after, "\n", 3)[1], "  at corelight.panicHere (") {
		t.Error("the stack doesn't begin with the place:", bad[:min(len(bad), 900)])
	}
}

func panicHere() { panic("here") }

// A server that runs for months must not fill the disk with its log.
func TestLogGrows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	g, err := openGrowing(path)
	if err != nil {
		t.Fatal(err)
	}
	g.most = 1000
	line := []byte(strings.Repeat("x", 99) + "\n")
	for range 55 {
		if _, err := g.Write(line); err != nil {
			t.Fatal(err)
		}
	}
	g.Close()
	a, err1 := os.Stat(path)
	b, err2 := os.Stat(path + ".old")
	if err1 != nil || err2 != nil || a.Size() > 1100 || b.Size() != 1100 {
		t.Fatal(a, b, err1, err2)
	}
	if _, err := g.Write(line); err == nil {
		t.Error("it was closed")
	}
}
