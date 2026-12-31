package network

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Without internet, logins are still checked with the keys from the last time. Nothing makes the check weaker.
func TestKeptKeys(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	next, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	normal := fetchKeys
	defer func() { fetchKeys = normal }()
	online := func(id string, k *rsa.PrivateKey) {
		fetchKeys = func() (map[string]*rsa.PublicKey, string, error) {
			return map[string]*rsa.PublicKey{id: &k.PublicKey}, "mojang", nil
		}
	}
	tried := make(chan bool, 9)
	offline := func() {
		fetchKeys = func() (map[string]*rsa.PublicKey, string, error) {
			tried <- true
			return nil, "", errors.New("no internet")
		}
	}
	file, quiet := filepath.Join(t.TempDir(), "cache", "keys.json"), slog.New(slog.DiscardHandler)
	start := func(now time.Time) *keyring {
		k := &keyring{}
		if err := k.open(file, quiet, now); err != nil {
			t.Fatal(err)
		}
		return k
	}
	settled := func(k *keyring) {
		k.mu.Lock()
		f := k.fetch
		k.mu.Unlock()
		if f != nil {
			<-f
		}
	}

	offline()
	if _, _, err := start(time.Now()).get("a"); err == nil {
		t.Fatal("a key out of nowhere")
	}
	<-tried
	online("a", key)
	if got, issuer, err := start(time.Now()).get("a"); err != nil || !got.Equal(&key.PublicKey) || issuer != "mojang" {
		t.Fatal(got, issuer, err)
	}

	offline()
	k := start(time.Now())
	if got, issuer, err := k.get("a"); err != nil || !got.Equal(&key.PublicKey) || issuer != "mojang" {
		t.Fatal("the kept key is lost:", err)
	}
	settled(k)
	<-tried // it was renewed in the background, in vain
	if _, _, err := k.get("a"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := k.get("b"); err == nil {
		t.Fatal("an unknown key was accepted")
	}
	if _, _, err := start(time.Now().Add(keepKeys + time.Hour)).get("a"); err == nil {
		t.Fatal("a key from long ago was accepted")
	}

	// Back online, a key that was withdrawn ends.
	online("b", next)
	k = start(time.Now())
	k.get("a")
	settled(k)
	if _, _, err := k.get("a"); err == nil {
		t.Fatal("a withdrawn key was accepted")
	}
	if _, _, err := k.get("b"); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(file, []byte(`{"keys":{"a":"AAAA"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (&keyring{}).open(file, quiet, time.Now()); err == nil {
		t.Fatal("a broken file was read")
	}
}
