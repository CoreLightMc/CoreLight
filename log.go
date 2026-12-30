package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// logger writes short lines to the window and to server.log.
type logger struct {
	mu           *sync.Mutex
	out, console io.Writer
	color        bool
	level        *slog.LevelVar
	attrs        []slog.Attr
}

func openLog(dir string) (*logger, func(), error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	path := filepath.Join(dir, "server.log")
	if st, err := os.Stat(path); err == nil && st.Size() > 20<<20 { // keep one old log
		os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, nil, err
	}
	w := &window{lines: make(chan []byte, 2000), done: make(chan struct{})}
	go w.run()
	return &logger{mu: &sync.Mutex{}, out: f, console: w, color: terminalColor(), level: &slog.LevelVar{}}, func() { w.close(); f.Close() }, nil
}

// window writes to the server's window. While someone marks text in it, Windows lets nothing be written, and the server must go on
// meanwhile. What there's no room for is only in the file.
type window struct {
	lines chan []byte
	done  chan struct{}
}

func (w *window) Write(b []byte) (int, error) {
	select {
	case w.lines <- bytes.Clone(b):
	default:
	}
	return len(b), nil
}

func (w *window) run() {
	defer close(w.done)
	for b := range w.lines {
		if b == nil {
			return
		}
		os.Stdout.Write(b)
	}
}

// close waits until everything is written. What is written later goes nowhere.
func (w *window) close() {
	late := time.After(2 * time.Second)
	select {
	case w.lines <- nil:
	case <-late:
		return
	}
	select {
	case <-w.done:
	case <-late:
	}
}

func (l *logger) Enabled(_ context.Context, v slog.Level) bool { return v >= l.level.Level() }
func (l *logger) WithGroup(string) slog.Handler                { return l }
func (l *logger) WithAttrs(a []slog.Attr) slog.Handler {
	n := *l
	n.attrs = append(l.attrs[:len(l.attrs):len(l.attrs)], a...)
	return &n
}

func terminalColor() bool {
	if _, off := os.LookupEnv("NO_COLOR"); off || os.Getenv("TERM") == "dumb" {
		return false
	}
	if v := os.Getenv("FORCE_COLOR"); v != "" {
		return v != "0"
	}
	return supportsColor()
}

const (
	reset      = "\x1b[0m"
	white      = "\x1b[97m"
	cyan       = "\x1b[96m"
	green      = "\x1b[92m"
	purple     = "\x1b[38;5;183m"
	clockColor = "\x1b[38;5;103m"
)

var palette = map[string]string{
	"INFO": "\x1b[94m", "DEBUG": clockColor, "WORLD": "\x1b[32m", "PLUGIN": purple,
	"STATUS": purple, "NETWORK": cyan, "READY": green, "WARN": "\x1b[93m", "ERROR": "\x1b[91m",
}
var escapes = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\))?|[\x00-\x08\x0b-\x1f\x7f]`)
var values = regexp.MustCompile(`CoreLight|\bv?[0-9][0-9.,:/%a-zA-Z-]*|=[^ ]+`)

func paint(category, line string) string {
	if category == "STATUS" {
		parts := strings.Split(line, " | ")
		for i, p := range parts {
			label, value, ok := strings.Cut(p, ": ")
			if !ok {
				if title, value, found := strings.Cut(p, " "); found && title == "Download" {
					parts[i] = white + title + " " + cyan + value
					continue
				}
				parts[i] = cyan + p
				continue
			}
			shade := cyan
			if strings.Contains(label, "TPS") || strings.Contains(value, " TPS") {
				var tps float64
				if _, err := fmt.Sscan(value, &tps); err == nil {
					shade = green
					if tps < 18 {
						shade = palette["WARN"]
					}
					if tps < 15 {
						shade = palette["ERROR"]
					}
				}
			}
			if label == "Network" {
				value = strings.Replace(value, "Upload ", white+"Upload "+cyan, 1)
			}
			if label == "Memory" {
				value = strings.Replace(value, "RSS ", white+"RSS "+cyan, 1)
			}
			parts[i] = white + label + ": " + shade + value
		}
		return strings.Join(parts, white+" | ")
	}
	if title, value, ok := strings.Cut(line, ": "); ok {
		return white + title + ": " + cyan + value
	}
	return white + values.ReplaceAllStringFunc(line, func(s string) string {
		if s == "CoreLight" {
			return purple + s + white
		}
		return cyan + s + white
	})
}

func (l *logger) Handle(_ context.Context, r slog.Record) error {
	category := r.Level.String()
	var msg, file, screen strings.Builder
	msg.WriteString(r.Message)
	write := func(a slog.Attr) bool {
		if a.Key == "category" && palette[a.Value.String()] != "" && r.Level == slog.LevelInfo {
			category = a.Value.String()
			return true
		}
		if a.Key == "stack" {
			fmt.Fprintf(&msg, "\n%s", a.Value)
		} else if s := a.Value.String(); strings.ContainsAny(s, " \n\"") {
			fmt.Fprintf(&msg, " %s=%q", a.Key, s)
		} else {
			fmt.Fprintf(&msg, " %s=%s", a.Key, s)
		}
		return true
	}
	for _, a := range l.attrs {
		write(a)
	}
	r.Attrs(write)
	plain := escapes.ReplaceAllString(strings.ReplaceAll(msg.String(), "\r", "\n"), "")
	stamp := r.Time.Format("15:04:05")
	date := r.Time.Format("2006-01-02 15:04:05.000")
	for line := range strings.SplitSeq(plain, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fmt.Fprintf(&file, "[%s] [%s] %s\n", date, category, line)
		if l.color {
			fmt.Fprintf(&screen, "%s[%s] %s[%s] %s%s\n", clockColor, stamp, palette[category], category, paint(category, line), reset)
		} else {
			fmt.Fprintf(&screen, "[%s] [%s] %s\n", stamp, category, line)
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err := io.WriteString(l.out, file.String())
	if l.console != nil {
		_, e := io.WriteString(l.console, screen.String())
		if err == nil {
			err = e
		}
	}
	return err
}
