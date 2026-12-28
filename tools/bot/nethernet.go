package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"log/slog"
	"time"

	"github.com/df-mc/go-nethernet"
	"github.com/df-mc/go-nethernet/endpoint"
	"github.com/pion/webrtc/v5"
	"github.com/sandertv/gophertunnel/minecraft"
)

// dial connects the way the flags say.
func (b *bot) dial(d minecraft.Dialer) (*minecraft.Conn, error) {
	if !*nether {
		return d.DialTimeout("raknet", *addr, 12*time.Second)
	}
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		return nil, err
	}
	id, err := nethernet.SelfSignedIdentity(key, "https://authorization.franchise.minecraft-services.net/")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	quiet := slog.New(slog.DiscardHandler)
	engine := nethernet.NewSettingEngine()
	engine.SetIncludeLoopbackCandidate(true) // for a server that listens only on this machine
	return d.DialContextNetwork(ctx, minecraft.NetherNet{
		Signaling: endpoint.NewClient(), Log: quiet,
		Dialer: nethernet.Dialer{Identity: id, Log: quiet, API: webrtc.NewAPI(webrtc.WithSettingEngine(engine))},
	}, "http://"+*addr)
}
