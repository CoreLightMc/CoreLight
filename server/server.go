// Package server is the game itself: worlds, players, commands and plugins. It follows PocketMine-MP (NetherGames)
// in how it behaves and in the names plugins use.
//
// One goroutine, the main loop, runs all of it, so plugins need no locks. Only network traffic, reading and writing
// worlds and encoding chunks happen elsewhere. Code from other goroutines gets into the main loop with Server.Do.
package server

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"apex/network"
	"apex/protocol"
)

// Name and Version of the software.
const (
	Name    = "ApexPM"
	Version = "0.1.0"
)

// Server is a running server.
type Server struct {
	Path string // the folder of the server
	Conf Config
	Log  *slog.Logger

	listener *network.Listener
	started  time.Time
	tick     int64
	tasks    []*Task
	events   events
	plugins  []*Context
	commands commandMap
	packs    *packs

	worlds       map[string]*World
	defaultWorld *World
	players      map[string]*Player // everyone who has logged in, by lower-case name
	online       []*Player          // those who have joined, in that order
	nextEntity   int64
	lists        lists
	permissions  map[string]Default

	mu       sync.Mutex
	queue    []func()
	wake     chan struct{}
	stopping bool
	stopped  chan struct{}
	pong     atomic.Pointer[string]
	encoding chan struct{} // limits the goroutines that encode chunks

	tickTimes [100]time.Duration
}

// Start loads everything in a folder and starts the server. Plugins must be registered before.
func Start(path string, log *slog.Logger) (*Server, error) {
	begin := time.Now()
	conf, err := loadConfig(path)
	if err != nil {
		return nil, err
	}
	s := &Server{Path: path, Conf: conf, Log: log, started: begin, worlds: map[string]*World{}, players: map[string]*Player{},
		nextEntity: 1, permissions: map[string]Default{}, wake: make(chan struct{}, 1), stopped: make(chan struct{}),
		encoding: make(chan struct{}, max(1, runtime.NumCPU()-1))}
	if s.lists, err = loadLists(path); err != nil {
		return nil, err
	}
	if s.packs, err = loadPacks(filepath.Join(path, "resource_packs")); err != nil {
		return nil, err
	}
	if n := len(s.packs.list); n > 0 {
		log.Info("resource packs loaded", "count", n)
	}
	s.registerCommands()
	for _, name := range append([]string{conf.LevelName}, conf.Worlds...) {
		if _, err := s.LoadWorld(name); errors.Is(err, os.ErrNotExist) && name == conf.LevelName {
			log.Info("creating the world", "name", name, "type", conf.LevelType)
			_, err = s.CreateWorld(name, conf.LevelType, conf.GeneratorSettings, conf.LevelSeed)
			if err != nil {
				return nil, err
			}
		} else if err != nil {
			err = fmt.Errorf("world %s: %w", name, err)
			if name == conf.LevelName {
				return nil, err
			}
			log.Error("world couldn't be loaded", "err", err)
		}
	}
	s.defaultWorld = s.worlds[strings.ToLower(conf.LevelName)]
	s.updatePong()
	s.enablePlugins()
	s.listener, err = network.Listen(network.Config{
		Addr: fmt.Sprintf("%s:%d", conf.IP, conf.Port), Auth: conf.XboxAuth, Proxies: conf.Proxies, Encryption: conf.Encryption,
		Compression: s.compression(), Pong: func() string { return *s.pong.Load() }, Accept: s.accept, Log: log,
	})
	if err != nil {
		s.shutdown()
		return nil, err
	}
	s.updatePong()
	go s.loop()
	log.Info("server is ready", "address", s.listener.Addr(), "took", time.Since(begin).Round(time.Millisecond))
	return s, nil
}

func (s *Server) compression() network.Compression {
	return network.Compression{Level: s.Conf.CompressionLevel, Threshold: s.Conf.CompressionThreshold}
}

