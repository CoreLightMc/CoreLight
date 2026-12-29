package network

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CoreLightMc/BedrockProtocol/packet"
)

type client struct {
	key  *ecdsa.PrivateKey
	x5u  string
	head map[string]string
}

func newClient(t *testing.T) client {
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	x := base64.StdEncoding.EncodeToString(der)
	return client{key, x, map[string]string{"alg": "ES384", "x5u": x}}
}

func (c client) sign(t *testing.T, body map[string]any) string {
	s, err := signToken(c.head, body, c.key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (c client) data(t *testing.T) string {
	return c.sign(t, map[string]any{"SkinData": base64.StdEncoding.EncodeToString(make([]byte, 64*64*4)), "SkinImageWidth": 64, "SkinImageHeight": 64,
		"SkinResourcePatch": "e30=", "ClientRandomId": 5, "GameVersion": "1.21.50", "ThirdPartyName": "Offline"})
}

const testID = "2535c0de-0000-4000-8000-000000000001"

func (c client) chain(t *testing.T, name, xuid string) string {
	b, _ := json.Marshal(map[string]any{"chain": []string{c.sign(t, map[string]any{"exp": time.Now().Unix() + 1000, "identityPublicKey": c.x5u,
		"extraData": map[string]any{"identity": testID, "displayName": name, "XUID": xuid}})}})
	return string(b)
}

func (c client) token(t *testing.T, name string) string {
	return c.sign(t, map[string]any{"exp": time.Now().Unix() + 1000, "aud": audience, "xname": name, "leguuid": testID, "cpk": c.x5u})
}

func wrap(kind int, cert, token string) string {
	b, _ := json.Marshal(authInfo{int64(kind), cert, token})
	return string(b)
}

func TestIdentify(t *testing.T) {
	c := newClient(t)
	try := func(proto int64, info string, data string) (*Login, error) {
		return identify(packet.LoginPacket_Create(proto, info, data), proto)
	}
	good := map[string]struct {
		proto int64
		info  string
		name  string
	}{
		"1.21.50":         {766, c.chain(t, "Steve", "123"), "Steve"},
		"1.21.90":         {818, wrap(0, c.chain(t, "Steve", "123"), "ignored"), "Steve"},
		"1.21.100":        {827, wrap(2, c.chain(t, "Steve", "123"), ""), "Steve"},
		"1.21.100 proxy":  {827, wrap(2, `{"chain":[""]}`, c.token(t, "Steve")), "Steve"},
		"1.26.20":         {975, wrap(2, "", c.token(t, "Steve")), "Steve"},
		"1.26.70 no name": {2259, wrap(2, "", c.token(t, "")), "Offline"},
	}
	for what, g := range good {
		l, err := try(g.proto, g.info, c.data(t))
		if err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if l.Name != g.name || l.UUID.String() != testID {
			t.Errorf("%s: got %s %s", what, l.Name, l.UUID)
		}
		if l.Authenticated || l.XUID != "" {
			t.Errorf("%s: a player who isn't signed in was believed to have the Xbox number %q", what, l.XUID)
		}
	}

	thief := newClient(t)
	expired := c.sign(t, map[string]any{"exp": time.Now().Unix() - 1000, "aud": audience, "xname": "Steve", "leguuid": testID, "cpk": c.x5u})
	root := client{thief.key, mojangRootKey, map[string]string{"alg": "ES384", "x5u": mojangRootKey}}
	tampered := strings.Split(c.token(t, "Steve"), ".")
	tampered[1] = strings.Split(c.token(t, "Admin"), ".")[1]
	bad := map[string]struct {
		proto int64
		info  string
		data  string
	}{
		"client data signed by someone else": {766, c.chain(t, "Steve", ""), thief.data(t)},
		"changed name":                       {975, wrap(2, "", strings.Join(tampered, ".")), c.data(t)},
		"expired":                            {975, wrap(2, "", expired), c.data(t)},
		"false Mojang key":                   {766, root.chain(t, "Steve", "123"), thief.data(t)},
		"colours in the name":                {766, c.chain(t, "§4Admin", ""), c.data(t)},
		"path in the name":                   {766, c.chain(t, "../ops", ""), c.data(t)},
		"console":                            {766, c.chain(t, "CONSOLE", ""), c.data(t)},
		"no signature":                       {975, wrap(2, "", strings.Join(tampered[:2], ".")+"."), c.data(t)},
		"empty":                              {2259, "{}", c.data(t)},
		"garbage":                            {766, "null", "a.b.c"},
	}
	for what, b := range bad {
		if l, err := try(b.proto, b.info, b.data); err == nil {
			t.Errorf("%s: accepted as %s", what, l.Name)
		}
	}
}

func TestCipher(t *testing.T) {
	server, player := newClient(t), newClient(t)
	key, _, err := handshake(&player.key.PublicKey, server.key)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := newDirection(key)
	in, _ := newDirection(key)
	for _, m := range []string{"a", "hello", strings.Repeat("x", 5000)} {
		b, err := in.decrypt(out.encrypt([]byte(m)))
		if err != nil || string(b) != m {
			t.Fatalf("%.10q came back as %.10q: %v", m, b, err)
		}
	}
	b := out.encrypt([]byte("hello"))
	b[0] ^= 1
	if _, err := in.decrypt(b); err == nil {
		t.Fatal("a changed message was accepted")
	}
}
