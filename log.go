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
	return &logger{mu: &sync.Mutex{}, out: io.MultiWriter(os.Stdout, f), level: &slog.LevelVar{}}, func() { f.Close() }, nil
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
