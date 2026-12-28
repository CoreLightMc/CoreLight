package network

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/df-mc/go-nethernet"
	"github.com/df-mc/go-nethernet/endpoint"
	"github.com/pion/ice/v5"
	"github.com/pion/webrtc/v5"
)

// NetherNet is the newer way of the game to connect. The game asks the server over HTTP (TCP) how to reach it, and then both talk
// over WebRTC (UDP), which is encrypted by itself. Newer games try it before RakNet.

// NetherNetConfig sets up NetherNet.
type NetherNetConfig struct {
	// Addr is the TCP address for the first question. The game asks on the port the player typed in.
	Addr string
	// KeyFile holds the key by which the game knows the server again. It's made if it doesn't exist.
	KeyFile string
	// Name may be shown when the game asks the player whether to trust the server.
	Name string
	// MinPort and MaxPort are the UDP ports to play over: 0 for any, the same for one that all players share.
	MinPort, MaxPort uint16
	// Addresses are told to the players instead of the machine's own, for a server behind a router.
	Addresses []string
	// Certificate and Key are PEM files for HTTPS. Without them it's plain HTTP.
	Certificate, Key string
}

// Status is what the server list shows.
type Status struct {
	Motd, World  string
	Players, Max int
	Creative     bool
	Protocol     int64
	Version      string
}

// serverKey reads the key of the server, or makes one.
func serverKey(path string) (*ecdsa.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			return nil, err
		}
		return key, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), 0o600)
	}
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, fmt.Errorf("%s isn't a PEM file", path)
	}
	key, err := x509.ParseECPrivateKey(block.Bytes)
	if err != nil { // PocketMine and others write the other form
		any, err2 := x509.ParsePKCS8PrivateKey(block.Bytes)
		var ok bool
		if key, ok = any.(*ecdsa.PrivateKey); err2 != nil || !ok {
			return nil, fmt.Errorf("%s has no usable key: %w", path, err)
		}
	}
	if key.Curve != elliptic.P384() {
		return nil, fmt.Errorf("%s must have a P-384 key", path)
	}
	return key, nil
}

type netherNet struct {
	l       *nethernet.Listener
	handler *endpoint.Handler
	web     *http.Server
	mux     io.Closer // the shared UDP port, or nil
	tcp     net.Addr
	closing atomic.Int64 // connections whose last messages are still on the way
}

