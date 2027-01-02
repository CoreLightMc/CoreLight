// Package server is the game itself: worlds, players, commands and plugins.
//
// Every world has a goroutine of its own, its loop, so worlds run at the same time on different cores. All that belongs to
// a world - its blocks, items and players - may only be used in its loop. The server has a loop too, for the console,
// logins and the tasks of plugins. World.Do, Player.Do and Server.Do bring code into the right loop.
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

	"corelight/block"
	"corelight/cpus"
	"corelight/item"
	"corelight/network"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// Name and Version of the software.
const (
	Name    = "CoreLight"
	Version = "0.9.1"
)

// Server is a running server.
type Server struct {
	telemetry telemetry
	Path      string // the folder of the server
	Conf      Config
	Log       *slog.Logger

	gameplay gameplayConfig

	loop
	listener     *network.Listener
	started      time.Time
	tick         atomic.Int64
	events       events
	commands     commandMap
	packs        *packs
	lists        lists
	grants       grants
	defaultWorld *World
	nextEntity   atomic.Int64
	stopping     atomic.Bool
	whitelist    atomic.Bool
	pong         atomic.Pointer[string]
	workers      *pool // makes and encodes chunks
	calculations *pool // of plugins
	async        *asyncQueue
	cancelled    atomic.Int64               // tasks that are still in tasks
	due          []*Task                    // for runTasks
	loading      sync.Mutex                 // held while a world is opened
	open         pending                    // the worlds that aren't closed
	moved        stamp                      // when something was written last, for a world or player
	roster       sync.Mutex                 // held while the clients' lists of players are changed
	book         atomic.Pointer[recipeBook] // nil for the game's own recipes
	bookChange   sync.Mutex
	gameMode     atomic.Int32 // for new players, one more than the mode if a command has changed it
	noSaving     atomic.Bool
	maps         sync.Map // number -> *Map, of all worlds
	databases    databases
	complained   sync.Map // places in plugins that a warning was given for
	budget       cpus.Budget
	memory       *memory
	maxWrites    int // how many chunks of a world may wait for the disk
	worldGate    *gate
	recording    atomic.Pointer[recording] // nil unless timings are being taken
	disk         *pool                     // work that waits for files
	files        playerFiles
	journal      journal
	patience     time.Duration          // see defaultPatience
	why          atomic.Pointer[string] // the server stops

	mu          sync.RWMutex // for what follows
	worlds      map[string]*World
	folders     map[string]struct{} // of worlds whose files are open, also those that are being closed
	players     map[string]*Player  // everyone who has logged in, by lower-case name
	online      []*Player           // those who have joined, in that order. It's replaced, never changed.
	tasks       taskHeap
	taskNumber  int64
	plugins     []*Context
	permissions map[string]Default
}

// queueLimits is how much may wait for slow players.
func (s *Server) queueLimits() network.Limits {
	q, all := &s.Conf.Performance.Queues, s.memory.limit
	together := int64(512 << 20)
	if all > 0 {
		together = min(together, all/8)
	}
	together = q.SlowPlayers.of(all, together)
	return network.Limits{Player: int(q.SlowPlayer.of(all, min(64<<20, together/2))), All: int(together)}
}

