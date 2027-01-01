package network

import (
	"context"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sandertv/go-raknet"
)

// cable is a connection that can be pulled out.
type cable struct {
	net.Conn
	out *atomic.Bool
}

func (c cable) Write(b []byte) (int, error) {
	if c.out.Load() {
		return len(b), nil
	}
	return c.Conn.Write(b)
}

func (c cable) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	conn, err := new(net.Dialer).DialContext(ctx, network, address)
	return cable{conn, c.out}, err
}

// A client that vanishes must be noticed in time, and one that only has nothing to say must stay.
func TestVanishedClient(t *testing.T) {
	before := mostQuiet
	mostQuiet = 1500 * time.Millisecond
	defer func() { mostQuiet = before }()
	l, err := Listen(Config{Addr: "127.0.0.1:0", RakNet: true, Pong: func() string { return "" }, Accept: func(*Conn) {}, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	connected := func() int {
		l.socket.mu.RLock()
		defer l.socket.mu.RUnlock()
		return len(l.socket.heard)
	}
	until := func(n int, most time.Duration) {
		t.Helper()
		for end := time.Now().Add(most); connected() != n; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%d connections instead of %d", connected(), n)
			}
		}
	}
	var out atomic.Bool
	gone, err := raknet.Dialer{UpstreamDialer: cable{out: &out}}.Dial(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer gone.Close()
	calm, err := raknet.Dial(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer calm.Close()
	until(2, 2*time.Second)
	out.Store(true)
	until(1, 3*time.Second)
	time.Sleep(2 * mostQuiet)
	until(1, 0)
	calm.Close()
	until(0, 5*time.Second)
}
