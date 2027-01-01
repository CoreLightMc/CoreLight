// Package network brings players in: it speaks the protocol of every supported version, checks who the
// player is and encrypts and compresses what is sent.
package network

import (
	"bytes"
	"crypto/ecdsa"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"github.com/klauspost/compress/flate"
)

const (
	packetHeader = 0xfe
	// maxBatch is the largest batch a player may send, after decompression.
	maxBatch   = 8 << 20
	maxPackets = 300 // in a batch

	batchesPerSecond = 40
	batchesSaved     = 200 // enough for a hiccup of 5 seconds

	// Only what a player has waiting beyond calm counts for all together, so that those whose connection keeps up have nothing to
	// do with the slow ones.
	calm = 4 << 20

	maxQueued  = 64 << 20
	maxWaiting = 512 << 20
)

// Limits is how many bytes may wait for players whose connection doesn't keep up. Zero is the default: 64 MB and 512 MB.
type Limits struct{ Player, All int }

func (l Limits) orDefault() Limits {
	if l.Player <= 0 {
		l.Player = maxQueued
	}
	if l.All <= 0 {
		l.All = maxWaiting
	}
	l.Player = max(l.Player, 2*calm) // the first chunks need so much
	return l
}

var waiting atomic.Int64

// Transport is a connection that delivers whole messages in order, such as RakNet.
type Transport interface {
	ReadPacket() ([]byte, error)
	Write(b []byte) (int, error)
	Close() error
	RemoteAddr() net.Addr
	Latency() time.Duration
}

// sealed is a transport that encrypts by itself, such as NetherNet. secure returns the key the player has proven to have, or nil.
type sealed interface{ secure() *ecdsa.PublicKey }

// Compression sets how batches are compressed.
type Compression struct {
	Level     int // 1 (fast) to 9 (small)
	Threshold int // smaller batches are sent as they are
}

// Conn is the connection of one player.
type Conn struct {
	bytes    *byteCounts
	t        Transport
	sealed   sealed // not nil if the transport encrypts by itself; then batches have no header either
	settings Compression
	limits   Limits
	protocol int64
	Login    *Login

	simulated *Simulated // nil for real players

	compressed bool
	in, out    *direction

	tokens float64
	last   time.Time

	mu        sync.Mutex
	queue     []batch
	queued    int // the size of what is in the queue or being written
	counted   int // how much of it is in waiting
	ended     bool
	wake      chan struct{}
	closing   bool
	held      bool // see Hold
	done      chan struct{}
	whenEnded func() // or nil
	once      sync.Once
	reason    atomic.Pointer[string]
}

// batch is one thing to send: packets, something shared or a ready batch.
type batch struct {
	packets []packet.Packet
	shared  *Shared
	many    []*Shared // see SendMany
	except  int64
	ready   []byte // already compressed, from Batch
	sent    func()
	size    int
}

func newConn(t Transport, c Compression) *Conn {
	s, _ := t.(sealed)
	return &Conn{t: t, sealed: s, settings: c, limits: Limits{}.orDefault(), protocol: protocol.CURRENT_PROTOCOL, tokens: batchesSaved, last: time.Now(),
		wake: make(chan struct{}, 1), done: make(chan struct{})}
}

// Nobody is a connection without anyone at the other end: everything sent to it is thrown away. It's for tests.
func Nobody(proto int64) *Conn {
	return &Conn{t: nobody{}, protocol: proto, closing: true, wake: make(chan struct{}, 1), done: make(chan struct{})}
}

type nobody struct{}

func (nobody) ReadPacket() ([]byte, error) { return nil, io.EOF }
func (nobody) Write(b []byte) (int, error) { return len(b), nil }
func (nobody) Close() error                { return nil }
func (nobody) RemoteAddr() net.Addr        { return &net.UDPAddr{} }
func (nobody) Latency() time.Duration      { return 0 }

// Drain is a connection that does all the work of sending, and then only counts what it would have sent. It's for measuring.
func Drain(proto int64, comp Compression) (*Conn, *Traffic) {
	t := &Traffic{end: make(chan struct{})}
	c := newConn(t, comp)
	c.protocol, c.compressed = proto, true
	c.out, _ = newDirection(make([]byte, 32))
	go c.write(func(error) { t.Failed.Add(1) })
	return c, t
}