// Do runs f in the main loop, soon. It can be called from any goroutine.
func (s *Server) Do(f func()) {
	s.mu.Lock()
	s.queue = append(s.queue, f)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Wait is Do that waits until f is done. It must not be called in the main loop. It returns false if the server stopped.
func (s *Server) Wait(f func()) bool {
	done := make(chan struct{})
	s.Do(func() { defer close(done); f() })
	select {
	case <-done:
		return true
	case <-s.stopped:
		return false
	}
}

func (s *Server) loop() {
	t := time.NewTicker(time.Second / TicksPerSecond)
	defer t.Stop()
	for !s.stopping {
		select {
		case <-s.wake:
			s.runQueue()
		case <-t.C:
			begin := time.Now()
			s.protect("tick", s.doTick)
			d := time.Since(begin)
			s.tickTimes[s.tick%int64(len(s.tickTimes))] = d
			if d > time.Second {
				s.Log.Warn("a tick took very long", "took", d.Round(time.Millisecond))
			}
		}
	}
	s.shutdown()
	close(s.stopped)
}

func (s *Server) runQueue() {
	s.mu.Lock()
	q := s.queue
	s.queue = nil
	s.mu.Unlock()
	for _, f := range q {
		s.protect("work", f)
	}
}

// protect keeps a bug in one part from stopping the server.
func (s *Server) protect(what string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			s.Log.Error(what+" crashed", "panic", r, "stack", stack())
		}
	}()
	f()
}

func stack() string {
	b := make([]byte, 8192)
	return string(b[:runtime.Stack(b, false)])
}

func (s *Server) doTick() {
	s.tick++
	s.runTasks()
	for _, p := range s.players {
		p.tick()
	}
	for _, w := range s.worlds {
		w.tick()
	}
	if s.tick%TicksPerSecond == 0 {
		s.updatePong()
	}
	if n := int64(s.Conf.AutosaveMinutes) * 60 * TicksPerSecond; n > 0 && s.tick%n == 0 {
		s.SaveAll()
	}
}

func (s *Server) updatePong() {
	mode := "Survival"
	if s.Conf.GameMode == Creative {
		mode = "Creative"
	}
	id := int64(1)
	if s.listener != nil {
		id = s.listener.ID()
	}
	motd := strings.NewReplacer(";", "\\;", "\n", " ").Replace(s.Conf.Motd)
	p := fmt.Sprintf("MCPE;%s;%d;%s;%d;%d;%d;%s;%s;1;%d;%d;", motd, protocol.CURRENT_PROTOCOL, protocol.MINECRAFT_VERSION_NETWORK,
		len(s.online), s.Conf.MaxPlayers, id, Name, mode, s.Conf.Port, s.Conf.Port)
	s.pong.Store(&p)
}

// Stop ends the server after the current work. Wait for Stopped to know when all is saved.
func (s *Server) Stop() { s.Do(func() { s.stopping = true }) }

// Stopped is closed when the server has stopped.
func (s *Server) Stopped() <-chan struct{} { return s.stopped }

func (s *Server) shutdown() {
	s.Log.Info("stopping")
	for _, p := range s.players {
		p.Disconnect("Server closed")
	}
	// The connections end by themselves; what's left of the players is cleaned up here.
	for _, p := range mapValues(s.players) {
		s.protect("goodbye", func() { p.leave("Server closed") }) // the worlds must be saved whatever happens
	}
	for i := len(s.plugins) - 1; i >= 0; i-- {
		s.plugins[i].disable()
	}
	for _, w := range s.worlds {
		if err := w.close(); err != nil {
			s.Log.Error("world couldn't be saved", "world", w.Name(), "err", err)
		}
	}
	if s.listener != nil {
		time.Sleep(300 * time.Millisecond) // let the last messages reach the players
		s.listener.Close()
	}
	s.Log.Info("stopped")
}

// SaveAll saves all worlds and players.
func (s *Server) SaveAll() {
	for _, w := range s.worlds {
		w.Save()
	}
	for _, p := range s.online {
		p.save()
	}
}

// Tick is the number of ticks since the start.
func (s *Server) Tick() int64 { return s.tick }

// TPS is how many ticks per second the server manages, and load how much of its time it needs (0 to 1).
func (s *Server) TPS() (tps, load float64) {
	var sum time.Duration
	n := min(s.tick, int64(len(s.tickTimes)))
	for _, d := range s.tickTimes {
		sum += d
	}
	if n == 0 {
		return TicksPerSecond, 0
	}
	load = sum.Seconds() / float64(n) * TicksPerSecond
	return min(TicksPerSecond, TicksPerSecond/max(load, 1e-9)), load
}

// ---- players

// Players returns everyone who has joined.
func (s *Server) Players() []*Player { return slices.Clone(s.online) }

// Player finds a player by their exact name; upper and lower case don't matter.
func (s *Server) Player(name string) *Player {
	if p := s.players[strings.ToLower(name)]; p != nil && p.joined {
		return p
	}
	return nil
}

