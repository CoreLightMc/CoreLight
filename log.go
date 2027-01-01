package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"corelight/internal/advice"
	"corelight/internal/statusstyle"
)

// logger writes short lines to the window and to server.log, and what is a problem also to errors.log.
type logger struct {
	mu           *sync.Mutex
	out, console io.Writer
	errors       io.Writer // nil without a file for them
	again        *repeats  // nil if everything is written
	color        bool
	level        *slog.LevelVar
	attrs        []slog.Attr
}

func openLog(dir string) (*logger, func(), error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	f, err := openGrowing(filepath.Join(dir, "server.log"))
	if err != nil {
		return nil, nil, err
	}
	bad, err := openGrowing(filepath.Join(dir, "errors.log"))
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	w := &window{lines: make(chan []byte, 2000), done: make(chan struct{})}
	go w.run()
	l := &logger{mu: &sync.Mutex{}, out: f, errors: bad, console: w, color: terminalColor(), level: &slog.LevelVar{}}
	l.again = &repeats{write: l.write, seen: map[string]*repeat{}}
	return l, func() { l.again.finish(); w.close(); f.Close(); bad.Close() }, nil
}

// mostLog is how big a log gets before a new one begins. One old log is kept.
const mostLog = 20 << 20

// growing is a file that is put aside when it has become big.
type growing struct {
	path string
	most int64
	file *os.File // nil if it couldn't be opened again
	size int64
	shut bool
}

func openGrowing(path string) (*growing, error) {
	g := &growing{path: path, most: mostLog}
	if st, err := os.Stat(path); err == nil && st.Size() > g.most {
		os.Rename(path, path+".old")
	}
	return g, g.open()
}

func (g *growing) open() error {
	f, err := os.OpenFile(g.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	g.file, g.size = f, 0
	if st, err := f.Stat(); err == nil {
		g.size = st.Size()
	}
	return nil
}

// Write is never called twice at the same time.
func (g *growing) Write(b []byte) (int, error) {
	if g.shut {
		return 0, os.ErrClosed
	}
	if g.file != nil && g.size > g.most {
		g.file.Close()
		g.file = nil
		if os.Rename(g.path, g.path+".old") != nil { // somebody has it open; it's tried again much later
			g.most += mostLog
		}
	}
	if g.file == nil {
		if err := g.open(); err != nil {
			return 0, err
		}
	}
	n, err := g.file.Write(b)
	g.size += int64(n)
	return n, err
}

func (g *growing) Close() {
	g.shut = true
	if g.file != nil {
		g.file.Close()
	}
}

const (
	mostAlike = 5 // times that the same problem is written in full
	alikeFor  = time.Minute
	mostKinds = 1000
)

// repeats keeps a problem that comes back all the time, such as 20 times a second, from filling the log. It's written in full a few
// times in a minute, and then only how often it happened.
type repeats struct {
	write func(slog.Record, []slog.Attr) error

	mu   sync.Mutex
	seen map[string]*repeat
}

type repeat struct {
	n     int // since the minute began
	rec   slog.Record
	attrs []slog.Attr
	timer *time.Timer
}

// key is the same for problems that are the same. Numbers and the like in them may differ.
func key(r slog.Record, attrs []slog.Attr) string {
	var b strings.Builder
	b.WriteString(r.Message)
	add := func(a slog.Attr) bool {
		v := a.Value.String()
		if a.Key == "stack" { // the same place
			v = place(v)
		}
		b.WriteString("\x00" + a.Key + digits.ReplaceAllString(v, "0"))
		return true
	}
	for _, a := range attrs {
		add(a)
	}
	r.Attrs(add)
	return b.String()
}

var digits = regexp.MustCompile(`[0-9]+`)

// place is the line in a stack where the panic came from.
func place(stack string) string {
	line, _, _ := strings.Cut(shorten(stack), "\n")
	return line
}

const mostFrames = 12

// shorten makes one line of each function in a stack, and leaves out what only shows how the panic was caught.
func shorten(stack string) string {
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(stack, "\r\n", "\n")), "\n")
	var out []string
	for i := 0; i+1 < len(lines); i++ {
		f, file := lines[i], lines[i+1]
		if strings.HasPrefix(f, "\t") || !strings.HasPrefix(file, "\t") {
			continue
		}
		i++
		if strings.HasPrefix(f, "panic(") { // what came before is about catching it
			out = nil
			continue
		}
		if n := strings.LastIndexByte(f, '('); n > 0 && !strings.HasPrefix(f, "created by ") {
			f = f[:n]
		}
		if strings.HasPrefix(f, "runtime.") || strings.HasPrefix(f, "created by ") {
			continue
		}
		file, _, _ = strings.Cut(strings.TrimSpace(file), " +0x")
		out = append(out, "  at "+f+" ("+file+")")
	}
	switch {
	case len(out) == 0:
		return stack
	case len(out) > mostFrames:
		out = append(out[:mostFrames], fmt.Sprintf("  and %d more", len(out)-mostFrames))
	}
	return strings.Join(out, "\n")
}

