package server

import (
	"errors"
	"slices"
	"time"

	"corelight/network"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/google/uuid"
)

// SimulatedClient is a client that a plugin plays, for tests with many players.
type SimulatedClient struct {
	Name string
	Skin *Skin
	// Protocol is the version of the game. 0 is the newest.
	Protocol int64
	// Ping is the time after which the server gets what the client sends.
	Ping time.Duration
	// Receive gets the packets that the server sends to this player alone or to a few at once, but not the movements of others.
	// It's called from several goroutines, must be quick and must not change the packets. It must answer like the game does, or the
	// player doesn't get into a world: see the chapter on networking in the guide.
	Receive func(packet.Packet)

	t    *network.Simulated
	conn *network.Conn
}

// Simulate lets a client join that isn't a real one. For the server and other plugins it's a player like any other, except that
// nothing about it is saved; see Player.Simulated. If the player is refused, Receive gets a DisconnectPacket.
func (s *Server) Simulate(c *SimulatedClient) error {
	if c.t != nil {
		return errors.New("this client is already used")
	}
	if !network.ValidName(c.Name) {
		return errors.New("invalid name")
	}
	if s.lists.isOp(c.Name) {
		return errors.New("this is the name of an operator")
	}
	if c.Skin == nil {
		return errors.New("the client has no skin")
	}
	if s.stopping.Load() {
		return errors.New("the server is stopping")
	}
	if c.Protocol == 0 {
		c.Protocol = slices.Max(protocol.ACCEPTED_PROTOCOL)
	}
	login := &network.Login{Name: c.Name, UUID: uuid.NewMD5(uuid.Nil, []byte("simulated:"+c.Name)), IP: "127.0.0.1", Skin: c.Skin}
	login.Client.LanguageCode, login.Client.GameVersion = "en_US", "simulated"
	conn, t, err := network.Simulate(login, c.Protocol, c.Ping, s.compression(), s.queueLimits(), s.Conf.Encryption, c.Receive)
	if err != nil {
		return err
	}
	c.conn, c.t = conn, t
	go s.protect("a simulated client", func() {
		t.Serve(conn, s.accept, func(err error) { s.Log.Error("packet couldn't be sent", "player", c.Name, "err", err) })
	})
	return nil
}

// Send gives packets to the server, all as one. It may be called from anywhere and doesn't wait. Like for real players, more than 40
// calls a second end the connection after a while.
func (c *SimulatedClient) Send(packets ...packet.Packet) error {
	if c.t == nil {
		return errors.New("the client hasn't joined")
	}
	return c.t.Send(packets...)
}

// Leave ends the connection as if the player had closed the game.
func (c *SimulatedClient) Leave() {
	if c.t != nil {
		c.t.Close()
	}
}

// Done is closed when the connection has ended. It may only be used after Simulate.
func (c *SimulatedClient) Done() <-chan struct{} { return c.conn.Done() }

// Traffic is how many bytes the server and the client have sent.
func (c *SimulatedClient) Traffic() (server, client uint64) {
	if c.t == nil {
		return 0, 0
	}
	return c.t.Traffic()
}

// Simulated tells whether the player isn't a real one, see Server.Simulate.
func (p *Player) Simulated() bool { return p.conn.Simulated() }

// Loaded tells whether the chunk with the block is in memory. Block would load or make it, which takes longer.
func (w *World) Loaded(p world.BlockPos) bool {
	w.mine()
	return w.chunks[p.Chunk()] != nil
}
