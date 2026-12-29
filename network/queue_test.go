package network

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// stuck is a connection that takes nothing until it's let go.
type stuck struct {
	nobody
	free chan struct{}
	end  chan struct{}
}

func (s *stuck) Write(b []byte) (int, error) {
	select {
	case <-s.free:
		return len(b), nil
	case <-s.end:
		return 0, errors.New("closed")
	}
}

func (s *stuck) Close() error                { close(s.end); return nil }
func (s *stuck) ReadPacket() ([]byte, error) { <-s.end; return nil, io.EOF }
func (s *stuck) RemoteAddr() net.Addr        { return &net.UDPAddr{} }

func slow(t *testing.T) (*Conn, *stuck) {
	s := &stuck{free: make(chan struct{}), end: make(chan struct{})}
	c := newConn(s, Compression{Level: 1})
	go c.write(func(err error) { t.Error(err) })
	t.Cleanup(c.finish)
	return c, s
}

func (c *Conn) isOver() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

func nothingWaits(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); waiting.Load() != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(waiting.Load(), "bytes are still counted")
		}
	}
}

// One player can't fill the memory, not even with what is being written, and is forgotten afterwards.
func TestSlowConnection(t *testing.T) {
	b := make([]byte, 1<<20)
	c, _ := slow(t)
	c.SendBatch(b, nil)
	time.Sleep(20 * time.Millisecond) // it's being written now
	for range maxQueued>>20 - 1 {
		c.SendBatch(b, nil)
	}
	if c.isOver() {
		t.Fatal("ended too early")
	}
	c.SendBatch(b, nil)
	if !c.isOver() || c.Reason() == "" {
		t.Fatal("too much may wait")
	}
	nothingWaits(t)

	c, s := slow(t)
	for range 30 {
		c.SendBatch(b, nil)
	}
	if waiting.Load() == 0 {
		t.Fatal("it isn't counted")
	}
	close(s.free) // it keeps up again
	nothingWaits(t)
	if c.isOver() {
		t.Fatal("ended although all was sent")
	}
}

// Many slow players together can't either, and those who keep up don't suffer from it.
func TestSlowConnections(t *testing.T) {
	b := make([]byte, 1<<20)
	good, s := slow(t)
	close(s.free)
	var all []*Conn
	for range 40 {
		c, _ := slow(t)
		for range 30 {
			c.SendBatch(b, nil)
			good.Send()
		}
		all = append(all, c)
		good.SendBatch(b[:1000], nil)
	}
	over := 0
	for _, c := range all {
		if c.isOver() {
			over++
		}
	}
	if most := 40 - maxWaiting/(26<<20); over < most-1 || over > most+1 {
		t.Errorf("%d of 40 were ended", over)
	}
	if n := waiting.Load(); n > maxWaiting {
		t.Error(n, "bytes wait")
	}
	if good.isOver() {
		t.Error("a good connection was ended")
	}
	for _, c := range all {
		c.finish()
	}
	nothingWaits(t)
}

func BenchmarkSend(b *testing.B) {
	c := newConn(&stuck{end: make(chan struct{})}, Compression{Level: 1})
	for i := 0; b.Loop(); i++ {
		if c.enqueue(batch{size: 64}); i%1000 == 0 {
			c.mu.Lock()
			c.queue, c.queued = c.queue[:0], 0
			c.mu.Unlock()
		}
	}
}
