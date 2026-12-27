package network

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
)

var errSignature = errors.New("invalid signature")

// token is a JWT taken apart. Its content can't be trusted before verify.
type token struct {
	signed    string
	header    []byte
	body      []byte
	signature []byte
}

func parseToken(s string) (*token, error) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return nil, errors.New("a token must have 3 parts")
	}
	t := &token{signed: s[:len(parts[0])+1+len(parts[1])]}
	for i, dst := range []*[]byte{&t.header, &t.body, &t.signature} {
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[i], "="))
		if err != nil {
			return nil, fmt.Errorf("token part %d: %w", i+1, err)
		}
		*dst = b
	}
	return t, nil
}

func (t *token) verifyEC(key *ecdsa.PublicKey) error {
	if len(t.signature) != 96 {
		return errSignature
	}
	h := sha512.Sum384([]byte(t.signed))
	if !ecdsa.Verify(key, h[:], new(big.Int).SetBytes(t.signature[:48]), new(big.Int).SetBytes(t.signature[48:])) {
		return errSignature
	}
	return nil
}

func (t *token) verifyRSA(key *rsa.PublicKey) error {
	h := sha256.Sum256([]byte(t.signed))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, h[:], t.signature) != nil {
		return errSignature
	}
	return nil
}

// verifySelf checks a token that carries its own key. If expected is set, it must be that key.
func (t *token) verifySelf(expected []byte) error {
	var h struct {
		X5U string `json:"x5u"`
	}
	if err := json.Unmarshal(t.header, &h); err != nil {
		return err
	}
	der, err := base64.StdEncoding.DecodeString(h.X5U)
	if err != nil {
		return err
	}
	if expected != nil && !bytes.Equal(der, expected) {
		return errSignature
	}
	key, err := parseKey(der)
	if err != nil {
		return err
	}
	return t.verifyEC(key)
}

func (t *token) checkTime(now time.Time) error {
	var c struct {
		NotBefore *float64 `json:"nbf"`
		Expires   *float64 `json:"exp"`
	}
	if err := json.Unmarshal(t.body, &c); err != nil {
		return err
	}
	const drift = 60 // seconds the clocks may differ
	if c.NotBefore != nil && *c.NotBefore > float64(now.Unix()+drift) {
		return errors.New("the login isn't valid yet; check the clock of the device")
	}
	if c.Expires != nil && *c.Expires < float64(now.Unix()-drift) {
		return errors.New("the login has expired; check the clock of the device")
	}
	return nil
}

func parseKey(der []byte) (*ecdsa.PublicKey, error) {
	k, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, fmt.Errorf("public key: %w", err)
	}
	ec, ok := k.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P384() {
		return nil, errors.New("public key isn't on the P-384 curve")
	}
	return ec, nil
}

func signToken(header, body any, key *ecdsa.PrivateKey) (string, error) {
	h, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	s := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(b)
	sum := sha512.Sum384([]byte(s))
	r, v, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 96)
	r.FillBytes(sig[:48])
	v.FillBytes(sig[48:])
	return s + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}