func listenNetherNet(conf NetherNetConfig, auth bool, log_ *slog.Logger) (n *netherNet, err error) {
	host, _, err := net.SplitHostPort(conf.Addr)
	if err != nil {
		return nil, err
	}
	key, err := serverKey(conf.KeyFile)
	if err != nil {
		return nil, err
	}
	made := &netherNet{}
	n = made
	defer func() {
		if err != nil { // n is nil by now
			made.close()
		}
	}()

	quiet := slog.New(slog.DiscardHandler)
	if log_.Enabled(context.Background(), slog.LevelDebug) { // anyone can send nonsense here, so it isn't worth more
		quiet = log_.With("net", "nethernet")
	}
	engine := nethernet.NewSettingEngine()
	only := net.ParseIP(host) // of several addresses use only the one in the settings
	if only != nil && only.IsUnspecified() {
		only = nil
	}
	keep := func(ip net.IP) bool { return only == nil || only.Equal(ip) }
	engine.SetIPFilter(func(i webrtc.IPFilterInfo) bool { return keep(i.IP) })
	engine.SetIncludeLoopbackCandidate(only != nil && only.IsLoopback())
	switch {
	case conf.MinPort != 0 && conf.MinPort == conf.MaxPort:
		opts := []ice.UDPMuxFromPortOption{ice.UDPMuxFromPortWithIPFilter(keep)}
		if only != nil && only.IsLoopback() {
			opts = append(opts, ice.UDPMuxFromPortWithLoopback())
		}
		mux, err := ice.NewMultiUDPMuxFromPort(int(conf.MinPort), opts...)
		if err != nil {
			return nil, fmt.Errorf("UDP port %d: %w", conf.MinPort, err)
		}
		n.mux = mux
		engine.SetICEUDPMux(mux)
	case conf.MaxPort != 0:
		if err := engine.SetEphemeralUDPPortRange(conf.MinPort, conf.MaxPort); err != nil {
			return nil, err
		}
	}
	if len(conf.Addresses) > 0 {
		if err := engine.SetICEAddressRewriteRules(webrtc.ICEAddressRewriteRule{External: conf.Addresses, AsCandidateType: webrtc.ICECandidateTypeHost, Mode: webrtc.ICEAddressRewriteReplace}); err != nil {
			return nil, err
		}
	}

	var secure *tls.Config
	if conf.Certificate != "" || conf.Key != "" {
		cert, err := tls.LoadX509KeyPair(conf.Certificate, conf.Key)
		if err != nil {
			return nil, err
		}
		secure = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	}
	tcp, err := net.Listen("tcp", conf.Addr)
	if err != nil {
		return nil, err
	}
	n.tcp = tcp.Addr()
	n.handler = endpoint.HandlerConfig{Logger: quiet, DisablePongData: true}.New()
	n.l, err = nethernet.ListenConfig{
		Log:               quiet,
		API:               webrtc.NewAPI(webrtc.WithSettingEngine(engine)),
		DisableTrickleICE: true, // there is only one answer over HTTP
		AllowAnonymous:    !auth,
		IssueServerIdentity: func(context.Context) (*nethernet.Identity, error) {
			return nethernet.ServerIdentity(key, conf.Name)
		},
	}.Listen(n.handler)
	if err != nil {
		tcp.Close()
		return nil, err
	}
	n.web = &http.Server{Handler: polite(n.handler), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 25 * time.Second,
		IdleTimeout: 10 * time.Second, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	if secure != nil {
		tcp = tls.NewListener(tcp, secure)
	}
	go func() {
		if err := n.web.Serve(tcp); !errors.Is(err, http.ErrServerClosed) {
			log_.Error("NetherNet doesn't take players any more", "err", err)
		}
	}()
	return n, nil
}

const (
	mostAsking = 256 // requests at the same time
	// How many players may come from one address: many at once, for example after a restart, but not without end.
	joinsSaved     = 60
	joinsPerSecond = 2
)

// polite keeps one address from keeping the server busy with ever new connections, each of which costs a key exchange.
func polite(next http.Handler) http.Handler {
	busy := make(chan struct{}, mostAsking)
	var mu sync.Mutex
	type bucket struct {
		left float64
		last time.Time
	}
	from := map[string]*bucket{}
	allowed := func(ip string) bool {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if len(from) > 10000 {
			for k, b := range from {
				if now.Sub(b.last) > joinsSaved/joinsPerSecond*time.Second {
					delete(from, k)
				}
			}
		}
		b := from[ip]
		if b == nil {
			b = &bucket{joinsSaved, now}
			from[ip] = b
		}
		b.left = min(joinsSaved, b.left+now.Sub(b.last).Seconds()*joinsPerSecond)
		b.last = now
		if b.left < 1 {
			return false
		}
		b.left--
		return true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodPost {
			ip, _, _ := net.SplitHostPort(r.RemoteAddr)
			// Everyone comes from this machine if a web server is in front.
			if a := net.ParseIP(ip); (a == nil || !a.IsLoopback()) && !allowed(ip) {
				http.Error(w, "too many", http.StatusTooManyRequests)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (n *netherNet) status(s Status) {
	mode := endpoint.GameTypeSurvival
	if s.Creative {
		mode = endpoint.GameTypeCreative
	}
	n.handler.Status(endpoint.Status{ServerName: s.Motd, Protocol: int(s.Protocol), Version: s.Version, LevelName: s.World, PlayerCount: s.Players, MaxPlayerCount: s.Max, GameType: mode})
}

func (n *netherNet) accept() (Transport, error) {
	c, err := n.l.Accept()
	if err != nil {
		return nil, err
	}
	return &netherConn{Conn: c.(*nethernet.Conn), closing: &n.closing}, nil
}

func (n *netherNet) close() error {
	var errs []error
	if n.web != nil {
		errs = append(errs, n.web.Close())
	}
	if n.l != nil {
		for end := time.Now().Add(4 * time.Second); n.closing.Load() > 0 && time.Now().Before(end); {
			time.Sleep(10 * time.Millisecond)
		}
		errs = append(errs, n.l.Close())
	}
	if n.mux != nil {
		errs = append(errs, n.mux.Close())
	}
	return errors.Join(errs...)
}

// netherConn is the connection of one player.
type netherConn struct {
	*nethernet.Conn
	addr    atomic.Pointer[net.UDPAddr]
	closing *atomic.Int64
}

// Close returns at once, because a world may be waiting for it. The player still gets what was sent before, such as the reason for a kick.
func (c *netherConn) Close() error {
	c.closing.Add(1)
	go func() {
		defer c.closing.Add(-1)
		c.Conn.Close()
	}()
	return nil
}

// RemoteAddr is where the player's messages really come from. It stays known after the connection has ended.
func (c *netherConn) RemoteAddr() net.Addr {
	if a, ok := c.Conn.RemoteAddr().(*nethernet.Addr); ok && a.SelectedCandidate != nil {
		if ip := net.ParseIP(a.SelectedCandidate.Address); ip != nil {
			c.addr.Store(&net.UDPAddr{IP: ip, Port: int(a.SelectedCandidate.Port)})
		}
	}
	if a := c.addr.Load(); a != nil {
		return a
	}
	return &net.UDPAddr{IP: net.IPv4zero}
}

// secure tells that the connection encrypts everything by itself, and which key the player has proven to have (or nil).
func (c *netherConn) secure() *ecdsa.PublicKey { return c.PublicKey() }