// Spy is a connection that reads what it gets like the game does and gives it to f, one packet after the other. It's for tests.
func Spy(proto int64, comp Compression, f func(packet.Packet, error)) *Conn {
	t := &Traffic{end: make(chan struct{})}
	r := &Conn{protocol: proto}
	t.read = func(b []byte) {
		b, err := r.decompress(b[1:])
		if err != nil {
			f(nil, err)
			return
		}
		for len(b) > 0 {
			n, used := binary.Uvarint(b)
			if used <= 0 || n > uint64(len(b)-used) {
				f(nil, errors.New("batch ends too early"))
				return
			}
			f(packet.Decode(b[used:used+int(n)], proto, false))
			b = b[used+int(n):]
		}
	}
	c := newConn(t, comp)
	c.protocol, c.compressed = proto, true
	go c.write(func(err error) { f(nil, err) })
	return c
}

// Traffic counts what a Drain got.
type Traffic struct {
	Bytes, Batches, Failed atomic.Int64
	end                    chan struct{}
	read                   func([]byte)
}

func (t *Traffic) ReadPacket() ([]byte, error) { <-t.end; return nil, io.EOF }
func (t *Traffic) Write(b []byte) (int, error) {
	t.Bytes.Add(int64(len(b)))
	t.Batches.Add(1)
	if t.read != nil {
		t.read(b)
	}
	return len(b), nil
}
func (t *Traffic) Close() error         { close(t.end); return nil }
func (*Traffic) RemoteAddr() net.Addr   { return &net.UDPAddr{} }
func (*Traffic) Latency() time.Duration { return 0 }

// Protocol is the number of the player's version.
func (c *Conn) Protocol() int64 { return c.protocol }

// Addr is the address the connection comes from.
func (c *Conn) Addr() net.Addr { return c.t.RemoteAddr() }

// Latency is the time a message takes to the player and back.
func (c *Conn) Latency() time.Duration { return c.t.Latency() * 2 }

// Done is closed when the connection has ended.
func (c *Conn) Done() <-chan struct{} { return c.done }

// ---- reading

// readBatch waits for the next batch and returns its packets, still encoded.
func (c *Conn) readBatch() ([][]byte, error) {
	b, err := c.t.ReadPacket()
	if c.bytes != nil {
		c.bytes.down.Add(uint64(len(b)))
	}
	if err != nil {
		return nil, err
	}
	now := time.Now()
	c.tokens = min(batchesSaved, c.tokens+now.Sub(c.last).Seconds()*batchesPerSecond)
	c.last = now
	if c.tokens--; c.tokens < 0 {
		return nil, errors.New("too many packets")
	}
	if c.sealed == nil {
		if len(b) < 2 || b[0] != packetHeader {
			return nil, errors.New("not a game packet")
		}
		b = b[1:]
	}
	if c.in != nil {
		if b, err = c.in.decrypt(b); err != nil {
			return nil, err
		}
	}
	if c.compressed {
		if b, err = c.decompress(b); err != nil {
			return nil, err
		}
	}
	var out [][]byte
	for len(b) > 0 {
		n, used := binary.Uvarint(b)
		if used <= 0 || n > uint64(len(b)-used) {
			return nil, errors.New("batch ends too early")
		}
		out = append(out, b[used:used+int(n)])
		b = b[used+int(n):]
		if len(out) > maxPackets {
			return nil, errors.New("too many packets in a batch")
		}
	}
	return out, nil
}

var inflaters = sync.Pool{New: func() any { return flate.NewReader(bytes.NewReader(nil)) }}

func (c *Conn) decompress(b []byte) ([]byte, error) {
	if c.protocol >= protocol.PROTOCOL_1_20_60 {
		if len(b) == 0 {
			return nil, errors.New("empty batch")
		}
		kind := types.CompressionAlgorithm(b[0])
		b = b[1:]
		if kind == types.CompressionAlgorithm_NONE {
			return b, nil
		}
		if kind != types.CompressionAlgorithm_ZLIB {
			return nil, fmt.Errorf("unexpected compression %d", kind)
		}
	}
	r := inflaters.Get().(io.ReadCloser)
	defer inflaters.Put(r)
	if err := r.(flate.Resetter).Reset(bytes.NewReader(b), nil); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	n, err := io.Copy(&buf, io.LimitReader(r, maxBatch+1))
	if err != nil {
		return nil, fmt.Errorf("decompress: %w", err)
	}
	if n > maxBatch {
		return nil, errors.New("batch is too large")
	}
	return buf.Bytes(), nil
}

// Read passes the player's packets to f until the connection ends, and returns why it did.
// bad is called for packets that aren't fully understood; an error from it ends the connection.
func (c *Conn) Read(f func(packet.Packet), bad func(error) error) error {
	for {
		raw, err := c.readBatch()
		if err != nil {
			return err
		}
		for _, b := range raw {
			pk, err := packet.Decode(b, c.protocol, true)
			if err != nil {
				if err = bad(err); err != nil {
					return err
				}
			}
			if pk != nil {
				f(pk)
			}
		}
	}
}

