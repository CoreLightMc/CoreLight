package network

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"github.com/sandertv/go-raknet"
)

// Config sets up a Listener.
type Config struct {
	Addr string
	// Auth refuses players who aren't signed in to Xbox. Turn it off only behind a proxy that checks them.
	Auth bool
	// Proxies are the addresses of WaterdogPE proxies whose word on a player's Xbox number and IP is taken.
	Proxies     []string
	Encryption  bool
	Compression Compression
	Limits      Limits
	// Protocols are the versions that may join.
	Protocols Protocols
	// Pong returns the text shown in the server list.
	Pong func() string
	// RakNet and NetherNet are the ways to connect. At least one is needed; NetherNet is off if it's nil.
	RakNet    bool
	NetherNet *NetherNetConfig
	// Accept is called for every player who logged in, each time in a new goroutine. The connection ends when it returns.
	Accept func(*Conn)
	Log    *slog.Logger
}

// Listener takes players in over RakNet, NetherNet or both.
type Listener struct {
	bytes      byteCounts
	ipv4, ipv6 string
	conf       Config
	raknet     *raknet.Listener // or nil
	socket     *listening       // of raknet
	nether     *netherNet       // or nil
	key        *ecdsa.PrivateKey
}

// Listen starts to take players in.
func Listen(conf Config) (*Listener, error) {
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return nil, err
	}
	l := &Listener{conf: conf, key: key}
	if !conf.RakNet && conf.NetherNet == nil {
		return nil, errors.New("there is no way to connect: neither RakNet nor NetherNet is on")
	}
	if conf.RakNet {
		if l.raknet, err = (raknet.ListenConfig{UpstreamPacketListener: socketReporter{l}}).Listen(conf.Addr); err != nil {
			return nil, fmt.Errorf("listen on %s: %w", conf.Addr, err)
		}
		l.raknet.PongDataFunc(func(net.Addr) []byte { return []byte(conf.Pong()) })
	}
	if conf.NetherNet != nil {
		if l.nether, err = listenNetherNet(*conf.NetherNet, conf.Auth, conf.Log); err != nil {
			l.Close()
			return nil, fmt.Errorf("NetherNet on %s: %w", conf.NetherNet.Addr, err)
		}
		go l.accept(l.nether.accept)
	}
	if conf.RakNet {
		go l.accept(func() (Transport, error) {
			c, err := l.raknet.Accept()
			if err != nil {
				return nil, err
			}
			return l.socket.conn(c.(*raknet.Conn)), nil
		})
	}
	return l, nil
}

type byteCounts struct{ up, down atomic.Uint64 }

// Bytes counts game transport payloads, excluding lower-level headers and retransmissions.
func (l *Listener) Bytes() (uint64, uint64) { return l.bytes.up.Load(), l.bytes.down.Load() }

// RakNetAddresses returns the bound UDP endpoints by family.
func (l *Listener) RakNetAddresses() (string, string) { return l.ipv4, l.ipv6 }

type socketReporter struct{ l *Listener }

func (r socketReporter) ListenPacket(network, address string) (net.PacketConn, error) {
	c, err := net.ListenPacket(network, address)
	if err != nil {
		return nil, err
	}
	a := c.LocalAddr().(*net.UDPAddr)
	if a.IP.To4() != nil {
		r.l.ipv4 = a.String()
	} else {
		r.l.ipv6 = a.String()
		if a.IP.IsUnspecified() {
			r.l.ipv4 = mappedAddress(c.(*net.UDPConn), a.Port)
		}
	}
	r.l.socket = &listening{PacketConn: c, heard: map[netip.AddrPort]*atomic.Int64{}}
	return r.l.socket, nil
}

// ID is the server's number in the list of LAN games.
func (l *Listener) ID() int64 {
	if l.raknet == nil {
		return 1
	}
	return l.raknet.ID()
}

// Addr is the address the server listens on.
func (l *Listener) Addr() net.Addr {
	if l.raknet == nil {
		return l.nether.tcp
	}
	return l.raknet.Addr()
}

// NetherNetAddr is the TCP address on which the game asks for NetherNet, or nil if it's off.
func (l *Listener) NetherNetAddr() net.Addr {
	if l.nether == nil {
		return nil
	}
	return l.nether.tcp
}

// Status changes what players who come over NetherNet see in the server list. For RakNet that's Config.Pong.
func (l *Listener) Status(s Status) {
	if l.nether != nil {
		l.nether.status(s)
	}
}

// Close stops taking players in. Connected players must be closed before.
func (l *Listener) Close() error {
	var errs []error
	if l.raknet != nil {
		errs = append(errs, l.raknet.Close())
	}
	if l.nether != nil {
		errs = append(errs, l.nether.close())
	}
	return errors.Join(errs...)
}

