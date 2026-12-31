package network

import (
	"crypto/ecdsa"
	"crypto/md5"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"github.com/google/uuid"
)

// Login says who a player is.
type Login struct {
	Name string
	UUID uuid.UUID
	// XUID is the player's Xbox number. It's only set if Xbox (or a trusted proxy) vouches for it.
	XUID          string
	Authenticated bool
	// IP is the player's address, also behind a trusted proxy.
	IP     string
	Client ClientData
	Skin   *types.SkinData

	key *ecdsa.PublicKey
}

// ClientData is what the game tells about itself and the device. A modified client can write anything here.
type ClientData struct {
	AnimatedImageData []struct {
		AnimationExpression, ImageHeight, ImageWidth, Type int64
		Frames                                             float64
		Image                                              string
	}
	ArmSize, CapeData, CapeId              string
	CapeImageHeight, CapeImageWidth        int64
	CapeOnClassicSkin                      bool
	ClientRandomId                         json.Number
	CurrentInputMode, DefaultInputMode     int64
	DeviceId, DeviceModel                  string
	DeviceOS                               int64
	GameVersion                            string
	GuiScale                               int64
	LanguageCode                           string
	MaxViewDistance, MemoryTier            int64
	OverrideSkin                           *bool
	PersonaPieces                          []personaPiece
	PersonaSkin                            bool
	PieceTintColors                        []personaTint
	PlatformOfflineId, PlatformOnlineId    string
	PlayFabId                              string
	PremiumSkin                            bool
	ProfileHash, SelfSignedId              string
	ServerAddress                          string
	SkinAnimationData, SkinColor, SkinData string
	SkinGeometryData                       string
	SkinGeometryDataEngineVersion          string
	SkinId                                 string
	SkinImageHeight, SkinImageWidth        int64
	SkinResourcePatch                      string
	ThirdPartyName                         string
	UIProfile                              int64

	// WaterdogXUID and WaterdogIP are added by the WaterdogPE proxy.
	WaterdogXUID string `json:"Waterdog_XUID"`
	WaterdogIP   string `json:"Waterdog_IP"`
}

type personaPiece struct {
	IsDefault                             bool
	PackId, PieceId, PieceType, ProductId string
}

type personaTint struct {
	Colors    []string
	PieceType string
}

// LoginError is a login that is refused. Message is shown to the player.
type LoginError struct {
	Message string
	Err     error
}

func (e *LoginError) Error() string { return fmt.Sprintf("%s (%v)", e.Message, e.Err) }
func (e *LoginError) Unwrap() error { return e.Err }

const notSignedIn = "You must be signed in to Xbox Live to join this server."

func badLogin(err error) error {
	return &LoginError{"Your login couldn't be verified. Try to join again.", err}
}

type authInfo struct {
	AuthenticationType int64
	Certificate, Token string
}

const (
	authFull       = 0
	authSelfSigned = 2

	mojangRootKey = "MHYwEAYHKoZIzj0CAQYFK4EEACIDYgAECRXueJeTDqNRRgJi/vlRufByu/2G0i2Ebt6YMar5QX/R0DIIyrJMcUpruK4QveTfJSTp3Shlq4Gk34cD/4GUWwkv0DVuzeuB+tXija7HBxii03NHDbPAD0AKnLr2wdAp"
	audience      = "api://auth-minecraft-services/multiplayer"
)

// identify checks the login packet. The rules follow the three ways the game has signed in over the versions.
func identify(pk *packet.LoginPacket, proto int64) (*Login, error) {
	info := authInfo{AuthenticationType: authSelfSigned, Certificate: pk.AuthInfoJson}
	if proto >= protocol.PROTOCOL_1_21_90 {
		info = authInfo{}
		if err := json.Unmarshal([]byte(pk.AuthInfoJson), &info); err != nil {
			return nil, err
		}
		if proto < protocol.PROTOCOL_1_21_93 {
			info.AuthenticationType = authSelfSigned
		}
	}
	l := &Login{}
	var keyDER []byte
	var err error
	switch {
	case info.AuthenticationType == authFull:
		keyDER, err = l.fromXboxToken(info.Token)
	case info.AuthenticationType == authSelfSigned && (proto >= protocol.PROTOCOL_1_26_20 || info.Token != "" && emptyChain(info.Certificate)):
		keyDER, err = l.fromOwnToken(info.Token)
	case info.AuthenticationType == authSelfSigned:
		keyDER, err = l.fromChain(info.Certificate, proto)
	default:
		err = fmt.Errorf("unsupported way to sign in: %d", info.AuthenticationType)
	}
	if err != nil {
		return nil, badLogin(err)
	}
	if l.key, err = parseKey(keyDER); err != nil {
		return nil, badLogin(err)
	}
	client, err := parseToken(pk.ClientDataJwt)
	if err == nil {
		err = client.verifySelf(keyDER)
	}
	if err != nil {
		return nil, badLogin(fmt.Errorf("client data: %w", err))
	}
	if err := json.Unmarshal(client.body, &l.Client); err != nil {
		return nil, badLogin(fmt.Errorf("client data: %w", err))
	}
	if l.Name == "" { // offline players of the newest versions
		l.Name = l.Client.ThirdPartyName
	}
	if !ValidName(l.Name) {
		return nil, &LoginError{"Your name isn't allowed on this server.", fmt.Errorf("invalid name %.40q", l.Name)}
	}
	if l.Skin, err = l.Client.skin(); err != nil {
		return nil, &LoginError{"Your skin isn't allowed on this server.", err}
	}
	return l, nil
}

