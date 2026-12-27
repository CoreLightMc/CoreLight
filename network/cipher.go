package network

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
)

// direction encrypts or decrypts one side of a connection: AES-256-CTR with a counted checksum behind each batch.
type direction struct {
	key     []byte
	stream  cipher.Stream
	counter uint64
}

func newDirection(key []byte) (*direction, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	iv := append(append([]byte(nil), key[:12]...), 0, 0, 0, 2)
	return &direction{key: key, stream: cipher.NewCTR(b, iv)}, nil
}

func (d *direction) checksum(b []byte) []byte {
	h := sha256.New()
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], d.counter)
	d.counter++
	h.Write(n[:])
	h.Write(b)
	h.Write(d.key)
	return h.Sum(nil)[:8]
}

func (d *direction) encrypt(b []byte) []byte {
	b = append(b, d.checksum(b)...)
	d.stream.XORKeyStream(b, b)
	return b
}

func (d *direction) decrypt(b []byte) ([]byte, error) {
	if len(b) < 9 {
		return nil, errors.New("encrypted batch is too short")
	}
	d.stream.XORKeyStream(b, b)
	n := len(b) - 8
	if subtle.ConstantTimeCompare(d.checksum(b[:n]), b[n:]) != 1 {
		return nil, errors.New("encrypted batch has a wrong checksum")
	}
	return b[:n], nil
}

// handshake makes the key shared with a client and the token that tells the client how to make it as well.
func handshake(client *ecdsa.PublicKey, server *ecdsa.PrivateKey) (key []byte, jwt string, err error) {
	priv, err := server.ECDH()
	if err != nil {
		return nil, "", err
	}
	pub, err := client.ECDH()
	if err != nil {
		return nil, "", err
	}
	secret, err := priv.ECDH(pub)
	if err != nil {
		return nil, "", err
	}
	salt := make([]byte, 16)
	if _, err = rand.Read(salt); err != nil {
		return nil, "", err
	}
	der, err := x509.MarshalPKIXPublicKey(&server.PublicKey)
	if err != nil {
		return nil, "", err
	}
	jwt, err = signToken(
		map[string]string{"x5u": base64.StdEncoding.EncodeToString(der), "alg": "ES384"},
		map[string]string{"salt": base64.StdEncoding.EncodeToString(salt)}, server)
	sum := sha256.Sum256(append(salt, secret...))
	return sum[:], jwt, err
}
