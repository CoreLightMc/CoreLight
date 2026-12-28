package redis

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// fake is a small Redis server.
type fake struct {
	l     net.Listener
	mu    sync.Mutex
	data  map[string]string
	conns map[net.Conn]*bufio.Writer
	subs  map[string]map[net.Conn]bool
	seen  int
}

func newFake(t *testing.T) *fake {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{l: l, data: map[string]string{}, conns: map[net.Conn]*bufio.Writer{}, subs: map[string]map[net.Conn]bool{}}
	t.Cleanup(func() { l.Close(); f.kick() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			f.mu.Lock()
			f.seen++
			f.conns[c] = bufio.NewWriter(c)
			f.mu.Unlock()
			go f.serve(c)
		}
	}()
	return f
}

func (f *fake) kick() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for c := range f.conns {
		c.Close()
	}
	clear(f.conns)
	clear(f.subs)
}

func bulk(s string) string { return fmt.Sprintf("$%d\r\n%s\r\n", len(s), s) }

func (f *fake) serve(c net.Conn) {
	r := bufio.NewReader(c)
	authed := false
	for {
		v, err := read(r, 0)
		if err != nil {
			return
		}
		a, _ := Strings(v, nil)
		f.mu.Lock()
		out := f.conns[c]
		if out == nil {
			f.mu.Unlock()
			return
		}
		say := func(format string, args ...any) { fmt.Fprintf(out, format, args...) }
		switch cmd := strings.ToUpper(a[0]); {
		case cmd == "AUTH":
			if authed = a[len(a)-1] == "secret"; authed {
				say("+OK\r\n")
			} else {
				say("-WRONGPASS wrong password\r\n")
			}
		case !authed:
			say("-NOAUTH Authentication required.\r\n")
		case cmd == "PING":
			if len(f.subs["news"]) > 0 && f.subs["news"][c] {
				say("*2\r\n$4\r\npong\r\n$0\r\n\r\n")
			} else {
				say("+PONG\r\n")
			}
		case cmd == "SELECT", cmd == "MULTI":
			say("+OK\r\n")
		case cmd == "SET":
			if _, there := f.data[a[1]]; there && a[len(a)-1] == "NX" {
				say("$-1\r\n")
			} else {
				f.data[a[1]] = a[2]
				say("+OK\r\n")
			}
		case cmd == "GET":
			if s, ok := f.data[a[1]]; ok {
				say("%s", bulk(s))
			} else {
				say("$-1\r\n")
			}
		case cmd == "INCRBY":
			say(":42\r\n")
		case cmd == "HGETALL":
			say("*4\r\n%s%s%s%s", bulk("money"), bulk("5"), bulk("rank"), bulk("vip"))
		case cmd == "EXEC":
			say("*2\r\n+OK\r\n:42\r\n")
		case cmd == "SLOW":
			f.mu.Unlock()
			time.Sleep(300 * time.Millisecond)
			f.mu.Lock()
			say("+late\r\n")
		case strings.HasSuffix(cmd, "SUBSCRIBE"):
			for i, ch := range a[1:] {
				if f.subs[ch] == nil {
					f.subs[ch] = map[net.Conn]bool{}
				}
				f.subs[ch][c] = true
				say("*3\r\n%s%s:%d\r\n", bulk(strings.ToLower(cmd)), bulk(ch), i+1)
			}
		case cmd == "PUBLISH":
			n := 0
			for ch, cs := range f.subs {
				for to := range cs {
					w := f.conns[to]
					if ch == a[1] {
						fmt.Fprintf(w, "*3\r\n%s%s%s", bulk("message"), bulk(ch), bulk(a[2]))
					} else if p, ok := strings.CutSuffix(ch, "*"); ok && strings.HasPrefix(a[1], p) {
						fmt.Fprintf(w, "*4\r\n%s%s%s%s", bulk("pmessage"), bulk(ch), bulk(a[1]), bulk(a[2]))
					} else {
						continue
					}
					w.Flush()
					n++
				}
			}
			say(":%d\r\n", n)
		default:
			say("-ERR unknown command\r\n")
		}
		out.Flush()
		f.mu.Unlock()
	}
}

func (f *fake) client(max int) *Client {
	return New(Options{Host: "127.0.0.1", Port: f.l.Addr().(*net.TCPAddr).Port, Password: "secret", Database: 2, MaxConnections: max})
}