// emptyChain recognises logins that only have the newer kind of token. Some proxies send them for all versions.
func emptyChain(cert string) bool {
	var c struct {
		Chain []string `json:"chain"`
	}
	return json.Unmarshal([]byte(cert), &c) == nil && strings.Join(c.Chain, "") == ""
}

// ValidName tells whether the name can be a player's: 1 to 16 letters, digits, spaces and underscores.
func ValidName(n string) bool {
	if n == "" || len(n) > 16 || strings.TrimSpace(n) == "" || strings.EqualFold(n, "rcon") || strings.EqualFold(n, "console") {
		return false
	}
	for _, r := range n {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == ' ') {
			return false
		}
	}
	return true
}

func (l *Login) fromChain(cert string, proto int64) ([]byte, error) {
	var c struct {
		Chain []string `json:"chain"`
	}
	if err := json.Unmarshal([]byte(cert), &c); err != nil {
		return nil, err
	}
	if len(c.Chain) == 0 || len(c.Chain) > 3 || proto >= protocol.PROTOCOL_1_21_93 && len(c.Chain) != 1 {
		return nil, fmt.Errorf("chain of %d certificates", len(c.Chain))
	}
	var key []byte
	found := false
	for i, s := range c.Chain {
		t, err := parseToken(s)
		if err == nil {
			err = t.verifySelf(key)
		}
		if err == nil {
			err = t.checkTime(time.Now())
		}
		if err != nil {
			return nil, fmt.Errorf("certificate %d: %w", i+1, err)
		}
		if key != nil && proto < protocol.PROTOCOL_1_21_93 && base64.StdEncoding.EncodeToString(key) == mojangRootKey {
			l.Authenticated = true
		}
		var body struct {
			ExtraData *struct {
				DisplayName string `json:"displayName"`
				Identity    string `json:"identity"`
				XUID        string
			} `json:"extraData"`
			PublicKey string `json:"identityPublicKey"`
		}
		if err := json.Unmarshal(t.body, &body); err != nil {
			return nil, err
		}
		if d := body.ExtraData; d != nil {
			if found {
				return nil, errors.New("more than one identity")
			}
			found = true
			if l.UUID, err = uuid.Parse(d.Identity); err != nil {
				return nil, err
			}
			l.Name, l.XUID = d.DisplayName, d.XUID
		}
		if key, err = base64.StdEncoding.DecodeString(body.PublicKey); err != nil || len(key) == 0 {
			return nil, errors.New("certificate without a key")
		}
	}
	if !found {
		return nil, errors.New("no identity")
	}
	if !l.Authenticated {
		l.XUID = ""
	} else if l.XUID == "" {
		return nil, errors.New("no Xbox number")
	}
	return key, nil
}

func (l *Login) fromOwnToken(s string) ([]byte, error) {
	t, err := parseToken(s)
	if err != nil {
		return nil, err
	}
	var c struct {
		Name     string          `json:"xname"`
		UUID     string          `json:"leguuid"`
		Key      string          `json:"cpk"`
		Audience json.RawMessage `json:"aud"`
	}
	if err := json.Unmarshal(t.body, &c); err != nil {
		return nil, err
	}
	der, err := base64.StdEncoding.DecodeString(c.Key)
	if err != nil {
		return nil, err
	}
	key, err := parseKey(der)
	if err != nil {
		return nil, err
	}
	if err := t.verifyEC(key); err != nil {
		return nil, err
	}
	if string(c.Audience) != `"`+audience+`"` {
		return nil, errors.New("token for another service")
	}
	if err := t.checkTime(time.Now()); err != nil {
		return nil, err
	}
	l.Name = c.Name
	l.UUID, err = uuid.Parse(c.UUID)
	return der, err
}