// FindPlayer finds the player whose name starts with prefix. The closest match wins.
func (s *Server) FindPlayer(prefix string) *Player {
	if p := s.Player(prefix); p != nil {
		return p
	}
	var best *Player
	for _, p := range s.online {
		if strings.HasPrefix(strings.ToLower(p.Name()), strings.ToLower(prefix)) && (best == nil || len(p.Name()) < len(best.Name())) {
			best = p
		}
	}
	return best
}

// Broadcast sends a message to all players and the console.
func (s *Server) Broadcast(message string) {
	s.Log.Info(Clean(message))
	s.send(s.online, protocol.TextPacket_Raw(message))
}

// send sends packets to several players, encoding them only once for each version.
func (s *Server) send(to []*Player, packets ...protocol.Packet) {
	if len(to) == 0 {
		return
	}
	if hasHandlers[PacketSendEvent](s) {
		for _, p := range to {
			p.Send(packets...)
		}
		return
	}
	sh := network.Share(packets...)
	for _, p := range to {
		p.conn.SendShared(sh)
	}
}

// accept lets a player who has signed in into the server and handles their packets. It runs in its own goroutine.
func (s *Server) accept(c *network.Conn) {
	var p *Player
	if !s.Wait(func() { p = s.login(c) }) || p == nil {
		<-c.Done()
		return
	}
	waiting := make(chan struct{}, 256) // a player can't fill the main loop's queue
	problems := 0
	err := c.Read(func(pk protocol.Packet) {
		select {
		case waiting <- struct{}{}:
		case <-s.stopped:
			return
		}
		s.Do(func() {
			defer func() { <-waiting }()
			p.handle(pk)
		})
	}, func(err error) error {
		s.Log.Debug("packet not understood", "player", p.Name(), "err", err)
		if problems++; problems > 50 {
			return errors.New("too many invalid packets")
		}
		return nil
	})
	reason := c.Reason()
	if reason == "" {
		reason = "left"
		s.Log.Debug("connection ended", "player", p.Name(), "err", err)
	}
	s.Do(func() { p.leave(reason) })
}

// login checks whether the player may come in, and starts with the resource packs. It returns nil if not.
func (s *Server) login(c *network.Conn) *Player {
	l := c.Login
	log := s.Log.With("player", l.Name)
	refuse := func(message string) *Player {
		log.Info("refused", "ip", l.IP, "reason", Clean(message))
		c.Send(disconnectPacket(message))
		c.Close(message)
		return nil
	}
	if s.stopping {
		return refuse("Server closed")
	}
	if e := Call(s, &PlayerPreLoginEvent{Login: l}); e.Refuse != "" {
		return refuse(e.Refuse)
	}
	if b, ok := s.lists.banned(l.Name); ok {
		return refuse("You are banned" + reasonText(b.Reason))
	}
	op := s.lists.isOp(l.Name)
	if s.Conf.Whitelist && !op && !s.lists.whitelisted(l.Name) {
		return refuse("Server is white-listed")
	}
	if len(s.players) >= s.Conf.MaxPlayers && !op {
		return refuse("Server is full")
	}
	for _, old := range s.players {
		same := old.UUID() == l.UUID
		if !same && !strings.EqualFold(old.Name(), l.Name) {
			continue
		}
		// Only Xbox can tell that it's really the same person. Otherwise anyone could throw others out by their name.
		if !l.Authenticated || !old.login.Authenticated || old.login.XUID != l.XUID {
			return refuse("Someone with this name is already playing")
		}
		old.Disconnect("Logged in from another location")
		old.leave("logged in from another location")
	}
	p := newPlayer(s, c)
	s.players[strings.ToLower(l.Name)] = p
	log.Info("logged in", "ip", l.IP, "version", l.Client.GameVersion, "protocol", c.Protocol())
	c.Send(protocol.PlayStatusPacket_Create(protocol.PlayStatusPacket_LOGIN_SUCCESS), s.packs.info())
	return p
}

func reasonText(r string) string {
	if r == "" {
		return ""
	}
	return ": " + r
}

func disconnectPacket(message string) protocol.Packet {
	return protocol.DisconnectPacket_Create(protocol.DisconnectReason_UNKNOWN, &message, &message)
}

func mapValues[K comparable, V any](m map[K]V) []V {
	out := make([]V, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