// Start loads everything in a folder and starts the server. Plugins must be registered before.
func Start(path string, log *slog.Logger) (*Server, error) {
	begin := time.Now()
	log.Info("Starting " + Name + " v" + Version)
	if err := errors.Join(block.Close(), item.Close()); err != nil {
		return nil, fmt.Errorf("custom blocks and items: %w", err)
	}
	conf, err := loadConfig(path)
	if err != nil {
		return nil, err
	}
	log.Info("Bedrock supported: " + network.Protocols(nil).Supported())
	if len(conf.Protocols) > 0 {
		log.Info("Bedrock allowed: " + conf.Protocols.String())
	}
	log.Info("Default Game Mode: " + conf.GameMode.String())
	budget := cpus.Use(int(conf.Performance.CPU))
	s := &Server{budget: budget, worldGate: newGate(budget.CPUs), Path: path, Conf: conf, Log: log, started: begin, worlds: map[string]*World{}, folders: map[string]struct{}{}, players: map[string]*Player{},
		permissions: map[string]Default{}}
	if s.gameplay, err = loadGameplay(path, log); err != nil {
		return nil, err
	}
	for _, n := range conf.notes {
		log.Warn(n)
	}
	workers, queues := &conf.Performance.Workers, &conf.Performance.Queues
	// Auto leaves a quarter for the worlds and the network. The gate sees to it that there aren't too many with few CPUs, whatever
	// the settings say; the second one is ready when the first one ends, or else Go would turn to something else in between.
	s.workers = &pool{s: s, gate: s.worldGate, limit: workers.Chunks.or(max(2, budget.CPUs*3/4))}
	s.calculations = &pool{s: s, gate: s.worldGate, limit: workers.Calculations.or(max(1, budget.CPUs/2))}
	s.disk = &pool{s: s, limit: workers.Files.or(max(2, min(8, budget.CPUs)))}
	s.async = newAsyncQueue(max(1, budget.CPUs/2), max(1, budget.CPUs*3/4), queues.Async.or(defaultAsync))
	s.maxWrites = queues.ChunkWrites.or(defaultWrites)
	log.Info(fmt.Sprintf("CPU budget: %d (%s)", budget.CPUs, budget.Reason))
	log.Info("Workers:", "category", "SYSTEM", "chunks", s.workers.limit, "calculations", s.calculations.limit, "files", s.disk.limit)
	s.memory = newMemory(conf.Performance.Memory, cpus.Available())
	log.Info(fmt.Sprintf("Memory limit: %d MiB (%s)", s.memory.limit>>20, s.memory.reason))
	s.files.init(s)
	if err := s.journal.open(path); err != nil {
		s.Log.Error("the folder of the players can't be used", "err", err)
	}
	s.patience = defaultPatience
	s.loop.main, s.loop.name = true, "server"
	s.loop.init()
	s.whitelist.Store(conf.Whitelist)
	if err = errors.Join(s.lists.load(path), s.grants.load(path)); err != nil {
		return nil, err
	}
	if s.packs, err = loadPacks(filepath.Join(path, "resource_packs")); err != nil {
		return nil, err
	}
	if err = s.addCustomPack(path); err != nil {
		return nil, err
	}
	s.addPacks()
	if n, m := len(block.Customs()), len(item.Customs()); n+m > 0 {
		log.Info("Custom blocks and items", "blocks", n, "items", m)
	}
	if n := len(s.packs.list); n > 0 {
		log.Info("Resource packs loaded", "count", n)
	}
	s.registerCommands()
	for _, name := range append([]string{conf.LevelName}, conf.Worlds...) {
		if _, err := s.LoadWorld(name); errors.Is(err, os.ErrNotExist) && name == conf.LevelName {
			log.Info("Creating world", "category", "WORLD", "name", name, "type", conf.LevelType)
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
	s.defaultWorld = s.World(conf.LevelName)
	for _, w := range s.Worlds() {
		log.Info("Loaded world: "+w.Name(), "category", "WORLD")
	}
	s.updatePong()
	s.loop.id.Store(goroutine()) // until the loop runs
	go s.guard()
	if left, _ := cpus.Free(); left > 0 && s.memory.limit > 0 && left < s.memory.limit/2 {
		log.Warn("much less memory is free than the server may use; if it runs out, the system ends programs", "MB free", left>>20, "limit", s.memory.limit>>20)
	}
	s.enablePlugins()
	s.loop.rest()
	if len(s.Plugins()) == 0 {
		log.Info("No plugins enabled", "category", "PLUGIN")
	}
	var nether *network.NetherNetConfig
	if slices.Contains(conf.Transports, "nethernet") {
		n := &conf.NetherNet
		file := func(f string) string { // files are in the server's folder unless the path is complete
			if f == "" || filepath.IsAbs(f) {
				return f
			}
			return filepath.Join(path, f)
		}
		nether = &network.NetherNetConfig{Addr: fmt.Sprintf("%s:%d", conf.IP, n.Port), KeyFile: file("nethernet.key"), Name: Clean(conf.Motd),
			MinPort: n.minPort, MaxPort: n.maxPort, Addresses: n.Addresses, Certificate: file(n.Certificate), Key: file(n.Key)}
	}
	if conf.XboxAuth {
		network.KeepKeys(filepath.Join(path, "cache", "xbox-keys.json"), log)
	}
	s.listener, err = network.Listen(network.Config{
		RakNet: slices.Contains(conf.Transports, "raknet"), NetherNet: nether,
		Addr: fmt.Sprintf("%s:%d", conf.IP, conf.Port), Auth: conf.XboxAuth, Proxies: conf.Proxies, Encryption: conf.Encryption,
		Compression: s.compression(), Limits: s.queueLimits(), Protocols: conf.Protocols, Pong: func() string { return *s.pong.Load() }, Accept: s.accept, Log: log,
	})
	if err != nil {
		s.shutdown()
		return nil, err
	}
	s.updatePong()
	go func() {
		s.run(s, s.doTick, s.stopping.Load)
		s.shutdown()
	}()
	go s.protect("reading the recipes", func() { s.recipeBook() }) // so that the first player doesn't wait for it
	s.reportStartup()
	go s.sampleUsage()
	return s, nil
}

func (s *Server) compression() network.Compression {
	return network.Compression{Level: s.Conf.CompressionLevel, Threshold: s.Conf.CompressionThreshold}
}

// protect keeps a bug in one part from stopping the server.
func (s *Server) protect(what string, f func()) {
	defer s.rescue(what, "")
	f()
}

// rescue must be deferred itself.
func (s *Server) rescue(what, plugin string) {
	if r := recover(); r != nil {
		if plugin != "" {
			what += " of plugin " + plugin
		}
		s.Log.Error(what+" crashed", "panic", r, "stack", stack())
	}
}

func stack() string {
	b := make([]byte, 8192)
	return string(b[:runtime.Stack(b, false)])
}

func (s *Server) doTick() {
	if s.tick.Add(1)%TicksPerSecond == 0 {
		s.updatePong()
		s.watchMemory()
	}
	s.runTasks()
}

func (s *Server) updatePong() {
	mode := "Survival"
	if s.DefaultGameMode() == Creative {
		mode = "Creative"
	}
	id := int64(1)
	if s.listener != nil {
		id = s.listener.ID()
	}
	clean := strings.NewReplacer(";", "\\;", "\n", " ")
	proto, version := s.Conf.Protocols.Newest()
	p := fmt.Sprintf("MCPE;%s;%d;%s;%d;%d;%d;%s;%s;1;%d;%d;", clean.Replace(s.Conf.Motd), proto, version,
		len(s.onlineNow()), s.Conf.MaxPlayers, id, clean.Replace(s.Conf.SubMotd), mode, s.Conf.Port, s.Conf.Port)
	s.pong.Store(&p)
	if s.listener != nil {
		s.listener.Status(network.Status{Motd: s.Conf.Motd, World: s.Conf.SubMotd, Players: len(s.onlineNow()), Max: s.Conf.MaxPlayers,
			Creative: s.DefaultGameMode() == Creative, Protocol: proto, Version: version})
	}
}

// Stop ends the server after the current work. Wait for Stopped to know when all is saved.
func (s *Server) Stop() {
	why := "the program asked for it"
	if _, file, line, ok := runtime.Caller(1); ok {
		why = fmt.Sprintf("asked for at %s:%d", file, line)
	}
	s.StopBecause(why)
}

// StopBecause is Stop with a reason for the log.
func (s *Server) StopBecause(why string) {
	s.why.CompareAndSwap(nil, &why)
	s.Do(func() { s.stopping.Store(true) })
}

// Stopping tells whether the server is being stopped.
func (s *Server) Stopping() bool { return s.stopping.Load() }

// Stopped is closed when the server has stopped.
func (s *Server) Stopped() <-chan struct{} { return s.ended }

// mostLeaving is how long players get to leave when the server stops, all together.
const mostLeaving = 15 * time.Second

func (s *Server) shutdown() {
	defer close(s.ended)
	s.stopping.Store(true) // whoever comes to a world now has to leave
	text := "Stopping CoreLight"
	if why := s.why.Load(); why != nil {
		text += ": " + *why
	}
	s.Log.Info(text, "category", "SYSTEM")
	s.mu.RLock()
	players := mapValues(s.players)
	s.mu.RUnlock()
	for _, p := range players {
		p.Disconnect("Server closed")
		p.Do(func() { p.leave("Server closed") })
	}
	late := make(chan struct{})
	defer time.AfterFunc(mostLeaving, func() { close(late) }).Stop()
	s.work(s, time.Time{}, false) // the loop may have ended in the middle of it
	s.rest()
	var stuck []string
	for _, p := range players {
		for gone := false; !gone; {
			select {
			case <-p.hasLeft:
				gone = true
				continue
			default:
			}
			select {
			case <-p.hasLeft:
				gone = true
			case <-s.wake: // players who are still loading leave in this loop
				s.work(s, time.Time{}, false)
				s.rest()
			case <-late:
				stuck = append(stuck, p.Name())
				gone = true
			}
		}
	}
	if len(stuck) > 0 {
		s.Log.Error("players couldn't be saved in time", "count", len(stuck), "players", strings.Join(stuck[:min(20, len(stuck))], ", "))
	}
	s.mu.RLock()
	plugins := slices.Clone(s.plugins)
	s.mu.RUnlock()
	for _, c := range slices.Backward(plugins) {
		s.begin(s)
		c.disable()
	}
	s.rest()
	s.finishWork(plugins)
	s.databases.close()
	for _, w := range s.Worlds() {
		w.end()
	}
	// The players' files and the worlds are written at the same time, so a disk that hangs doesn't hold up the end twice.
	saved := make(chan error, 1)
	go func() { saved <- s.files.Finish(s.patience) }()
	// Worlds give up by themselves, after trying to close the database too. This is for one whose loop hangs.
	if !await(s.open.until(0), 2*s.patience+time.Second, s.moved.last) {
		s.Log.Error("not all worlds could be closed", "count", s.open.left())
	}
	if err := <-saved; err != nil {
		s.Log.Error("the data of players couldn't be saved", "err", err)
	}
	s.files.Stop()
	for _, w := range s.Worlds() {
		select {
		case <-w.ended:
			if w.err != nil {
				s.Log.Error("world couldn't be saved", "world", w.Name(), "err", w.err)
			}
		default:
			s.Log.Error("world didn't close, so nobody knows whether it was saved", "world", w.Name())
		}
	}
	s.finish(s)
	s.rest()
	if s.listener != nil {
		time.Sleep(300 * time.Millisecond) // let the last messages reach the players
		s.listener.Close()
	}
	s.Log.Info("CoreLight stopped. Bye!", "category", "SYSTEM")
}

// SaveAll saves all worlds and players, in the background.
func (s *Server) SaveAll() {
	for _, w := range s.Worlds() {
		w.Do(w.saveAll)
	}
}

// Tick is the number of ticks since the start.
func (s *Server) Tick() int64 { return s.tick.Load() }

// TPS is how many ticks per second the slowest world really does, and load how much of its time the busiest one needs (0 to 1).
func (s *Server) TPS() (tps, load float64) {
	tps, load = s.loop.TPS()
	for _, w := range s.Worlds() {
		t, l := w.TPS()
		tps, load = min(tps, t), max(load, l)
	}
	return tps, load
}

// ---- players

// Players returns everyone who has joined.
func (s *Server) Players() []*Player { return slices.Clone(s.onlineNow()) }

// onlineNow is Players without a copy. The list must not be changed.
func (s *Server) onlineNow() []*Player {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.online
}

// addOnline shows a new player in everyone's list. The player's client got the list when loading began, so it's told
// what has changed since.
func (s *Server) addOnline(p *Player) {
	s.roster.Lock()
	defer s.roster.Unlock()
	s.mu.Lock()
	others := s.online
	s.online = append(slices.Clone(others), p)
	s.mu.Unlock()
	s.sendShared(others, p.listEntry())
	var come []*Player
	var gone []*types.PlayerListEntry
	for _, o := range others {
		if !p.listed[o] {
			come = append(come, o)
		}
		delete(p.listed, o)
	}
	for o := range p.listed {
		gone = append(gone, types.PlayerListEntry_CreateRemovalEntry(o.UUID()))
	}
	p.listed = nil
	if gone != nil {
		p.Send(packet.PlayerListPacket_Create(gone))
	}
	for _, o := range come {
		s.sendShared([]*Player{p}, o.listEntry())
	}
}

func (s *Server) removeOnline(p *Player) {
	s.roster.Lock()
	defer s.roster.Unlock()
	s.mu.Lock()
	s.online = slices.DeleteFunc(slices.Clone(s.online), func(o *Player) bool { return o == p })
	left := s.online
	s.mu.Unlock()
	s.send(left, packet.PlayerListPacket_Create([]*types.PlayerListEntry{types.PlayerListEntry_CreateRemovalEntry(p.UUID())}))
}

// Player finds a player by their exact name; upper and lower case don't matter.
func (s *Server) Player(name string) *Player {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if p := s.players[strings.ToLower(name)]; p != nil && p.joined.Load() {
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
	for _, p := range s.onlineNow() {
		if strings.HasPrefix(strings.ToLower(p.Name()), strings.ToLower(prefix)) && (best == nil || len(p.Name()) < len(best.Name())) {
			best = p
		}
	}
	return best
}

// Broadcast sends a message to all players and the console.
func (s *Server) Broadcast(message string) {
	s.Log.Info(Clean(message), "category", "CHAT")
	s.send(s.onlineNow(), packet.TextPacket_Raw(message))
}

// send sends packets to several players, encoding them only once for each version.
func (s *Server) send(to []*Player, packets ...packet.Packet) {
	if len(to) > 0 {
		s.sendShared(to, network.Share(packets...))
	}
}

func (s *Server) sendShared(to []*Player, sh *network.Shared) {
	if hasHandlers[PacketSendEvent](s) {
		for _, p := range to {
			p.Send(sh.Packets()...)
		}
		return
	}
	for _, p := range to {
		p.conn.SendShared(sh)
	}
}

// prepare makes the big lists that clients of a version get when they join. The first time this can take a second, which
// no loop may wait for: everybody in that world would lag.
func (s *Server) prepare(proto int64) {
	block.ForProtocol(int32(proto))
	itemTable(proto)
	blockProperties(proto)
	creativeFor(proto)
	s.recipeBook().forProtocol(proto)
	actorIdentifiers()
	switch {
	case proto >= protocol.PROTOCOL_1_26_50:
		jigsawStructures()
		voxelShapes()
		biomes()
	case proto >= protocol.PROTOCOL_1_21_80:
		biomes()
	default:
		legacyBiomes()
	}
}

// accept lets a player who has signed in into the server and handles their packets. It runs in its own goroutine.
func (s *Server) accept(c *network.Conn) {
	s.protect("preparing a version", func() { s.prepare(c.Protocol()) })
	var p, old *Player
	for {
		if !s.Wait(func() { p, old = s.login(c) }) || p == nil && old == nil {
			<-c.Done()
			return
		}
		if p != nil {
			break
		}
		select { // the same player is still in the game and must be saved first
		case <-old.hasLeft:
		case <-c.Done():
			return
		case <-s.ended:
			return
		}
	}
	p.fetchData()
	leave := func() {
		reason := c.Reason()
		if reason == "" {
			reason = "left"
		}
		p.Do(func() { p.leave(reason) })
	}
	c.WhenEnded(leave)
	waiting := make(chan struct{}, 256) // a player can't fill the loop's queue
	problems := 0
	err := c.Read(func(pk packet.Packet) {
		select {
		case waiting <- struct{}{}:
		case <-p.hasLeft:
			return
		}
		p.Do(func() {
			defer func() { <-waiting }()
			c, at := p.loop().clock, 0
			if c != nil {
				at = c.begin("packets", pk.PacketName())
			}
			p.handle(pk)
			c.end(at)
		})
	}, func(err error) error {
		s.Log.Debug("packet not understood", "player", p.Name(), "err", err)
		if problems++; problems > 50 {
			return errors.New("too many invalid packets")
		}
		return nil
	})
	if c.Reason() == "" {
		s.Log.Debug("connection ended", "player", p.Name(), "err", err)
	}
	leave()
}

// login checks whether the player may come in, and starts with the resource packs. It returns nil if not.
// If the same player is online already, it returns that one, who has to leave first.
func (s *Server) login(c *network.Conn) (p, old *Player) {
	l := c.Login
	log := s.Log.With("player", l.Name)
	refuse := func(message string) (p, old *Player) {
		log.Info("Login refused", "category", "LOGIN", "ip", l.IP, "reason", Clean(message))
		c.Send(disconnectPacket(message))
		c.Close(message)
		return nil, nil
	}
	if s.stopping.Load() {
		return refuse("Server closed")
	}
	if e := Call(s, &PlayerPreLoginEvent{Login: l}); e.Refuse != "" {
		return refuse(e.Refuse)
	}
	if b, ok := s.lists.banned(l.Name); ok {
		return refuse("You are banned" + reasonText(b.Reason))
	}
	if b, ok := s.lists.bannedIP(l.IP); ok {
		return refuse("You are banned" + reasonText(b.Reason))
	}
	op := s.lists.isOp(l.Name)
	if s.whitelist.Load() && !op && !s.lists.whitelisted(l.Name) {
		return refuse("Server is white-listed")
	}
	s.mu.RLock()
	players := mapValues(s.players)
	s.mu.RUnlock()
	if len(players) >= s.Conf.MaxPlayers && !op {
		return refuse("Server is full")
	}
	if s.memory.level.Load() == full && !op {
		return refuse("The server has no memory left for more players. Try again in a minute.")
	}
	for _, old := range players {
		same := old.UUID() == l.UUID
		if !same && !strings.EqualFold(old.Name(), l.Name) {
			continue
		}
		// Only Xbox can tell that it's really the same person. Otherwise anyone could throw others out by their name.
		if !l.Authenticated || !old.login.Authenticated || old.login.XUID != l.XUID {
			return refuse("Someone with this name is already playing")
		}
		old.Disconnect("Logged in from another location")
		old.Do(func() { old.leave("logged in from another location") })
		return nil, old
	}
	p = newPlayer(s, c)
	s.mu.Lock()
	s.players[strings.ToLower(l.Name)] = p
	s.mu.Unlock()
	log.Info("Login accepted", "category", "LOGIN", "ip", l.IP, "version", l.Client.GameVersion, "protocol", c.Protocol())
	c.Send(packet.PlayStatusPacket_Create(packet.PlayStatusPacket_LOGIN_SUCCESS), s.packs.info())
	return p, nil
}

func reasonText(r string) string {
	if r == "" {
		return ""
	}
	return ": " + r
}

func disconnectPacket(message string) packet.Packet {
	return packet.DisconnectPacket_Create(types.DisconnectReason_UNKNOWN, &message, &message)
}

func mapValues[K comparable, V any](m map[K]V) []V {
	out := make([]V, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// DefaultGameMode is how new players play: that of server.properties, or the one set since then.
func (s *Server) DefaultGameMode() GameMode {
	if m := s.gameMode.Load(); m > 0 {
		return GameMode(m - 1)
	}
	return s.Conf.GameMode
}

// SetDefaultGameMode changes how new players play until the server stops.
func (s *Server) SetDefaultGameMode(m GameMode) { s.gameMode.Store(int32(m) + 1) }