func (l *Login) fromXboxToken(s string) ([]byte, error) {
	t, err := parseToken(s)
	if err != nil {
		return nil, err
	}
	var h struct {
		KeyID string `json:"kid"`
	}
	var c struct {
		Name     string `json:"xname"`
		XUID     string `json:"xid"`
		Key      string `json:"cpk"`
		Issuer   string `json:"iss"`
		Audience string `json:"aud"`
	}
	if err := errors.Join(json.Unmarshal(t.header, &h), json.Unmarshal(t.body, &c)); err != nil {
		return nil, err
	}
	key, issuer, err := xboxKeys.get(h.KeyID)
	if err != nil {
		return nil, err
	}
	if err := t.verifyRSA(key); err != nil {
		return nil, err
	}
	if c.Issuer != issuer || c.Audience != audience {
		return nil, errors.New("token from or for another service")
	}
	if err := t.checkTime(time.Now()); err != nil {
		return nil, err
	}
	if c.XUID == "" {
		return nil, errors.New("no Xbox number")
	}
	l.Name, l.XUID, l.Authenticated = c.Name, c.XUID, true
	// The same UUID the older versions had for this account.
	id := md5.Sum([]byte("pocket-auth-1-xuid:" + c.XUID))
	id[6], id[8] = id[6]&0x0f|0x30, id[8]&0x3f|0x80
	l.UUID = id
	return base64.StdEncoding.DecodeString(c.Key)
}

// keyring holds the keys Mojang signs logins with. They change now and then.
type keyring struct {
	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	issuer  string
	last    time.Time     // of the last try to fetch them
	fetch   chan struct{} // closed when the fetch that is under way ends, or nil
	fetched error         // how the last one ended
	file    string        // where they are kept for a start without internet, or empty
	old     bool          // they are from the file, so they may have been withdrawn
	log     *slog.Logger
}

var xboxKeys keyring

const authService = "https://authorization.franchise.minecraft-services.net"

// keepKeys is how long keys from the file are good. After that a login needs the service again.
const keepKeys = 30 * 24 * time.Hour

// keyFile is the form of the file. The keys are public, so there's nothing secret in it.
type keyFile struct {
	Fetched time.Time         `json:"fetched"`
	Issuer  string            `json:"issuer"`
	Keys    map[string][]byte `json:"keys"` // PKIX, by their IDs
}

// KeepKeys makes the keys for checking logins outlast a restart, so that players can still be checked while the login service
// can't be reached. It never lets anyone in without a check.
func KeepKeys(file string, log *slog.Logger) {
	if err := xboxKeys.open(file, log, time.Now()); err != nil {
		log.Warn("the kept keys for checking logins can't be used, so they are fetched again", "err", err)
	}
}

func (k *keyring) open(file string, log *slog.Logger, now time.Time) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.file, k.log = file, log
	if k.keys != nil {
		return nil
	}
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var f keyFile
	if err := json.Unmarshal(b, &f); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if age := now.Sub(f.Fetched); age > keepKeys || age < -time.Hour {
		return nil
	}
	keys := map[string]*rsa.PublicKey{}
	for id, der := range f.Keys {
		key, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			return fmt.Errorf("%s: key %.60q: %w", file, id, err)
		}
		r, ok := key.(*rsa.PublicKey)
		if !ok {
			return fmt.Errorf("%s: key %.60q is no RSA key", file, id)
		}
		keys[id] = r
	}
	if len(keys) > 0 && f.Issuer != "" {
		k.keys, k.issuer, k.old = keys, f.Issuer, true
	}
	return nil
}