func TestCommands(t *testing.T) {
	f := newFake(t)
	c := f.client(2)
	defer c.Close()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ok(c.Ping())
	value := "سلام\r\n\x00$5"
	ok(c.Set("a", value, time.Minute))
	if v, found, err := c.Get("a"); v != value || !found || err != nil {
		t.Fatal(v, found, err)
	}
	if _, found, err := c.Get("b"); found || err != nil {
		t.Fatal(found, err)
	}
	if set, err := c.SetNew("a", 1, 0); set || err != nil {
		t.Fatal(set, err)
	}
	if set, err := c.SetNew("lock", 1, 0); !set || err != nil {
		t.Fatal(set, err)
	}
	if n, err := c.Add("n", 2); n != 42 || err != nil {
		t.Fatal(n, err)
	}
	if h, err := c.HashAll("h"); err != nil || !reflect.DeepEqual(h, map[string]string{"money": "5", "rank": "vip"}) {
		t.Fatal(h, err)
	}
	var refused Error
	if _, err := c.Do("NONSENSE"); !errors.As(err, &refused) {
		t.Fatal(err)
	}
	if _, err := c.Do("SET", "x", struct{}{}); err == nil {
		t.Fatal("a struct was sent")
	}
	out, err := c.Pipeline([]any{"SET", "p", 1.5}, []any{"NONSENSE"}, []any{"GET", "p"})
	if err != nil || out[0] != "OK" || out[2] != "1.5" {
		t.Fatal(out, err)
	}
	if _, bad := out[1].(Error); !bad {
		t.Fatal(out)
	}
	if out, err = c.Transaction([]any{"SET", "p", 1}, []any{"INCRBY", "p", 41}); err != nil || len(out) != 2 || out[1] != int64(42) {
		t.Fatal(out, err)
	}
	if f.seen != 1 {
		t.Fatalf("%d connections for one user", f.seen)
	}
}

func TestReconnect(t *testing.T) {
	f := newFake(t)
	c := f.client(2)
	defer c.Close()
	if err := c.Ping(); err != nil {
		t.Fatal(err)
	}
	f.kick()
	c.idle[0].used = time.Now().Add(-2 * time.Second) // it looks after connections that rested
	if err := c.Ping(); err != nil {
		t.Fatal("after a break:", err)
	}
	f.kick()
	c.Ping() // may fail, but must not leave the broken connection behind
	if err := c.Ping(); err != nil {
		t.Fatal("after a failure:", err)
	}
	// An answer that comes too late must not be taken for that of the next command.
	if _, err := c.DoWithin(50*time.Millisecond, "SLOW"); err == nil {
		t.Fatal("no timeout")
	}
	if v, err := c.Do("PING"); v != "PONG" || err != nil {
		t.Fatal(v, err)
	}
}

func TestBusy(t *testing.T) {
	f := newFake(t)
	c := f.client(3)
	var wg sync.WaitGroup
	for i := range 60 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			k := fmt.Sprint("k", i)
			for range 20 {
				if err := c.Set(k, k, 0); err != nil {
					t.Error(err)
				}
				if v, _, err := c.Get(k); v != k || err != nil {
					t.Error(v, err)
				}
			}
		}()
	}
	wg.Wait()
	if f.seen > 3 {
		t.Fatal(f.seen, "connections")
	}
	c.Close()
	if err := c.Ping(); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}

func TestWrongPassword(t *testing.T) {
	f := newFake(t)
	c := f.client(1)
	c.o.Password = "guess"
	for range 3 { // failures must not use up the places
		if err := c.Ping(); err == nil || !strings.Contains(err.Error(), "WRONGPASS") {
			t.Fatal(err)
		}
	}
}

func TestSubscribe(t *testing.T) {
	retryMin, pingEvery, silence = 20*time.Millisecond, 50*time.Millisecond, 500*time.Millisecond
	f := newFake(t)
	c := f.client(2)
	defer c.Close()
	got, broke := make(chan string, 10), make(chan error, 100)
	stop := c.Subscribe(func(ch, m string) { got <- ch + "=" + m }, func(err error) { broke <- err }, "news", "chat:*")
	publish := func(ch, m string) {
		t.Helper()
		for until := time.Now().Add(3 * time.Second); time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
			if n, _ := c.Publish(ch, m); n > 0 {
				if s := <-got; s != ch+"="+m {
					t.Fatal(s)
				}
				return
			}
		}
		t.Fatal("nobody listens to", ch)
	}
	publish("news", "hello")
	publish("chat:1", "hi")
	time.Sleep(700 * time.Millisecond) // the pings keep it alive
	if len(broke) != 0 {
		t.Fatal(<-broke)
	}
	f.kick()
	c.Ping()
	publish("news", "again")
	if len(broke) == 0 {
		t.Fatal("nothing was said about the break")
	}
	stop()
	stop()
	time.Sleep(50 * time.Millisecond)
	c.Publish("news", "gone")
	time.Sleep(50 * time.Millisecond)
	if len(got) != 0 {
		t.Fatal(<-got)
	}
}