// more tells whether a problem should be written.
func (q *repeats) more(r slog.Record, attrs []slog.Attr) bool {
	k := key(r, attrs)
	q.mu.Lock()
	defer q.mu.Unlock()
	e := q.seen[k]
	if e == nil {
		if len(q.seen) >= mostKinds {
			return true
		}
		e = &repeat{rec: r.Clone(), attrs: attrs}
		e.timer = time.AfterFunc(alikeFor, func() { q.end(k) })
		q.seen[k] = e
	}
	e.n++
	return e.n <= mostAlike
}

func (q *repeats) end(k string) {
	q.mu.Lock()
	e := q.seen[k]
	delete(q.seen, k)
	q.mu.Unlock()
	if e != nil {
		q.tell(e)
	}
}

func (q *repeats) tell(e *repeat) {
	if e.n <= mostAlike {
		return
	}
	r := slog.NewRecord(time.Now(), e.rec.Level, fmt.Sprintf("the same happened %d more times: %s", e.n-mostAlike, e.rec.Message), 0)
	e.rec.Attrs(func(a slog.Attr) bool {
		if a.Key != "stack" {
			r.AddAttrs(a)
		}
		return true
	})
	q.write(r, e.attrs)
}

func (q *repeats) finish() {
	q.mu.Lock()
	all := q.seen
	q.seen = map[string]*repeat{}
	q.mu.Unlock()
	for _, e := range all {
		if e.timer.Stop() {
			q.tell(e)
		}
	}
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
	"SYSTEM": purple, "LOGIN": cyan, "JOIN": green, "LEAVE": "\x1b[38;5;215m", "COMMAND": "\x1b[94m", "CHAT": white, "VERSION": purple,
	"INFO": "\x1b[94m", "DEBUG": clockColor, "WORLD": "\x1b[32m", "PLUGIN": purple,
	"STATUS": purple, "NETWORK": cyan, "READY": green, "WARN": "\x1b[93m", "ERROR": "\x1b[91m",
}
var escapes = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\))?|[\x00-\x08\x0b-\x1f\x7f]`)
var values = regexp.MustCompile(`Bye!|CoreLight|\bv?[0-9][0-9.,:/%a-zA-Z-]*|=[^ ]+`)

func paint(category, line string) string {
	if category == "STATUS" || category == "VERSION" {
		return (statusstyle.Palette{Label: white, Value: cyan, Healthy: green, Warning: palette["WARN"], Error: palette["ERROR"], Brand: purple}).Line(line)
	}
	if category == "JOIN" || category == "LEAVE" {
		for _, suffix := range []string{" joined the game", " left the game"} {
			if name, rest, ok := strings.Cut(line, suffix); ok {
				return cyan + name + white + suffix + rest
			}
		}
	}
	if title, value, ok := strings.Cut(line, ": "); ok {
		return white + title + ": " + cyan + value
	}
	return white + values.ReplaceAllStringFunc(line, func(s string) string {
		if s == "CoreLight" || s == "Bye!" {
			return purple + s + white
		}
		return cyan + s + white
	})
}

func (l *logger) Handle(_ context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn && l.again != nil && !l.again.more(r, l.attrs) {
		return nil
	}
	return l.write(r, l.attrs)
}

func (l *logger) write(r slog.Record, attrs []slog.Attr) error {
	category := r.Level.String()
	var msg, file, screen strings.Builder
	var hint string
	msg.WriteString(r.Message)
	write := func(a slog.Attr) bool {
		if a.Key == "category" && palette[a.Value.String()] != "" && r.Level == slog.LevelInfo {
			category = a.Value.String()
			return true
		}
		if category == "INFO" {
			switch a.Key {
			case "plugin":
				category = "PLUGIN"
			case "world":
				category = "WORLD"
			case "addr":
				category = "NETWORK"
			}
		}
		if err, ok := a.Value.Any().(error); ok && hint == "" && r.Level >= slog.LevelWarn {
			hint = advice.For(err)
		}
		if a.Key == "stack" {
			fmt.Fprintf(&msg, "\n%s", shorten(a.Value.String()))
		} else if s := a.Value.String(); strings.ContainsAny(s, " \n\"") {
			fmt.Fprintf(&msg, " %s=%q", a.Key, s)
		} else {
			fmt.Fprintf(&msg, " %s=%s", a.Key, s)
		}
		return true
	}
	for _, a := range attrs {
		write(a)
	}
	r.Attrs(write)
	if hint != "" {
		msg.WriteString("\nWhat to do: " + hint)
	}
	plain := escapes.ReplaceAllString(strings.ReplaceAll(msg.String(), "\r", "\n"), "")
	stamp := r.Time.Format("15:04:05")
	date := r.Time.Format("2006-01-02 15:04:05.000")
	for line := range strings.SplitSeq(plain, "\n") {
		line = strings.TrimRight(line, " \t")
		if strings.TrimSpace(line) == "" {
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
	if l.errors != nil && r.Level >= slog.LevelWarn {
		_, e := io.WriteString(l.errors, file.String())
		err = errors.Join(err, e)
	}
	if l.console != nil {
		_, e := io.WriteString(l.console, screen.String())
		if err == nil {
			err = e
		}
	}
	return err
}
