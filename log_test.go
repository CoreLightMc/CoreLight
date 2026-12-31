package main

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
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
