package network

import (
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sandertv/go-raknet"
)

// mostQuiet is how long nothing may come from a client over RakNet before its player is taken out of the game. Every client answers
// twice a second, also on a loading screen. go-raknet looks for this as well, but it waits longer the more packets get no answer, so
// that a player whose game had crashed stood around for half a minute.
var mostQuiet = 10 * time.Second

// listening is the socket of RakNet. It knows when something came from each client.
type listening struct {
	net.PacketConn
	mu    sync.RWMutex
	heard map[netip.AddrPort]*atomic.Int64 // in nanoseconds since 1970
}

func (l *listening) ReadFrom(b []byte) (int, net.Addr, error) {
	n, from, err := l.PacketConn.ReadFrom(b)
	if a, ok := from.(*net.UDPAddr); ok && err == nil {
		l.mu.RLock()
		at := l.heard[a.AddrPort()]
		l.mu.RUnlock()
		if at != nil {
			at.Store(time.Now().UnixNano())
		}
	}
	return n, from, err
}

// rakNetConn is the connection of one player.
type rakNetConn struct {
	*raknet.Conn
	l     *listening
	heard *atomic.Int64
}

func (l *listening) conn(c *raknet.Conn) *rakNetConn {
	r := &rakNetConn{c, l, new(atomic.Int64)}
	r.heard.Store(time.Now().UnixNano())
	l.mu.Lock()
	l.heard[r.from()] = r.heard
	l.mu.Unlock()
	return r
}

func (r *rakNetConn) from() netip.AddrPort { return r.RemoteAddr().(*net.UDPAddr).AddrPort() }

func (r *rakNetConn) Close() error {
	r.l.mu.Lock()
	if a := r.from(); r.l.heard[a] == r.heard { // or else there's already a new connection from there
		delete(r.l.heard, a)
	}
	r.l.mu.Unlock()
	return r.Conn.Close()
}

func (r *rakNetConn) quiet() time.Duration { return time.Since(time.Unix(0, r.heard.Load())) }

// watch ends the connection when the client has been quiet for too long.
func (c *Conn) watch(quiet func() time.Duration, most time.Duration) {
	select {
	case <-c.done:
		return
	default:
	}
	left := most - quiet()
	if left <= 0 {
		c.end("timed out")
		return
	}
	time.AfterFunc(left, func() { c.watch(quiet, most) })
}