// ---- writing

var deflaters [10]sync.Pool

func deflater(dst *bytes.Buffer, level int) *flate.Writer {
	w, _ := deflaters[level].Get().(*flate.Writer)
	if w == nil {
		w, _ = flate.NewWriter(dst, level)
	} else {
		w.Reset(dst)
	}
	return w
}

func deflate(dst *bytes.Buffer, b []byte, level int) {
	w := deflater(dst, level)
	w.Write(b) // a buffer never fails
	w.Close()
	deflaters[level].Put(w)
}

// Batch encodes packets for one version, compressed and ready for any player with that version.
func Batch(proto int64, c Compression, packets ...packet.Packet) ([]byte, error) {
	raw, err := encode(proto, packets)
	if err != nil {
		return nil, err
	}
	return compress(proto, c, raw), nil
}

func encode(proto int64, packets []packet.Packet) (out []byte, err error) {
	err = encodeEach(proto, packets, &out, nil)
	return out, err
}

func compress(proto int64, c Compression, raw []byte) []byte {
	var buf bytes.Buffer
	level := max(1, min(9, c.Level))
	if proto >= protocol.PROTOCOL_1_20_60 {
		if len(raw) < c.Threshold {
			return append([]byte{byte(int64(types.CompressionAlgorithm_NONE))}, raw...)
		}
		buf.WriteByte(byte(types.CompressionAlgorithm_ZLIB))
	} else if len(raw) < c.Threshold {
		level = 0
	}
	deflate(&buf, raw, level)
	return buf.Bytes()
}

// Send queues packets as one batch. They are encoded later, so they must not be changed after this.
func (c *Conn) Send(packets ...packet.Packet) {
	if len(packets) > 0 {
		c.show(packets)
		c.enqueue(batch{packets: packets, size: 64 * len(packets)})
	}
}

// SendShared queues packets that go to several players.
func (c *Conn) SendShared(s *Shared) {
	c.show(s.packets)
	c.enqueue(batch{shared: s, size: 64 * len(s.packets)})
}

// SendMany queues much that is shared, such as all that has moved near a player. Packets about the player with the number except
// are left out. The list must not be changed after this.
func (c *Conn) SendMany(l []*Shared, except int64) {
	if len(l) > 0 {
		c.enqueue(batch{many: l, except: except, size: 64 * len(l)})
	}
}

// Hold keeps back what is sent until Release, so that it becomes one batch: that's much less work than many small ones.
func (c *Conn) Hold() {
	c.mu.Lock()
	c.held = true
	c.mu.Unlock()
}

// Release sends what was kept back.
func (c *Conn) Release() {
	c.mu.Lock()
	c.held = false
	some := len(c.queue) > 0
	c.mu.Unlock()
	if some {
		c.start()
	}
}

// start wakes the writer.
func (c *Conn) start() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// SendBatch queues a batch made with Batch for this version. sent is called when it's on its way; it may be nil.
func (c *Conn) SendBatch(b []byte, sent func()) { c.enqueue(batch{ready: b, sent: sent, size: len(b)}) }

func (c *Conn) enqueue(b batch) {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return
	}
	first := len(c.queue) == 0 && !c.held
	c.queue = append(c.queue, b)
	c.queued += b.size
	full := c.count()
	c.mu.Unlock()
	if full {
		c.end("the connection is too slow")
		return
	}
	if first { // write takes the whole queue, so the others needn't wake it
		c.start()
	}
}

// count updates waiting and tells whether there is too much. c.mu must be locked.
func (c *Conn) count() (full bool) {
	n := max(0, c.queued-calm)
	if c.ended {
		n = 0
	}
	if n != c.counted {
		waiting.Add(int64(n - c.counted))
		c.counted = n
	}
	return n > 0 && (c.queued > c.limits.Player || waiting.Load() > int64(c.limits.All))
}

// write sends what is queued until the connection ends. report is called for packets that can't be encoded.
func (c *Conn) write(report func(error)) {
	size := 0
	level := max(1, min(9, c.settings.Level))
	for {
		c.mu.Lock()
		c.queued -= size // that's what was written in the last turn
		c.count()
		q, closing := c.queue, c.closing
		if c.held && !closing { // Release wakes the writer
			q, size = nil, 0
		} else {
			c.queue, size = nil, c.queued
		}
		c.mu.Unlock()
		if len(q) > 0 {
			a := assemblers.Get().(*assembler)
			if !c.writeAll(q, a, level, report) {
				return
			}
			assemblers.Put(a)
		}
		if closing {
			c.finish()
			return
		}
		if len(q) > 0 {
			continue
		}
		select {
		case <-c.wake:
		case <-c.done:
			return
		}
	}
}

