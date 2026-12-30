package network

import (
	"crypto/rand"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// maxSimulated is how many batches of a simulated client may wait for the server.
const maxSimulated = 512

// Simulated is a client that the server's own code plays. Nothing goes over the network, so nobody can come in this way from
// outside. But the server does all the work it has with a real client: it encodes, compresses and encrypts what it sends,
// and decodes what it gets.
type Simulated struct {
	protocol int64
	ping     time.Duration
	receive  func(packet.Packet)
	batches  chan simulatedBatch
	end      chan struct{}
	once     sync.Once
	up, down atomic.Uint64
}

type simulatedBatch struct {
	b   []byte
	due time.Time
}

// Simulate makes a connection for a player who doesn't exist. receive gets the packets that the server sends to this player only
// or to a few at once, but not the movements of others. It's called from several goroutines, must be quick and must not change
// the packets.
func Simulate(l *Login, proto int64, ping time.Duration, c Compression, limits Limits, encryption bool, receive func(packet.Packet)) (*Conn, *Simulated, error) {
	if !protocol.Supported(proto) {
		return nil, nil, errors.New("this protocol isn't supported")
	}
	t := &Simulated{protocol: proto, ping: ping, receive: receive, batches: make(chan simulatedBatch, maxSimulated), end: make(chan struct{})}
	conn := newConn(t, c)
	conn.Login, conn.protocol, conn.limits, conn.compressed, conn.simulated = l, proto, limits.orDefault(), true, t
	if encryption {
		key := make([]byte, 32)
		rand.Read(key)
		var err error
		if conn.out, err = newDirection(key); err != nil {
			return nil, nil, err
		}
	}
	return conn, t, nil
}

// Serve lets accept work with a connection from Simulate, like a Listener does. It returns when the connection has ended.
func (t *Simulated) Serve(c *Conn, accept func(*Conn), report func(error)) {
	defer c.finish()
	go c.write(report)
	accept(c)
}

// Send gives packets to the server as one batch. They arrive after the ping. It may be called from anywhere and doesn't wait.
func (t *Simulated) Send(packets ...packet.Packet) error {
	raw, err := encode(t.protocol, packets)
	if err != nil {
		return err
	}
	b := []byte{packetHeader}
	if t.protocol >= protocol.PROTOCOL_1_20_60 {
		b = append(append(b, byte(int64(types.CompressionAlgorithm_NONE))), raw...)
	} else {
		b = append(b, compress(t.protocol, Compression{Level: 1}, raw)...)
	}
	select {
	case <-t.end:
		return io.ErrClosedPipe
	default:
	}
	select {
	case t.batches <- simulatedBatch{b, time.Now().Add(t.ping)}:
		return nil
	default:
		return errors.New("the server doesn't keep up with this client")
	}
}

// Traffic is how many bytes the server and the client have sent.
func (t *Simulated) Traffic() (server, client uint64) { return t.down.Load(), t.up.Load() }

func (t *Simulated) ReadPacket() ([]byte, error) {
	select {
	case <-t.end:
		return nil, io.EOF
	case b := <-t.batches:
		if d := time.Until(b.due); d > 0 {
			wait := time.NewTimer(d)
			defer wait.Stop()
			select {
			case <-t.end:
				return nil, io.EOF
			case <-wait.C:
			}
		}
		t.up.Add(uint64(len(b.b)))
		return b.b, nil
	}
}

func (t *Simulated) Write(b []byte) (int, error) {
	select {
	case <-t.end:
		return 0, io.ErrClosedPipe
	default:
	}
	t.down.Add(uint64(len(b)))
	return len(b), nil
}

func (t *Simulated) Close() error {
	t.once.Do(func() { close(t.end) })
	return nil
}
func (*Simulated) RemoteAddr() net.Addr     { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)} }
func (t *Simulated) Latency() time.Duration { return t.ping / 2 }

// Simulated tells whether the player isn't a real one, see Simulate.
func (c *Conn) Simulated() bool { return c.simulated != nil }

func (c *Conn) show(packets []packet.Packet) {
	if c.simulated != nil && c.simulated.receive != nil {
		for _, pk := range packets {
			c.simulated.receive(pk)
		}
	}
}
