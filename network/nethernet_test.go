package network

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"github.com/df-mc/go-nethernet"
	"github.com/df-mc/go-nethernet/endpoint"
	"github.com/pion/webrtc/v5"
)

func listenTest(t *testing.T, auth bool) (*Listener, chan *Conn) {
	t.Helper()
	in := make(chan *Conn, 10)
	l, err := Listen(Config{
		Addr: "127.0.0.1:0", Auth: auth, Encryption: true, Compression: Compression{1, 256}, Pong: func() string { return "" }, RakNet: true,
		NetherNet: &NetherNetConfig{Addr: "127.0.0.1:0", KeyFile: filepath.Join(t.TempDir(), "nethernet.key"), Name: "test"},
		Accept:    func(c *Conn) { in <- c; <-c.Done() }, Log: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, in
}

func dialTest(t *testing.T, l *Listener, key *ecdsa.PrivateKey) (*Conn, error) {
	t.Helper()
	engine := nethernet.NewSettingEngine()
	// Only advertise the IPv4 loopback interface in this local test. Including
	// loopback alone still permits ICE to select another host interface on CI.
	engine.SetIncludeLoopbackCandidate(true)
	engine.SetIPFilter(func(i webrtc.IPFilterInfo) bool { return i.IP.Equal(net.IPv4(127, 0, 0, 1)) })
	d := nethernet.Dialer{Log: slog.New(slog.DiscardHandler), API: webrtc.NewAPI(webrtc.WithSettingEngine(engine))}
	if key != nil {
		id, err := nethernet.SelfSignedIdentity(key, authService+"/")
		if err != nil {
			t.Fatal(err)
		}
		d.Identity = id
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := d.DialContext(ctx, "http://"+l.NetherNetAddr().String(), endpoint.NewClient())
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { c.Abort() })
	return newConn(&netherConn{Conn: c, closing: new(atomic.Int64)}, Compression{1, 256}), nil
}

// answer waits for a packet from the server.
func answer[T packet.Packet](c *Conn) (want T, err error) {
	for {
		raw, err := c.readBatch()
		if err != nil {
			return want, err
		}
		for _, b := range raw {
			pk, err := packet.Decode(b, c.protocol, false)
			if err != nil {
				return want, err
			}
			if p, ok := pk.(T); ok {
				return p, nil
			}
		}
	}
}

// signIn sends what a game sends first, and returns the server's answer to the login if it isn't let in.
func signIn(t *testing.T, c *Conn, info, data string) string {
	t.Helper()
	const v = protocol.PROTOCOL_1_26_20
	c.protocol = v
	if err := c.sendNow(packet.RequestNetworkSettingsPacket_Create(v)); err != nil {
		t.Error(err)
		return ""
	}
	if _, err := answer[*packet.NetworkSettingsPacket](c); err != nil {
		t.Error(err)
		return ""
	}
	c.compressed = true
	if err := c.sendNow(packet.LoginPacket_Create(v, info, data)); err != nil {
		t.Error(err)
		return ""
	}
	pk, err := answer[*packet.DisconnectPacket](c)
	if err != nil {
		return ""
	}
	return *pk.Message
}

func TestNetherNetStatus(t *testing.T) {
	l, _ := listenTest(t, false)
	l.Status(Status{Motd: "Test", World: "city", Players: 3, Max: 50, Protocol: 5, Version: "1.2"})
	s, err := endpoint.NewClient().Status(context.Background(), "http://"+l.NetherNetAddr().String())
	if err != nil || s.ServerName != "Test" || s.PlayerCount != 3 || s.MaxPlayerCount != 50 {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestNetherNetLogin(t *testing.T) {
	l, in := listenTest(t, false)
	me := newClient(t)
	c, err := dialTest(t, l, me.key)
	if err != nil {
		t.Fatal(err)
	}
	go signIn(t, c, wrap(authSelfSigned, "", me.token(t, "Steve")), me.data(t))
	select {
	case s := <-in:
		if s.Login.Name != "Steve" || s.Login.IP != "127.0.0.1" || s.Login.Authenticated || s.in != nil {
			t.Fatalf("login name=%q ip=%q authenticated=%v encrypted twice=%v", s.Login.Name, s.Login.IP, s.Login.Authenticated, s.in != nil)
		}
		s.Close("bye")
	case <-time.After(10 * time.Second):
		t.Fatal("the login didn't come")
	}
}

// Someone who has got hold of a player's Xbox login must not get in with it: the connection has another key.
func TestNetherNetStolenLogin(t *testing.T) {
	mojang, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	xboxKeys.mu.Lock()
	old, issuer := xboxKeys.keys, xboxKeys.issuer
	xboxKeys.keys, xboxKeys.issuer = map[string]*rsa.PublicKey{"test": &mojang.PublicKey}, "mojang"
	xboxKeys.mu.Unlock()
	defer func() {
		xboxKeys.mu.Lock()
		xboxKeys.keys, xboxKeys.issuer = old, issuer
		xboxKeys.mu.Unlock()
	}()
	owner, thief := newClient(t), newClient(t)
	token := wrap(authFull, "", signRSA(t, mojang, map[string]any{"xname": "Alex", "xid": "123", "cpk": owner.x5u, "iss": "mojang", "aud": audience, "exp": time.Now().Unix() + 1000}))
	for _, auth := range []bool{true, false} {
		l, in := listenTest(t, auth)
		for name, key := range map[string]*ecdsa.PrivateKey{"owner": owner.key, "thief": thief.key, "nobody": nil} {
			c, err := dialTest(t, l, key)
			if err != nil {
				if name == "nobody" && auth {
					continue // already refused before the login
				}
				t.Fatal(name, auth, err)
			}
			said := make(chan string, 1)
			go func() { said <- signIn(t, c, token, owner.data(t)) }()
			select {
			case s := <-in:
				if name == "thief" || name == "nobody" && (auth || s.Login.Authenticated || s.Login.XUID != "") || name == "owner" && !s.Login.Authenticated {
					t.Errorf("%s got in (auth %v): %+v", name, auth, s.Login)
				}
				s.Close("bye")
			case m := <-said:
				if name != "thief" || m == "" {
					t.Errorf("%s (auth %v) was refused: %q", name, auth, m)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("%s (auth %v): no answer", name, auth)
			}
		}
	}
}

// Whatever comes in, the server must go on.
func TestNetherNetGarbage(t *testing.T) {
	l, in := listenTest(t, false)
	base := "http://" + l.NetherNetAddr().String()
	for _, body := range []string{"", "nonsense", "v=0\r\n", strings.Repeat("a=x\r\n", 1000), strings.Repeat("x", 2<<20)} {
		for _, path := range []string{"/v1/join/1", "/v1/join/x", "/v1/join/", "/"} {
			r, err := http.Post(base+path, "application/sdp", strings.NewReader(body))
			if err != nil {
				continue // it may hang up while something too large is still coming
			}
			r.Body.Close()
			if r.StatusCode == http.StatusOK {
				t.Errorf("%s with %.20q was accepted", path, body)
			}
		}
	}
	raw, err := net.Dial("tcp", l.NetherNetAddr().String())
	if err == nil {
		raw.Write(bytes.Repeat([]byte{0xfe, 0, 1}, 500))
		raw.Close()
	}
	me := newClient(t)
	for i := range 6 {
		c, err := dialTest(t, l, me.key)
		if err != nil {
			t.Fatal(err)
		}
		junk := make([]byte, 1+i*700)
		rand.Read(junk)
		c.t.Write(junk)
		select {
		case <-in:
			t.Fatal("got in with garbage")
		case <-time.After(50 * time.Millisecond):
		}
	}
	c, err := dialTest(t, l, me.key)
	if err != nil {
		t.Fatal(err)
	}
	go signIn(t, c, wrap(authSelfSigned, "", me.token(t, "Steve")), me.data(t))
	select {
	case <-in:
	case <-time.After(10 * time.Second):
		t.Fatal("no real login after the garbage")
	}
}

// The reason for a kick must arrive, without anyone waiting for a player who has stopped answering.
func TestNetherNetClose(t *testing.T) {
	l, in := listenTest(t, false)
	me := newClient(t)
	c, err := dialTest(t, l, me.key)
	if err != nil {
		t.Fatal(err)
	}
	said := make(chan string, 1)
	go func() { said <- signIn(t, c, wrap(authSelfSigned, "", me.token(t, "Steve")), me.data(t)) }()
	s := <-in
	why := "too slow"
	s.Send(packet.DisconnectPacket_Create(types.DisconnectReason_UNKNOWN, &why, &why))
	s.Close(why)
	select {
	case m := <-said:
		if m != why {
			t.Fatalf("got %q", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
	}

	c, err = dialTest(t, l, me.key)
	if err != nil {
		t.Fatal(err)
	}
	go signIn(t, c, wrap(authSelfSigned, "", me.token(t, "Steve")), me.data(t))
	s = <-in
	c.t.(*netherConn).Abort()
	begin := time.Now()
	s.SendBatch(make([]byte, 100000), nil)
	s.end("gone")
	if d := time.Since(begin); d > 200*time.Millisecond {
		t.Fatalf("closing took %v", d)
	}
}

func TestNetherNetPortTaken(t *testing.T) {
	l, _ := listenTest(t, false)
	conf := l.conf
	for _, taken := range []NetherNetConfig{
		{Addr: l.NetherNetAddr().String(), KeyFile: conf.NetherNet.KeyFile},
		{Addr: "127.0.0.1:0", KeyFile: conf.NetherNet.KeyFile, MinPort: uint16(l.Addr().(*net.UDPAddr).Port), MaxPort: uint16(l.Addr().(*net.UDPAddr).Port)},
		{Addr: "127.0.0.1:0", KeyFile: conf.NetherNet.KeyFile, Certificate: "missing.pem", Key: "missing.pem"},
	} {
		conf.NetherNet = &taken
		if again, err := Listen(conf); err == nil {
			again.Close()
			t.Errorf("%+v works", taken)
		}
	}
}

func TestServerKey(t *testing.T) {
	f := filepath.Join(t.TempDir(), "k")
	a, err := serverKey(f)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := serverKey(f); err != nil || !a.Equal(b) {
		t.Fatal("the key changed", err)
	}
}

func signRSA(t *testing.T, key *rsa.PrivateKey, body map[string]any) string {
	h, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "test"})
	b, _ := json.Marshal(body)
	s := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(b)
	return s + "." + rs256(t, key, s)
}

func rs256(t *testing.T, key *rsa.PrivateKey, s string) string {
	sum := sha256.Sum256([]byte(s))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(sig)
}