// save writes the file. A failure only means that the next start needs the service.
func (k *keyring) save(now time.Time) error {
	if k.file == "" {
		return nil
	}
	f := keyFile{Fetched: now, Issuer: k.issuer, Keys: map[string][]byte{}}
	for id, key := range k.keys {
		der, err := x509.MarshalPKIXPublicKey(key)
		if err != nil {
			return err
		}
		f.Keys[id] = der
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(k.file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(k.file+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(k.file+".tmp", k.file)
}

func (k *keyring) get(id string) (*rsa.PublicKey, string, error) {
	k.mu.Lock()
	key, issuer := k.keys[id], k.issuer
	wait := 30 * time.Minute
	switch {
	case key != nil && !k.old:
		k.mu.Unlock()
		return key, issuer, nil
	case key != nil:
		wait = 5 * time.Minute
	case k.keys == nil || k.old:
		wait = 5 * time.Second
	}
	if k.fetch == nil && time.Since(k.last) >= wait {
		k.last, k.fetch = time.Now(), make(chan struct{})
		go k.renew(k.fetch)
	}
	fetch := k.fetch
	k.mu.Unlock()
	if key != nil { // nobody waits for the internet if there's a key
		return key, issuer, nil
	}
	if fetch == nil {
		return nil, "", fmt.Errorf("unknown key %.60q", id)
	}
	<-fetch
	k.mu.Lock()
	defer k.mu.Unlock()
	if key := k.keys[id]; key != nil {
		return key, k.issuer, nil
	}
	if k.fetched != nil {
		return nil, "", fmt.Errorf("fetch Mojang's keys: %w", k.fetched)
	}
	return nil, "", fmt.Errorf("unknown key %.60q", id)
}

func (k *keyring) renew(done chan struct{}) {
	keys, issuer, err := fetchKeys()
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.fetched = err; err == nil {
		k.keys, k.issuer, k.old = keys, issuer, false
		if err := k.save(time.Now()); err != nil {
			k.log.Warn("the keys for checking logins can't be kept for a start without internet", "err", err)
		}
	}
	k.fetch = nil
	close(done)
}

// fetchKeys is a variable for tests.
var fetchKeys = func() (map[string]*rsa.PublicKey, string, error) {
	client := &http.Client{Timeout: 8 * time.Second}
	get := func(url string, v any) error {
		r, err := client.Get(url)
		if err != nil {
			return err
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			return fmt.Errorf("%s: %s", url, r.Status)
		}
		return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v)
	}
	var conf struct {
		Issuer string `json:"issuer"`
		Keys   string `json:"jwks_uri"`
	}
	if err := get(authService+"/.well-known/openid-configuration", &conf); err != nil {
		return nil, "", err
	}
	var set struct {
		Keys []struct {
			ID   string `json:"kid"`
			Type string `json:"kty"`
			Use  string `json:"use"`
			N, E string
		} `json:"keys"`
	}
	if err := get(conf.Keys, &set); err != nil {
		return nil, "", err
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		n, err1 := base64.RawURLEncoding.DecodeString(strings.TrimRight(k.N, "="))
		e, err2 := base64.RawURLEncoding.DecodeString(strings.TrimRight(k.E, "="))
		if k.Type != "RSA" || k.Use != "sig" || err1 != nil || err2 != nil || len(e) > 4 {
			continue
		}
		keys[k.ID] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	if len(keys) == 0 {
		return nil, "", errors.New("no usable keys")
	}
	return keys, conf.Issuer, nil
}

// ---- skins

func (c *ClientData) skin() (*types.SkinData, error) {
	var bad error
	b64 := func(s string) string {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			bad = fmt.Errorf("skin: %w", err)
		}
		return string(b)
	}
	image := func(h, w int64, data string) *types.SkinImage {
		if h < 0 || w < 0 || h > 1024 || w > 1024 || int64(len(data)) != h*w*4 {
			bad = fmt.Errorf("skin image of %dx%d has %d bytes", w, h, len(data))
			return types.NewSkinImage(0, 0, "")
		}
		return types.NewSkinImage(h, w, data)
	}
	var anims []*types.SkinAnimation
	for _, a := range c.AnimatedImageData {
		anims = append(anims, types.NewSkinAnimation(image(a.ImageHeight, a.ImageWidth, b64(a.Image)), a.Type, a.Frames, a.AnimationExpression))
	}
	var pieces []*types.PersonaSkinPiece
	for _, p := range c.PersonaPieces {
		id, _ := uuid.Parse(p.PackId)
		if t := pieceType(p.PieceType); t != nil {
			pieces = append(pieces, types.NewPersonaSkinPiece(p.PieceId, *t, id, p.IsDefault, p.ProductId))
		}
	}
	var tints []*types.PersonaPieceTintColor
	for _, p := range c.PieceTintColors {
		colors := make([]types.Color, 4)
		for i := range min(4, len(p.Colors)) {
			colors[i] = parseColor(p.Colors[i])
		}
		if t := pieceType(p.PieceType); t != nil {
			tints = append(tints, types.NewPersonaPieceTintColor(*t, colors))
		}
	}
	arm := types.SkinArmSizeType_WIDE
	if a := types.SkinArmSizeType_TryFrom(c.ArmSize); a != nil {
		arm = *a
	}
	color := parseColor(c.SkinColor)
	s := types.NewSkinData(c.SkinId, c.PlayFabId, b64(c.SkinResourcePatch), image(c.SkinImageHeight, c.SkinImageWidth, b64(c.SkinData)), anims,
		image(c.CapeImageHeight, c.CapeImageWidth, b64(c.CapeData)), b64(c.SkinGeometryData), b64(c.SkinGeometryDataEngineVersion), b64(c.SkinAnimationData),
		c.CapeId, nil, arm, &color, pieces, tints, types.SkinData_TRUSTED_SKIN_TRUE, c.PremiumSkin, c.PersonaSkin, c.CapeOnClassicSkin, true,
		c.OverrideSkin == nil || *c.OverrideSkin, c.ProfileHash)
	return s, bad
}

func pieceType(s string) *types.PersonaSkinPieceType {
	return types.PersonaSkinPieceType_TryFromJsonString(s)
}

func parseColor(s string) types.Color {
	var v int64
	fmt.Sscanf(strings.TrimPrefix(s, "#"), "%x", &v)
	return types.Color_FromARGB(v)
}