func (l *Listener) accept(next func() (Transport, error)) {
	for {
		t, err := next()
		if err != nil {
			return // closed
		}
		c := newConn(t, l.conf.Compression)
		c.bytes = &l.bytes
		c.limits = l.conf.Limits.orDefault()
		if r, ok := t.(*rakNetConn); ok {
			c.watch(r.quiet, mostQuiet)
		}
		go l.handle(c)
	}
}

func (l *Listener) handle(c *Conn) {
	log := l.conf.Log.With("addr", c.Addr().String())
	defer c.finish()
	defer func() {
		if r := recover(); r != nil {
			log.Error("connection crashed", "panic", r)
		}
	}()
	timeout := time.AfterFunc(10*time.Second, func() { c.end("login took too long") })
	err := l.login(c)
	if !timeout.Stop() && err == nil {
		err = errors.New("login took too long")
	}
	if err != nil {
		var le *LoginError
		if errors.As(err, &le) {
			c.sendNow(packet.DisconnectPacket_Create(types.DisconnectReason_UNKNOWN, &le.Message, &le.Message))
			time.Sleep(200 * time.Millisecond) // closing at once would drop the message
		}
		if r := c.Reason(); r != "" {
			err = errors.New(r)
		}
		log.Info("Login failed", "category", "LOGIN", "err", err)
		return
	}
	go c.write(func(err error) { log.Error("packet couldn't be sent", "player", c.Login.Name, "err", err) })
	l.conf.Accept(c)
}

// next reads packets until one of the wanted type comes.
func next[T packet.Packet](c *Conn) (want T, err error) {
	for {
		raw, err := c.readBatch()
		if err != nil {
			return want, err
		}
		for _, b := range raw {
			pk, err := packet.Decode(b, c.protocol, true)
			var extra *packet.UnreadError
			if err != nil && !errors.As(err, &extra) {
				return want, err
			}
			if p, ok := pk.(T); ok {
				return p, nil
			}
		}
	}
}

func (l *Listener) login(c *Conn) error {
	req, err := next[*packet.RequestNetworkSettingsPacket](c)
	if err != nil {
		return err
	}
	v := req.ProtocolVersion
	if !protocol.Supported(v) {
		status := packet.PlayStatusPacket_LOGIN_FAILED_SERVER
		if v < protocol.CURRENT_PROTOCOL {
			status = packet.PlayStatusPacket_LOGIN_FAILED_CLIENT
		}
		c.sendNow(packet.PlayStatusPacket_Create(status))
		time.Sleep(200 * time.Millisecond)
		return fmt.Errorf("version %d isn't supported", v)
	}
	c.protocol = v
	if err := c.sendNow(packet.NetworkSettingsPacket_Create(1, types.CompressionAlgorithm_ZLIB, false, 0, 0, types.SCTPRecoveryProfile_FAST)); err != nil {
		return err
	}
	c.compressed = true
	pk, err := next[*packet.LoginPacket](c)
	if err != nil {
		return err
	}
	if !l.conf.Protocols.Allow(v) { // only now does the game show a message
		return &LoginError{fmt.Sprintf("Your version of Minecraft isn't allowed on this server.\nAllowed: %s", l.conf.Protocols), fmt.Errorf("version %s, protocol %d", VersionName(v), v)}
	}
	if c.Login, err = identify(pk, v); err != nil {
		return err
	}
	c.protocol = protocol.Format(v, c.Login.Client.GameVersion)
	host, _, _ := net.SplitHostPort(c.Addr().String())
	c.Login.IP = host
	fromProxy := false
	if l.trusted(host) {
		if d := &c.Login.Client; d.WaterdogIP != "" {
			c.Login.IP = d.WaterdogIP
			if d.WaterdogXUID != "" {
				c.Login.XUID, c.Login.Authenticated = d.WaterdogXUID, true
				fromProxy = true
			}
		}
	}
	if l.conf.Auth && !c.Login.Authenticated {
		return &LoginError{notSignedIn, fmt.Errorf("the game sent %q without an Xbox sign-in; version %s, protocol %d", c.Login.Name, c.Login.Client.GameVersion, v)}
	}
	if c.sealed != nil {
		// Someone could have recorded this login elsewhere. The connection knows whose key the player really has.
		if c.Login.Authenticated && !fromProxy {
			switch key := c.sealed.secure(); {
			case key != nil && c.Login.key.Equal(key):
			case key == nil && !l.conf.Auth: // may play, but nobody vouches for the Xbox number
				c.Login.Authenticated, c.Login.XUID = false, ""
			default:
				return badLogin(errors.New("the login belongs to another connection"))
			}
		}
		return nil // it's encrypted already
	}
	if l.conf.Encryption {
		if err := c.startEncryption(l.key); err != nil {
			return err
		}
		if _, err := next[*packet.ClientToServerHandshakePacket](c); err != nil {
			return err
		}
	}
	return nil
}

func (l *Listener) trusted(host string) bool {
	ip := net.ParseIP(host)
	for _, p := range l.conf.Proxies {
		if q := net.ParseIP(strings.TrimSpace(p)); q != nil && q.Equal(ip) {
			return true
		}
	}
	return false
}