// writeAll sends a queue in as few batches as possible. It returns false if the connection has ended.
func (c *Conn) writeAll(q []batch, a *assembler, level int, report func(error)) bool {
	count := 0
	// Neighbouring packets go in one batch: that's less work and compresses better.
	flush := func() bool {
		if a.size == 0 {
			return true
		}
		count = 0
		return c.writeOrEnd(a.batch(c.protocol, c.settings))
	}
	// room begins another batch if this one is full.
	room := func(packets, bytes int) bool {
		if count > 0 && (count+packets > 1000 || a.size+bytes > 1<<20) && !flush() {
			return false
		}
		count += packets
		return true
	}
	for _, b := range q {
		if b.ready != nil {
			if !flush() || !c.writeOrEnd(b.ready) {
				return false
			}
			if b.sent != nil {
				b.sent()
			}
			continue
		}
		if b.packets != nil {
			enc, err := encode(c.protocol, b.packets)
			if err != nil {
				report(err)
			}
			if !room(len(b.packets), len(enc)) {
				return false
			}
			a.add(piece{raw: enc})
			continue
		}
		for _, s := range b.many {
			f := s.form(c.protocol, level)
			if f.err != nil {
				report(f.err)
			}
			if !room(len(s.packets), len(f.raw)) {
				return false
			}
			a.addShared(s, f, b.except)
		}
		if b.shared != nil {
			f := b.shared.form(c.protocol, level)
			if f.err != nil {
				report(f.err)
			}
			if !room(len(b.shared.packets), len(f.raw)) {
				return false
			}
			a.addShared(b.shared, f, 0)
		}
	}
	return flush()
}

func (c *Conn) writeOrEnd(b []byte) bool {
	if err := c.writeRaw(b); err != nil {
		c.end(err.Error())
		return false
	}
	return true
}

func (c *Conn) writeRaw(b []byte) error {
	msg := make([]byte, 1, len(b)+9)
	msg[0] = packetHeader
	msg = append(msg, b...)
	if c.sealed != nil {
		n, err := c.t.Write(msg[1:])
		if c.bytes != nil {
			c.bytes.up.Add(uint64(n))
		}
		return err
	}
	if c.out != nil {
		enc := c.out.encrypt(msg[1:])
		msg = append(msg[:1], enc...)
	}
	n, err := c.t.Write(msg)
	if c.bytes != nil {
		c.bytes.up.Add(uint64(n))
	}
	return err
}

// Close sends what is still queued and ends the connection.
func (c *Conn) Close(reason string) {
	c.reason.CompareAndSwap(nil, &reason)
	c.mu.Lock()
	c.closing = true
	c.mu.Unlock()
	c.start()
	time.AfterFunc(3*time.Second, c.finish)
}

// end closes the connection at once.
func (c *Conn) end(reason string) {
	c.reason.CompareAndSwap(nil, &reason)
	c.finish()
}

func (c *Conn) finish() {
	c.once.Do(func() {
		close(c.done)
		c.mu.Lock()
		c.ended, c.closing = true, true
		c.count()
		f := c.whenEnded
		c.mu.Unlock()
		c.t.Close()
		if f != nil {
			f()
		}
	})
}

// WhenEnded has f called once when the connection is closed, or now if it is. Read may take some seconds longer to end, because RakNet
// waits for an answer of the client. f may run in any goroutine and mustn't wait for anything.
func (c *Conn) WhenEnded(f func()) {
	c.mu.Lock()
	over := c.ended
	if !over {
		c.whenEnded = f
	}
	c.mu.Unlock()
	if over {
		f()
	}
}

// Reason tells why the server closed the connection, or "" if it was the player.
func (c *Conn) Reason() string {
	if r := c.reason.Load(); r != nil {
		return *r
	}
	return ""
}

func (c *Conn) startEncryption(server *ecdsa.PrivateKey) error {
	key, jwt, err := handshake(c.Login.key, server)
	if err != nil {
		return err
	}
	if err := c.sendNow(packet.ServerToClientHandshakePacket_Create(jwt)); err != nil {
		return err
	}
	if c.in, err = newDirection(key); err != nil {
		return err
	}
	c.out, err = newDirection(key)
	return err
}

// sendNow is used during login, before the writer runs.
func (c *Conn) sendNow(pk packet.Packet) error {
	raw, err := encode(c.protocol, []packet.Packet{pk})
	if err != nil {
		return err
	}
	if c.compressed {
		raw = compress(c.protocol, c.settings, raw)
	}
	return c.writeRaw(raw)
}
