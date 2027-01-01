package wasm

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var guest = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "guest")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "guest.wasm")
	c := exec.Command("go", "build", "-buildmode=c-shared", "-ldflags=-s -w", "-o", file, "./testdata/guest")
	c.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if out, err := c.CombinedOutput(); err != nil {
		return nil, errors.New(string(out) + err.Error())
	}
	return os.ReadFile(file)
})

func functions(nest Function) map[string]Function {
	if nest == nil {
		nest = func(*Instance, []byte) ([]byte, error) { return nil, nil }
	}
	return map[string]Function{
		"echo": func(_ *Instance, args []byte) ([]byte, error) {
			if string(args) == "fail" {
				return nil, errors.New("it failed, and the reason is longer than the room")
			}
			return bytes.Clone(args), nil
		},
		"nest": nest,
	}
}

func compile(t testing.TB, limits Limits, log io.Writer, nest Function) *Module {
	code, err := guest()
	if err != nil {
		t.Fatal(err)
	}
	if limits.Memory == 0 {
		limits.Memory = 64
	}
	if limits.Call == 0 {
		limits.Call = time.Second
	}
	if limits.Start == 0 {
		limits.Start = 10 * time.Second
	}
	m, err := Compile("test", code, functions(nest), limits, nil, slog.New(slog.NewTextHandler(log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

func begin(t testing.TB, m *Module, by *Caller) *Instance {
	i, err := m.Start(nil, by)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(i.Close)
	return i
}

func ask(t testing.TB, i *Instance, by *Caller, kind, id uint32, message string) string {
	t.Helper()
	if err := i.Enter(by); err != nil {
		t.Fatal(err)
	}
	defer i.Leave()
	b, err := i.Call(by, false, kind, id, []byte(message))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCalls(t *testing.T) {
	var log bytes.Buffer
	m := compile(t, Limits{}, &log, nil)
	var c Caller
	i := begin(t, m, &c)
	if got := ask(t, i, &c, 0, 0, "hello"); got != "hello\x07" {
		t.Errorf("got %q", got)
	}
	long := strings.Repeat("long", 5000)
	for _, s := range []string{"", "short", "just longer than the room", long} {
		if got := ask(t, i, &c, 1, 0, s); got != s {
			t.Errorf("%d bytes came back as %d", len(s), len(got))
		}
	}
	if got := ask(t, i, &c, 1, 0, "fail"); got != "error: it failed, and the reason is longer than the room" {
		t.Errorf("the error came as %q", got)
	}
	if got := ask(t, i, &c, 11, 0, ""); got == "" || !strings.Contains(log.String(), "a line") {
		t.Errorf("files: %q, log: %s", got, log.String())
	}
	// The collector moves nothing, but it runs in the middle of calls.
	for range 3 {
		if got := ask(t, i, &c, 9, 0, "abc"); got != "\x03" {
			t.Errorf("after a lot of garbage: %q", got)
		}
	}
}

func TestCrashes(t *testing.T) {
	m := compile(t, Limits{Call: 300 * time.Millisecond}, io.Discard, nil)
	for name, x := range map[string]struct {
		kind uint32
		want string
	}{
		"endless loop": {2, "it needed more than 300ms"},
		"recursion":    {3, ""},
		"memory":       {4, ""},
		"panic":        {5, "oh no"},
		"wild pointer": {6, ""},
		"exit":         {7, "ended itself"},
		"sleep":        {13, "it needed more than 300ms"},
	} {
		t.Run(name, func(t *testing.T) {
			var c Caller
			i := begin(t, m, &c)
			start := time.Now()
			_, err := i.Call(&c, false, x.kind, 0, nil)
			var crash *Crash
			if !errors.As(err, &crash) || !strings.Contains(crash.Reason, x.want) || !i.Dead() {
				t.Fatalf("got %v", err)
			}
			t.Logf("%s after %v", crash.Reason, time.Since(start).Round(time.Millisecond))
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("it took %v", d)
			}
			if _, err := i.Call(&c, false, 0, 0, nil); !errors.Is(err, ErrDead) {
				t.Errorf("it can still be called: %v", err)
			}
		})
	}
	// Other instances of the same module don't notice.
	var c Caller
	if got := ask(t, begin(t, m, &c), &c, 0, 0, "x"); got != "x\x07" {
		t.Errorf("a fresh one says %q", got)
	}
}

// TestCrashBelow lets a plugin crash in a call that it has caused itself.
func TestCrashBelow(t *testing.T) {
	var c Caller
	m := compile(t, Limits{}, io.Discard, func(i *Instance, args []byte) ([]byte, error) {
		if string(args) == "again" { // until it's too much
			_, err := i.Call(&c, false, 8, 0, args)
			return nil, err
		}
		b, err := i.Call(&c, false, uint32(args[0]), 0, args[1:])
		return bytes.Clone(b), err
	})
	i := begin(t, m, &c)
	if got := ask(t, i, &c, 8, 0, "\x00inner"); got != "inner\x07" {
		t.Errorf("got %q", got)
	}
	if ask(t, i, &c, 8, 0, "again"); i.Depth() != 0 || i.Dead() {
		t.Errorf("depth %d, dead %v", i.Depth(), i.Dead())
	}
	_, err := i.Call(&c, false, 8, 0, []byte{5})
	if err == nil || !i.Dead() || i.Depth() != 0 {
		t.Errorf("got %v, depth %d", err, i.Depth())
	}
}

// TestEachOther lets two worlds use two plugins that need each other.
func TestEachOther(t *testing.T) {
	type who struct {
		c     *Caller
		other **Instance
	}
	m := compile(t, Limits{Call: 10 * time.Second}, io.Discard, func(i *Instance, args []byte) ([]byte, error) {
		by, other := i.Caller(), *i.Data.(*who).other
		start := time.Now()
		if err := other.Enter(by); err != nil {
			return nil, err
		}
		i.Waited(time.Since(start))
		defer other.Leave()
		b, err := other.Call(by, false, 0, 0, args)
		return bytes.Clone(b), err
	})
	var a, b, c Caller
	var p, q *Instance
	p, q = begin(t, m, &a), begin(t, m, &a)
	p.Data, q.Data = &who{other: &q}, &who{other: &p}
	done := make(chan string, 3)
	run := func(by *Caller, first *Instance) {
		for range 3000 {
			if err := first.Enter(by); err != nil {
				done <- err.Error()
				return
			}
			got, err := first.Call(by, false, 8, 0, []byte("hi"))
			text := string(got)
			first.Leave()
			if err != nil || text != "hi\x07" {
				done <- "got " + text
				return
			}
		}
		done <- ""
	}
	go run(&a, p)
	go run(&b, q)
	go run(&c, p)
	for range 3 {
		select {
		case s := <-done:
			if s != "" {
				t.Error(s)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("they wait for each other")
		}
	}
	turns.Lock()
	defer turns.Unlock()
	if turns.waiting != 0 || len(p.turn.in)+len(q.turn.in) != 0 {
		t.Error("somebody is still in there")
	}
}

// TryEnter must name who is really in the way, also if that one is in another plugin.
func TestTryEnter(t *testing.T) {
	m := compile(t, Limits{Call: time.Second}, io.Discard, nil)
	a, b, c := Caller{Name: "a"}, Caller{Name: "b"}, Caller{Name: "c"}
	p, q := begin(t, m, &a), begin(t, m, &a)
	for range 2 { // the same one can come in again
		if in, ok := p.TryEnter(&a); !ok || in != "" {
			t.Fatal("a can't come in because of", in)
		}
	}
	if in, ok := p.TryEnter(&b); ok || in != "a" {
		t.Errorf("b is in: %v, and %q is in the way", ok, in)
	}
	if in, ok := q.TryEnter(&b); !ok || in != "" {
		t.Fatal("b can't come in because of", in)
	}
	waited := make(chan error)
	go func() { waited <- q.Enter(&a) }() // a is in p and waits for b
	for waiting := 0; waiting == 0; time.Sleep(time.Millisecond) {
		turns.Lock()
		waiting = turns.waiting
		turns.Unlock()
	}
	if in, ok := p.TryEnter(&c); ok || in != "b" {
		t.Errorf("c is in: %v, and %q is in the way", ok, in)
	}
	if _, ok := p.TryEnter(&b); !ok { // a can't go on before b is out
		t.Error("b can't come in although a waits for it")
	} else {
		p.Leave()
	}
	q.Leave()
	if err := <-waited; err != nil {
		t.Error(err)
	}
	q.Leave()
	p.Leave()
	p.Leave()
	if in, ok := p.TryEnter(&c); !ok {
		t.Error("c can't come in because of", in)
	} else {
		p.Leave()
	}
}

func TestWrongModules(t *testing.T) {
	code, err := guest()
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	limits := Limits{Memory: 64, Call: time.Second, Start: time.Second}
	f := functions(nil)
	delete(f, "nest")
	if _, err := Compile("x", code, f, limits, nil, log); !errors.Is(err, ErrOutdated) || !strings.Contains(err.Error(), "nest") {
		t.Errorf("a function that doesn't exist: %v", err)
	}
	for _, n := range []int{0, 4, 8, 9, 40, 500, len(code) / 2, len(code) - 1} {
		if _, err := Compile("x", code[:n], functions(nil), limits, nil, log); err == nil {
			t.Errorf("%d bytes of a module are taken for a whole one", n)
		}
	}
	// Broken files must give an error or work, but nothing else.
	for i := 8; i < len(code); i += len(code)/60 + 1 {
		b := bytes.Clone(code)
		b[i] ^= 0x55
		metered(b)
	}
	if _, err := Compile("x", []byte("\x00asm\x01\x00\x00\x00"), functions(nil), limits, nil, log); err == nil || !strings.Contains(err.Error(), "isn't a plugin") {
		t.Errorf("an empty module: %v", err)
	}
	with, err := WithCustomSection(code, "corelight:test", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if b := CustomSection(with, "corelight:test"); string(b) != "hello" {
		t.Errorf("the section came back as %q", b)
	}
	again, err := WithCustomSection(with, "corelight:test", []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	if b := CustomSection(again, "corelight:test"); string(b) != "new" || len(again) != len(with)-2 {
		t.Errorf("the replaced section is %q", b)
	}
}

func TestCache(t *testing.T) {
	code, err := guest()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for i := range 2 {
		cache, err := OpenCache(dir)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		m, err := Compile("x", code, functions(nil), Limits{64, time.Second, 10 * time.Second}, cache, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("time %d: %v", i+1, time.Since(start).Round(time.Millisecond))
		var c Caller
		ask(t, begin(t, m, &c), &c, 0, 0, "x")
		m.Close()
		cache.Close()
	}
}

func BenchmarkGuest(b *testing.B) {
	m := compile(b, Limits{Call: time.Hour}, io.Discard, nil)
	var c Caller
	i := begin(b, m, &c)
	b.Run("call", func(b *testing.B) {
		for b.Loop() {
			ask(b, i, &c, 0, 0, "hello")
		}
	})
	b.Run("host", func(b *testing.B) {
		for b.Loop() {
			ask(b, i, &c, 1, 0, "hello")
		}
	})
	b.Run("loop", func(b *testing.B) { ask(b, i, &c, 10, uint32(b.N), "") })
	b.Run("map", func(b *testing.B) { ask(b, i, &c, 12, uint32(b.N), "") })
}
