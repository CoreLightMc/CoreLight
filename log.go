package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// logger writes short lines to the window and to server.log.
type logger struct {
	mu    *sync.Mutex
	out   io.Writer
	level *slog.LevelVar
	attrs []slog.Attr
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
	return &logger{mu: &sync.Mutex{}, out: io.MultiWriter(f, w), level: &slog.LevelVar{}}, func() { w.close(); f.Close() }, nil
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

func (l *logger) Handle(_ context.Context, r slog.Record) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s [%s] %s", r.Time.Format(time.DateTime), r.Level, r.Message)
	write := func(a slog.Attr) bool {
		if a.Key == "stack" {
			fmt.Fprintf(&b, "\n%s", a.Value)
		} else if s := a.Value.String(); bytes.ContainsAny([]byte(s), " \n\"") {
			fmt.Fprintf(&b, " %s=%q", a.Key, s)
		} else {
			fmt.Fprintf(&b, " %s=%s", a.Key, s)
		}
		return true
	}
	for _, a := range l.attrs {
		write(a)
	}
	r.Attrs(write)
	b.WriteByte('\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err := l.out.Write(b.Bytes())
	return err
}
