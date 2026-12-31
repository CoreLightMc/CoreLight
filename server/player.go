package server

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/network"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"github.com/google/uuid"
)

// GameMode is how a player plays.
type GameMode int

const (
	Survival GameMode = iota
	Creative
	Adventure
	Spectator
)

func (g GameMode) String() string {
	return [...]string{"Survival", "Creative", "Adventure", "Spectator"}[g]
}

// ParseGameMode understands names, their first letters and numbers.
func ParseGameMode(s string) (GameMode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "0", "s", "survival":
		return Survival, true
	case "1", "c", "creative":
		return Creative, true
	case "2", "a", "adventure":
		return Adventure, true
	case "3", "6", "sp", "v", "view", "spectator":
		return Spectator, true
	}
	return 0, false
}

func (g GameMode) network() types.GameMode {
	switch g {
	case Creative, Spectator: // the client's own spectator mode shows too much, so it's a creative player who can't touch anything
		return types.GameMode_CREATIVE
	case Adventure:
		return types.GameMode_ADVENTURE
	}
	return types.GameMode_SURVIVAL
}

const eyeHeight = 1.62

// Player is someone on the server. Its methods may only be used in the main loop (see Server.Do).
type Player struct {
	s        *Server
	conn     *network.Conn
	login    *network.Login
	id       int64
	loc      Location
	home     atomic.Pointer[World] // nil before the first world
	mail     mailbox
	away     atomic.Bool // between two worlds
	to       *Location   // another world to go to
	now      int64       // ticks in the game
	headYaw  float64
	mode     GameMode
	data     *playerData
	fetch    func() (*playerData, error) // gives what was read from the player's file
	display  atomic.Pointer[string]      // name in chat
	nameTag  string
	scoreTag string
	joinedAt time.Time

	stage    stage
	joined   atomic.Bool
	closed   atomic.Bool
	prepared bool
	left     bool
	hasLeft  chan struct{}
	listed   map[*Player]bool // those the client knew from the start
	arrived  func()           // what to do in the next world
	packWork packDownload

	viewDistance int // in chunks; 0 until the client asked
	askedView    int // what the client wants
	known        map[world.ChunkPos]struct{}
	wanted       []world.ChunkPos // chunks to send, nearest first
	loading      map[world.ChunkPos]struct{}
	center       world.ChunkPos
	arriving     *arrival    // nil if the player is at their place
	travelling   atomic.Bool // whether there is an arrival, for other goroutines
	whenThere    []func()    // what waits for the end of the loading screen
	hurry        bool        // the chunks are to come faster, until all are there
	sentChunks   int

	seen     map[*Player]struct{}
	watchers []*Player // those who have this player in seen
	hidden   map[int64]struct{}
	trail    trail
	frame    []*network.Shared // the movements for the end of the tick
	steps    int               // how many there were lately
	crowded  int               // see stepsApart
	behind   bool              // movements may be missing, because the pace has changed

	onGround, sneaking, sprinting, swimming, gliding, crawling, flying bool
	allowFlight, invisible, immobile, noClip                           bool
	speed, flySpeed                                                    float64
	moved                                                              bool
	awaiting                                                           *Vec3 // where a teleport goes, until the client is there
	lastChat                                                           []time.Time
	breaking                                                           *breaking
	lastClick                                                          click
	signEdit                                                           *world.BlockPos // the sign that the player is writing on
	broke                                                              world.BlockPos  // the last block broken in the creative mode
	brokeAt                                                            int64

	inv, armor, offHand, enderChest *Inventory
	cursor, grid                    *Inventory // what the mouse holds, and the small crafting grid
	held                            int
	view                            *inventoryView
	closing                         atomic.Bool // the client hasn't confirmed yet that a window is closed
	waits                           []seenWait

	health, maxHealth, absorption   float64
	food, foodTicks                 int
	saturation, exhaustion          float64
	level                           int
	enchantSeed                     int32   // decides what enchanting tables offer
	progress                        float64 // to the next level, from 0 to 1
	effects                         map[effect.Type]effect.Effect
	dead                            bool
	deadAt                          int64
	air, fire, hurtTicks, safeTicks int // in ticks
	lastBase, fallen                float64
	windLift                        bool
	windY                           float64
	freezeTicks                     int
	lastDamage                      *PlayerDamageEvent
	motion                          Vec3
	using                           bool // eating or drinking
	usingSince                      int64
	usingItem                       item.Stack
	respawnAt                       *Location
	asleep                          *sleep // nil if the player is awake
	dirtyAttributes, dirtyMetadata  bool

	attachments map[string]bool
	ui          sync.Mutex // for the forms, the sidebar and the boss bar
	bossBar     *BossBar
	views       map[int64]View // how the player sees others, by their ID
	nextOrb     int64          // the tick from which the player can take the next orb
	lastTouched int64          // the last clicked NPC
	touchedAt   int64
	cooldowns   map[string]int64 // until when
	formID      int64
	forms       map[int64]Form
	sidebar     bool
}

type stage int

const (
	stagePacks stage = iota
	stageSpawning
	stagePlaying
)

func newPlayer(s *Server, c *network.Conn) *Player {
	p := &Player{s: s, conn: c, login: c.Login, id: s.nextEntity.Add(1), hasLeft: make(chan struct{}), nameTag: c.Login.Name, speed: 0.1, flySpeed: 0.05,
		known: map[world.ChunkPos]struct{}{}, loading: map[world.ChunkPos]struct{}{}, seen: map[*Player]struct{}{}, hidden: map[int64]struct{}{},
		attachments: map[string]bool{}, forms: map[int64]Form{}, joinedAt: time.Now(),
		health: 20, maxHealth: 20, food: 20, saturation: 20, air: fullAir, effects: map[effect.Type]effect.Effect{}}
	p.trail = trail{owner: p, id: p.id}
	p.SetDisplayName(c.Login.Name)
	p.makeInventories()
	return p
}

// Name is the player's Xbox name.
func (p *Player) Name() string { return p.login.Name }

// UUID identifies the player's account.
func (p *Player) UUID() uuid.UUID { return p.login.UUID }

// XUID is the player's Xbox number, or "" if nobody vouches for it.
func (p *Player) XUID() string { return p.login.XUID }

// IP is the player's address.
func (p *Player) IP() string { return p.login.IP }

// Client is what the game says about itself: version, device, language, ...
func (p *Player) Client() *network.ClientData { return &p.login.Client }

// Protocol is the number of the player's game version.
func (p *Player) Protocol() int64 { return p.conn.Protocol() }

// Ping is the time a message takes to the player and back.
func (p *Player) Ping() time.Duration { return p.conn.Latency() }

// ID is the number of the player's entity.
func (p *Player) ID() int64 { return p.id }

// Online tells whether the player is still in the game.
func (p *Player) Online() bool { return p.joined.Load() && !p.closed.Load() }

// Location is where the player is.
func (p *Player) Location() Location { return p.loc }

// World is the world the player is in.
func (p *Player) World() *World { return p.home.Load() }

// Server is the server the player is on.
func (p *Player) Server() *Server { return p.s }

// Send sends packets as they are. It works for all versions the packet exists in.
func (p *Player) Send(packets ...packet.Packet) {
	if p.closed.Load() {
		return
	}
	if hasHandlers[PacketSendEvent](p.s) {
		packets = slices.DeleteFunc(slices.Clone(packets), func(pk packet.Packet) bool {
			return Call(p.s, &PacketSendEvent{Player: p, Packet: pk}).Cancelled()
		})
	}
	p.conn.Send(packets...)
}

func (p *Player) blockID(id block.ID) int64 {
	return int64(block.ForProtocol(int32(p.Protocol())).Network(id))
}

func (p *Player) sendBlock(pos world.BlockPos, id block.ID) {
	p.Send(packet.UpdateBlockPacket_Create(netPos(pos), p.blockID(id), packet.UpdateBlockPacket_FLAG_NETWORK, packet.UpdateBlockPacket_DATA_LAYER_NORMAL))
}

// ---- coming and going

// fetchData reads the player's file, which takes too long for a loop.
func (p *Player) fetchData() {
	data, err := (*playerData)(nil), errors.New("the file is damaged")
	if p.Simulated() { // and must not get what a real player with this name has
		data = &playerData{tag: &nbt.Compound{}, new: true}
		p.fetch = func() (*playerData, error) { return data, nil }
		return
	}
	p.s.protect("reading a player's file", func() { data, err = p.s.files.load(p.s.Path, p.Name()) })
	p.fetch = func() (*playerData, error) { return data, err }
}

// spawn finds out where the player belongs, and sends them to that world.
func (p *Player) spawn() {
	s := p.s
	if p.data != nil || p.closed.Load() {
		return
	}
	if p.fetch == nil {
		p.fetchData()
	}
	data, err := p.fetch()
	if err != nil {
		s.Log.Error("player data couldn't be loaded", "player", p.Name(), "err", err)
		p.Disconnect("Your player data couldn't be loaded. Please tell the staff.") // joining anyway would overwrite it
		return
	}
	p.data = data
	w := s.World(data.world())
	if w == nil {
		w = s.defaultWorld
	}
	p.goTo(w.SpawnLocation())
}

// enter is called when the player comes to a world for the first time. A plugin may still send them to another one.
func (p *Player) enter() {
	s := p.s
	if !p.prepared {
		p.prepared = true
		p.mode = s.DefaultGameMode()
		if !p.data.new {
			if m, ok := p.data.gameMode(); ok && !s.Conf.ForceGameMode {
				p.mode = m
			}
			if w := p.loc.World; strings.EqualFold(w.folder, p.data.world()) {
				p.setPlace(p.data.location(w))
			}
			p.data.loadItems(p)
			p.data.loadLife(p)
		}
		p.resetFlight()
		if e := Call(s, &PlayerLoginEvent{Player: p}); e.Refuse != "" {
			p.Disconnect(e.Refuse)
			return
		}
	}
	if !p.closed.Load() && p.to == nil {
		p.begin()
	}
}

// begin sends all the client must know before the world shows.
func (p *Player) begin() {
	s := p.s
	p.stage = stageSpawning
	p.packWork = packDownload{}
	w := p.loc.World
	proto := p.Protocol()
	if proto >= protocol.PROTOCOL_1_26_50 {
		p.Send(jigsawStructures(), voxelShapes())
	}
	ls := types.NewLevelSettings()
	ls.Seed = -1
	ls.SpawnSettings = types.NewSpawnSettings(types.SpawnSettings_BIOME_TYPE_DEFAULT, "", types.DimensionIds_OVERWORLD)
	ls.WorldGamemode = s.DefaultGameMode().network()
	ls.Difficulty = int64(w.Difficulty())
	ls.SpawnPosition = netPos(w.Spawn())
	ls.Time = w.time
	ls.HasEduFeaturesEnabled = true // or else some items don't show
	ls.CommandsEnabled = true
	ls.IsTexturePacksRequired = false
	ls.GameRules = map[string]types.GameRule{
		"naturalregeneration": types.NewBoolGameRule(false, false), // the server does this
		"locatorbar":          types.NewBoolGameRule(false, false),
	}
	ls.Experiments = experiments()
	items := itemTable(proto)
	p.Send(packet.StartGamePacket_Create(p.id, p.id, p.mode.network(), offset(p.loc.Pos), p.loc.Pitch, p.loc.Yaw, emptyNBT(), ls, "", s.Conf.Motd, "", false,
		types.NewPlayerMovementSettings(types.ServerAuthMovementMode_SERVER_AUTHORITATIVE_V3, 0, true), 0, 0, "", true, Name+" "+Version, uuid.Nil,
		false, false, false, types.NewNetworkPermissions(true), true, nil, types.NewServerTelemetryData("", "", "", ""), blockProperties(proto), 0, items))
	if proto < protocol.PROTOCOL_1_21_60 { // the list was in StartGame; only custom items are sent here
		items = slices.DeleteFunc(slices.Clone(items), func(e *types.ItemTypeEntry) bool { return !e.ComponentBased })
	}
	p.Send(packet.ItemRegistryPacket_Create(items))
	p.Send(actorIdentifiers())
	if proto >= protocol.PROTOCOL_1_21_80 {
		p.Send(biomes())
	} else {
		p.Send(legacyBiomes())
	}
	p.sendAttributes()
	p.sendCommands()
	p.sendAbilities()
	p.Send(packet.UpdateAdventureSettingsPacket_Create(false, false, false, true, true))
	p.Send(packet.SetActorDataPacket_Create(p.id, p.metadata(), types.NewPropertySyncData(nil, nil), 0))
	p.view.sync()
	p.view.sendHeld()
	p.sendCreative()
	p.Send(trims(proto))
	p.sendRecipes()
	list := []*types.PlayerListEntry{p.listEntry()}
	p.listed = map[*Player]bool{}
	for _, o := range s.onlineNow() {
		p.listed[o] = true
		list = append(list, o.listEntry())
	}
	p.Send(packet.PlayerListPacket_Create(list))
}

func emptyNBT() *types.CacheableNbt { return networkTag(nil) }

// ready is called when enough of the world was sent: the client leaves the loading screen.
func (p *Player) ready() {
	p.Send(packet.PlayStatusPacket_Create(packet.PlayStatusPacket_PLAYER_SPAWN))
}

func (p *Player) join() {
	if p.joined.Load() || p.closed.Load() || p.stage != stageSpawning || p.sentChunks == 0 {
		return
	}
	p.stage = stagePlaying
	p.joined.Store(true)
	p.relist(p.loc.World)
	s := p.s
	s.addOnline(p)
	s.updatePong()
	p.sendTime()
	p.safeTicks = 60
	p.sendPosition(packet.MovePlayerPacket_MODE_RESET)
	for _, e := range p.Effects() {
		p.sendEffect(e, false)
	}
	p.dirtyAttributes, p.dirtyMetadata = true, true
	p.updateSeen()
	for pos := range p.known {
		if c := p.loc.World.chunks[pos]; c != nil {
			p.showEntities(c)
		}
	}
	s.Log.Info(p.Name()+" joined the game", "category", "JOIN", "world", p.loc.World.Name())
	if e := Call(s, &PlayerJoinEvent{Player: p, Message: "§e" + p.DisplayName() + " joined the game"}); e.Message != "" {
		s.send(s.onlineNow(), packet.TextPacket_Raw(e.Message))
	}
}

func (p *Player) listEntry() *types.PlayerListEntry {
	return types.PlayerListEntry_CreateAdditionEntry(p.UUID(), p.id, p.DisplayName(), p.login.Skin, p.XUID(), "", "", p.Client().DeviceOS, false, false, false,
		&types.Color{R: 255, G: 255, B: 255, A: 255})
}

// leave removes the player from the game. The connection has ended or is about to.
func (p *Player) leave(reason string) {
	if p.left {
		return
	}
	p.left = true
	s := p.s
	defer func() { // whatever happens before, the player must be able to come back
		s.mu.Lock()
		if s.players[strings.ToLower(p.Name())] == p { // only now, or the player could come back before they are saved
			delete(s.players, strings.ToLower(p.Name()))
		}
		s.mu.Unlock()
		p.mail.mu.Lock()
		p.mail.shut = true
		p.mail.mu.Unlock()
		close(p.hasLeft)
	}()
	p.stay()
	if p.joined.Load() {
		p.s.protect("goodbye", func() { p.view.forgetBox(); p.emptyHands() })
	}
	p.closed.Store(true)
	if w := p.home.Load(); w != nil {
		for pos := range p.known {
			if c := w.chunks[pos]; c != nil {
				delete(c.viewers, p)
				c.relist()
			}
		}
		clear(p.known)
		p.vanish()
	}
	p.unseeAll()
	if p.joined.Load() {
		s.removeOnline(p)
		s.protect("goodbye", func() {
			e := Call(s, &PlayerQuitEvent{Player: p, Message: "§e" + p.DisplayName() + " left the game", Reason: reason})
			if e.Message != "" {
				s.send(s.onlineNow(), packet.TextPacket_Raw(e.Message))
			}
		})
		s.protect("saving a player", p.save)
		p.joined.Store(false)
		s.Log.Info(p.Name()+" left the game", "category", "LEAVE", "reason", Clean(reason))
	} else {
		s.Log.Info("Disconnected before joining", "category", "NETWORK", "player", p.Name(), "reason", Clean(reason))
	}
}

// vanish takes the player out of the list of the world, and out of the sight of the others.
func (p *Player) vanish() {
	p.wake(false)
	w := p.home.Load()
	w.players = slices.DeleteFunc(w.players, func(o *Player) bool { return o == p })
	w.places, p.trail.col, p.frame = nil, nil, nil
	for _, o := range p.Viewers() {
		o.unsee(p)
		o.Send(packet.RemoveActorPacket_Create(p.id))
	}
}

// disappear removes everything of the old world when the player goes to another one.
func (p *Player) disappear() {
	p.stopBreaking()
	p.stopUsing()
	p.signEdit = nil
	if p.view.windowOpen || p.view.box != nil || p.view.menu != nil || p.view.waiting != nil {
		p.view.close()
	}
	for pos := range p.known {
		p.forget(pos)
	}
	clear(p.loading)
	p.wanted = nil
	for o := range p.seen {
		p.Send(packet.RemoveActorPacket_Create(o.id))
	}
	p.unseeAll()
	p.vanish()
}

// Kick throws the player out with a message, unless a plugin prevents it.
func (p *Player) Kick(reason string) bool {
	e := emit(p, &PlayerKickEvent{Player: p, Reason: reason})
	if e.Cancelled() {
		return false
	}
	p.Disconnect(e.Reason)
	return true
}

// Disconnect closes the connection and shows a message.
func (p *Player) Disconnect(message string) {
	p.Send(disconnectPacket(message))
	p.conn.Close(message)
}

// Transfer sends the player to another server.
func (p *Player) Transfer(address string, port int) {
	p.Send(packet.TransferPacket_Create(address, int64(port), false, nil, nil))
}

func (p *Player) save() {
	if p.data == nil || !p.s.Conf.SavePlayerData || p.Simulated() {
		return
	}
	p.data.set(p)
	p.s.files.write(p.data.path, p.data.encode())
}

// ---- the world around the player

func (p *Player) tick() {
	if p.closed.Load() || p.stage == stagePacks || p.viewDistance == 0 {
		return
	}
	c := p.loc.World.clock
	at := c.begin("chunks", "sending")
	p.sendChunks()
	c.end(at)
	p.checkArrival()
	if p.joined.Load() {
		if p.live(); p.closed.Load() {
			return
		}
	}
	if p.moved {
		p.moved = false
		p.broadcastMove(false)
	}
	p.view.watchBox()
	p.checkWaits()
	p.view.flush()
	p.tickBreaking()
}

func (p *Player) setViewDistance(chunks int) {
	p.askedView, p.viewDistance = chunks, p.sight(chunks)
	p.Send(packet.ChunkRadiusUpdatedPacket_Create(int64(p.viewDistance)))
	p.orderChunks()
}

// orderChunks works out which chunks the player needs now and drops those that are too far away.
func (p *Player) orderChunks() {
	if at := p.loc.Block().Chunk(); at != p.center {
		p.center, p.behind = at, true
	}
	need := map[world.ChunkPos]struct{}{}
	p.wanted = p.wanted[:0]
	for _, o := range chunkOffsets(p.viewDistance) {
		pos := world.ChunkPos{X: p.center.X + o.X, Z: p.center.Z + o.Z}
		need[pos] = struct{}{}
		_, known := p.known[pos]
		_, loading := p.loading[pos]
		if !known && !loading {
			p.wanted = append(p.wanted, pos)
		}
	}
	for pos := range p.known {
		if _, ok := need[pos]; !ok {
			p.forget(pos)
		}
	}
	if p.arriving.open() {
		p.Send(packet.NetworkChunkPublisherUpdatePacket_Create(netPos(p.loc.Block()), int64(p.viewDistance)*16, nil))
	}
}

func (p *Player) forget(pos world.ChunkPos) {
	delete(p.known, pos)
	if c := p.loc.World.chunks[pos]; c != nil {
		if p.joined.Load() {
			p.hideEntities(c)
		}
		delete(c.viewers, p)
		c.relist()
	}
}

func (p *Player) sendChunks() {
	if !p.arriving.open() {
		return
	}
	limit := p.s.Conf.ChunksPerTick
	p.hurry = p.hurry && len(p.wanted) > 0
	if !p.joined.Load() || p.hurry {
		limit *= 4 // nobody likes loading screens
	}
	for n := 0; n < limit && len(p.wanted) > 0 && len(p.loading) < 4*p.s.Conf.ChunksPerTick; n++ {
		pos := p.wanted[0]
		p.wanted = p.wanted[1:]
		p.loading[pos] = struct{}{}
		w := p.loc.World
		w.withColumn(pos, func(c *column) { p.encodeAndSend(w, pos, c) })
	}
}

// wants tells whether a chunk that was being prepared is still of use.
func (p *Player) wants(w *World, pos world.ChunkPos) bool {
	if !p.in(w) { // first, because the player's other fields belong to another loop then
		return false
	}
	_, loading := p.loading[pos]
	return !p.closed.Load() && p.loc.World == w && loading
}

// chunkWait are the players who wait for a chunk to be encoded for their version.
type chunkWait struct {
	players []*Player
	tries   int
}

func (p *Player) encodeAndSend(w *World, pos world.ChunkPos, c *column) {
	if !p.wants(w, pos) {
		return
	}
	c.idle = w.now
	proto := p.Protocol()
	if e, ok := c.encoded[proto]; ok && e.version == c.Version {
		p.sendChunk(w, pos, c, e.batch)
		return
	}
	if ps := c.encoding[proto]; ps != nil {
		ps.players = append(ps.players, p)
		return
	}
	ps := &chunkWait{players: []*Player{p}}
	c.encoding[proto] = ps
	w.encode(pos, c, proto, ps)
}

// encode has a chunk encoded, once for all who need it.
func (w *World) encode(pos world.ChunkPos, c *column, proto int64, ps *chunkWait) {
	snapshot, comp := c.Clone(), w.s.compression()
	work := func() (b []byte) {
		err := errors.New("encoding it failed")
		w.s.timed("chunks", "encoding", func() {
			w.s.protect("encoding a chunk", func() { b, err = encodeChunk(pos, snapshot, proto, comp) })
		})
		if err != nil {
			w.s.Log.Error("chunk couldn't be sent", "world", w.folder, "x", pos.X, "z", pos.Z, "err", err)
		}
		return b
	}
	done := func(b []byte) {
		at := w.clock.begin("chunks", "sending")
		defer w.clock.end(at)
		c.encoded[proto] = encodedChunk{snapshot.Version, b}
		if ps.players = slices.DeleteFunc(ps.players, func(p *Player) bool { return !p.wants(w, pos) }); len(ps.players) > 0 && c.Version != snapshot.Version { // changed meanwhile
			ps.tries++
			w.encode(pos, c, proto, ps)
			return
		}
		delete(c.encoding, proto)
		for _, p := range ps.players {
			if p.wants(w, pos) { // one may be there twice
				w.s.protect("sending a chunk", func() { p.sendChunk(w, pos, c, b) })
			}
		}
	}
	if ps.tries >= 3 { // it changes all the time, and nobody would ever get it
		done(work())
		return
	}
	w.s.workers.add(soon, func() {
		b := work()
		w.Do(func() { done(b) })
	})
}

func (p *Player) sendChunk(w *World, pos world.ChunkPos, c *column, b []byte) {
	delete(p.loading, pos)
	if dx, dz := pos.X-p.center.X, pos.Z-p.center.Z; dx*dx+dz*dz >= int32(p.viewDistance*p.viewDistance) {
		return // the player went away
	}
	p.conn.SendBatch(b, nil)
	p.known[pos] = struct{}{}
	if p.arriving != nil {
		delete(p.arriving.need, pos)
	}
	c.viewers[p] = struct{}{}
	c.relist()
	p.sentChunks++
	if !p.joined.Load() {
		if p.sentChunks == min(48, len(chunkOffsets(p.viewDistance))) {
			p.ready()
		}
		return
	}
	p.showEntities(c)
	for _, o := range w.players {
		if o.loc.Block().Chunk() == pos {
			p.updateOne(o)
		}
	}
}

// updateSeen works out whom the player sees and who sees the player.
func (p *Player) updateSeen() {
	for _, o := range p.loc.World.players {
		p.updateOne(o)
		o.updateOne(p)
	}
}

func (p *Player) updateOne(o *Player) {
	if p == o || !p.joined.Load() {
		return
	}
	_, hidden := p.hidden[o.id]
	_, chunk := p.known[o.loc.Block().Chunk()]
	should := o.Online() && !o.gone() && !hidden && chunk && o.loc.World == p.loc.World && (o.mode != Spectator || p.mode == Spectator)
	_, sees := p.seen[o]
	switch {
	case should && !sees:
		p.see(o)
		p.Send(o.addPacket(p.Protocol()), o.offHandPacket(p.Protocol()), o.armorPacket(p.Protocol()))
		if v, ok := p.views[o.id]; ok {
			p.Send(o.tagPacket(v))
		}
	case !should && sees:
		p.unsee(o)
		p.Send(packet.RemoveActorPacket_Create(o.id))
	}
}

func (p *Player) addPacket(proto int64) packet.Packet {
	return packet.AddPlayerPacket_Create(p.UUID(), p.Name(), p.id, "", p.loc.Pos, nil, p.loc.Pitch, p.loc.Yaw, p.headYaw,
		looseItem(proto, p.HeldItem()), p.mode.network(), p.metadata(), types.NewPropertySyncData(nil, nil), p.abilities(), nil, nil, "", p.Client().DeviceOS)
}

// Viewers returns the players who see this one.
func (p *Player) Viewers() []*Player {
	p.mine()
	return slices.Clone(p.watchers)
}

// HidePlayer makes another player invisible for this one, and ShowPlayer undoes it. The other one may be in another world.
func (p *Player) HidePlayer(o *Player) { p.hidden[o.id] = struct{}{}; p.updateHidden(o) }

// ShowPlayer undoes HidePlayer.
func (p *Player) ShowPlayer(o *Player) { delete(p.hidden, o.id); p.updateHidden(o) }

func (p *Player) updateHidden(o *Player) {
	if w := p.home.Load(); w != nil && o.in(w) {
		p.updateOne(o)
	}
}

// CanSee tells whether another player isn't hidden from this one.
func (p *Player) CanSee(o *Player) bool { _, h := p.hidden[o.id]; return !h }

// ---- movement

// offset is the position as the client counts it: at the eyes.
func offset(v Vec3) Vec3 { return Vec3{X: v.X, Y: v.Y + eyeHeight, Z: v.Z} }

// shownPos is the position that others get. They count it at the eyes, and in a bed those are low.
func (p *Player) shownPos() Vec3 {
	if p.asleep != nil {
		return Vec3{X: p.loc.Pos.X, Y: p.loc.Pos.Y + 0.2, Z: p.loc.Pos.Z}
	}
	return offset(p.loc.Pos)
}

// relocate changes where the player is, without telling anyone.
func (p *Player) relocate(to Vec3) {
	old := p.loc.Block().Chunk()
	p.setPlace(Location{World: p.loc.World, Pos: to, Yaw: p.loc.Yaw, Pitch: p.loc.Pitch})
	p.moved, p.fallen, p.trail.col = false, 0, nil
	if p.loc.Block().Chunk() != old && p.viewDistance > 0 {
		p.orderChunks()
		if p.joined.Load() {
			p.updateSeen()
		}
	}
}

func (p *Player) sendPosition(mode int64) {
	l := p.loc
	to := l.Pos
	p.awaiting = &to
	p.Send(packet.MovePlayerPacket_Simple(p.id, offset(l.Pos), l.Pitch, l.Yaw, p.headYaw, mode, p.onGround, 0, 0))
}

func (p *Player) broadcastMove(teleport bool) {
	var flags int64
	if p.onGround {
		flags |= packet.MoveActorAbsolutePacket_FLAG_GROUND
	}
	if teleport {
		flags |= packet.MoveActorAbsolutePacket_FLAG_TELEPORT
	}
	pk := packet.MoveActorAbsolutePacket_Create(p.id, p.shownPos(), p.loc.Pitch, p.loc.Yaw, p.headYaw, flags)
	w := p.loc.World
	t := &p.trail
	t.at = w.now
	c := w.chunks[p.loc.Block().Chunk()]
	if teleport || c == nil || p.mode == Spectator || p.gone() || p.s.oneByOne() { // at once, or not to everyone
		t.col = nil
		p.s.send(p.watchers, pk)
		return
	}
	t.place = pk
	w.leaveTrail(t, c)
}

// Teleport moves the player. It returns false if a plugin prevented it. To another world the player only goes when the
// current event, command or other work is done; what must happen there can be passed to TeleportThen.
func (p *Player) Teleport(to Location) bool { return p.teleport(to, false) }

// TeleportThen is Teleport that calls f when the player is there. In another world, f runs in that world's loop.
func (p *Player) TeleportThen(to Location, f func()) bool {
	if !p.teleport(to, false) {
		return false
	}
	if p.to != nil {
		p.arrived = f
	} else {
		f()
	}
	return true
}

// put sets where the player is before the game has begun for them.
func (p *Player) put(to Location) {
	if to.World != p.home.Load() {
		p.goTo(to)
		return
	}
	to = p.landing(to)
	p.setPlace(to)
	p.headYaw = to.Yaw
}

func (p *Player) teleport(to Location, force bool) bool {
	p.mine()
	if to.World == nil {
		to.World = p.loc.World
	}
	if to.World.closed.Load() || !finite(to.Pos.X, to.Pos.Y, to.Pos.Z, to.Yaw, to.Pitch) {
		return false
	}
	e := emit(p, &PlayerTeleportEvent{Player: p, From: p.loc, To: to})
	if e.Cancelled() && !force {
		return false
	}
	if !force {
		if to = e.To; to.World == nil {
			to.World = p.loc.World
		}
	}
	p.windLift = false
	p.arrived = nil
	if to.World != p.home.Load() {
		p.goTo(to)
		return true
	}
	p.stay()
	p.WakeUp()
	to = p.landing(to)
	p.setPlace(to)
	p.headYaw = to.Yaw
	p.moved, p.fallen = false, 0
	if p.stage == stagePacks || p.viewDistance == 0 {
		return true
	}
	if p.arriving != nil { // the client gets its place at the end
		if p.orderChunks(); p.arriving.open() {
			p.needNearest()
		}
		return true
	}
	p.sendPosition(packet.MovePlayerPacket_MODE_TELEPORT)
	p.orderChunks()
	if p.joined.Load() {
		p.updateSeen()
		p.broadcastMove(true)
	}
	return true
}

func (p *Player) sendTime() { p.Send(packet.SetTimePacket_Create(p.loc.World.time)) }

func finite(vs ...float64) bool {
	for _, v := range vs {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 3e7 {
			return false
		}
	}
	return true
}

func round4(v float64) float64 { return math.Round(v*1e4) / 1e4 }

func (p *Player) move(pos Vec3, yaw, pitch, headYaw float64) {
	if p.arriving != nil {
		return // the client is still behind the loading screen
	}
	if p.asleep != nil {
		return // the client counts the position in a bed differently, and who sleeps doesn't walk
	}
	pos = Vec3{X: round4(pos.X), Y: round4(pos.Y - eyeHeight), Z: round4(pos.Z)}
	if p.awaiting != nil {
		if dist2(pos, *p.awaiting) > 1 {
			return // sent before the client knew about the teleport
		}
		p.awaiting = nil
	}
	yaw = math.Mod(yaw, 360)
	if yaw < 0 {
		yaw += 360
	}
	to := Location{World: p.loc.World, Pos: pos, Yaw: yaw, Pitch: math.Mod(pitch, 360)}
	if to == p.loc && headYaw == p.headYaw {
		p.fall(pos, pos)
		return
	}
	d := dist2(to.Pos, p.loc.Pos)
	if d > 100 || p.immobile && d > 1e-4 { // 10 blocks at once is a cheat or a mistake
		p.sendPosition(packet.MovePlayerPacket_MODE_RESET)
		return
	}
	if hasHandlers[PlayerMoveEvent](p.s) {
		e := emit(p, &PlayerMoveEvent{Player: p, From: p.loc, To: to})
		if p.closed.Load() || p.to != nil || p.loc != e.From {
			return // a plugin moved the player
		}
		if e.Cancelled() {
			p.sendPosition(packet.MovePlayerPacket_MODE_RESET)
			return
		}
		if e.To != to {
			p.teleport(e.To, false)
			return
		}
	}
	before := p.loc
	if p.fall(before.Pos, to.Pos); p.dead || p.closed.Load() || p.to != nil || p.loc != before {
		return // the player died of the fall, or a plugin did something
	}
	if d := math.Hypot(to.Pos.X-before.Pos.X, to.Pos.Z-before.Pos.Z); d > 0 && p.sprinting {
		p.exhaust(0.01*d, ExhaustSprinting)
	}
	old := before.Block().Chunk()
	p.setPlace(to)
	p.headYaw, p.moved = headYaw, true
	if now := to.Block().Chunk(); now != old {
		p.orderChunks()
		p.updateSeen()
	}
}

func dist2(a, b Vec3) float64 {
	x, y, z := a.X-b.X, a.Y-b.Y, a.Z-b.Z
	return x*x + y*y + z*z
}

// Distance is the distance between two points.
func Distance(a, b Vec3) float64 { return math.Sqrt(dist2(a, b)) }

// ---- state

// GameMode is how the player plays.
func (p *Player) GameMode() GameMode { return p.mode }

// SetGameMode changes how the player plays. It returns false if a plugin prevented it.
func (p *Player) SetGameMode(m GameMode) bool {
	if m == p.mode {
		return true
	}
	if emit(p, &PlayerGameModeChangeEvent{Player: p, Mode: m}).Cancelled() {
		return false
	}
	p.mode = m
	p.resetFlight()
	p.Send(packet.SetPlayerGameTypePacket_Create(m.network()))
	p.sendAbilities()
	p.updateSeen()
	p.s.send(p.Viewers(), packet.UpdatePlayerGameTypePacket_Create(m.network(), p.id, 0))
	return true
}

func (p *Player) resetFlight() {
	p.allowFlight = p.mode == Creative || p.mode == Spectator
	p.noClip = p.mode == Spectator
	p.flying = p.mode == Spectator || p.flying && p.allowFlight
}

// AllowFlight tells whether the player can fly.
func (p *Player) AllowFlight() bool { return p.allowFlight }

// SetAllowFlight lets the player fly, or not.
func (p *Player) SetAllowFlight(on bool) {
	p.allowFlight = on
	p.flying = p.flying && on
	p.sendAbilities()
}

// Flying tells whether the player flies now.
func (p *Player) Flying() bool { return p.flying }

// SetFlying makes the player start or stop flying.
func (p *Player) SetFlying(on bool) { p.flying = on; p.sendAbilities() }

// Sneaking tells whether the player sneaks.
func (p *Player) Sneaking() bool { return p.sneaking }

// Sprinting tells whether the player runs.
func (p *Player) Sprinting() bool { return p.sprinting }

// OnGround tells whether the player stands on something, as far as the client says.
func (p *Player) OnGround() bool { return p.onGround }

// SetSpeed changes how fast the player walks. The normal speed is 0.1.
func (p *Player) SetSpeed(v float64) { p.speed = v; p.sendAttributes() }

// SetImmobile stops the player from walking, or allows it again.
func (p *Player) SetImmobile(on bool) { p.immobile = on; p.sendMetadata() }

// SetInvisible hides the player's body for everyone.
func (p *Player) SetInvisible(on bool) { p.invisible = on; p.sendMetadata() }

// DisplayName is the player's name in chat.
func (p *Player) DisplayName() string { return *p.display.Load() }

// SetDisplayName changes the player's name in chat.
func (p *Player) SetDisplayName(n string) { p.display.Store(&n) }

// NameTag is the text above the player's head.
func (p *Player) NameTag() string { return p.nameTag }

// SetNameTag changes the text above the player's head.
func (p *Player) SetNameTag(n string) { p.nameTag = n; p.sendMetadata() }

// SetScoreTag changes the second line above the player's head.
func (p *Player) SetScoreTag(n string) { p.scoreTag = n; p.sendMetadata() }

func (p *Player) metadata() map[int64]types.MetadataProperty {
	var flags [3]int64
	set := func(flag int64, on bool) {
		if on {
			flags[flag/64] |= 1 << (flag % 64)
		}
	}
	set(types.EntityMetadataFlags_AFFECTED_BY_GRAVITY, true)
	set(types.EntityMetadataFlags_CAN_CLIMB, true)
	set(types.EntityMetadataFlags_CAN_SHOW_NAMETAG, !p.has(effect.Invisibility))
	set(types.EntityMetadataFlags_BREATHING, p.air >= fullAir || !p.underwater())
	set(types.EntityMetadataFlags_ONFIRE, p.fire > 0)
	set(types.EntityMetadataFlags_ACTION, p.using)
	set(types.EntityMetadataFlags_HAS_COLLISION, !p.noClip)
	set(types.EntityMetadataFlags_NO_AI, p.immobile)
	set(types.EntityMetadataFlags_INVISIBLE, p.invisible || p.has(effect.Invisibility))
	set(types.EntityMetadataFlags_SNEAKING, p.sneaking && p.asleep == nil)
	set(types.EntityMetadataFlags_SLEEPING, p.asleep != nil)
	set(types.EntityMetadataFlags_SPRINTING, p.sprinting)
	set(types.EntityMetadataFlags_SWIMMING, p.swimming)
	set(types.EntityMetadataFlags_GLIDING, p.gliding)
	set(types.EntityMetadataFlags_CRAWLING, p.crawling)
	color, ambient, visible := p.bubbles()
	asByte := func(b bool) int64 {
		if b {
			return 1
		}
		return 0
	}
	data := map[int64]types.MetadataProperty{
		types.EntityMetadataProperties_FLAGS:               types.NewLongMetadataProperty(flags[0]),
		types.EntityMetadataProperties_FLAGS2:              types.NewLongMetadataProperty(flags[1]),
		types.EntityMetadataProperties_ALWAYS_SHOW_NAMETAG: types.NewByteMetadataProperty(asByte(!p.has(effect.Invisibility))),
		types.EntityMetadataProperties_BOUNDING_BOX_HEIGHT: types.NewFloatMetadataProperty(p.height()),
		types.EntityMetadataProperties_BOUNDING_BOX_WIDTH:  types.NewFloatMetadataProperty(0.6),
		types.EntityMetadataProperties_SCALE:               types.NewFloatMetadataProperty(1),
		types.EntityMetadataProperties_LEAD_HOLDER_EID:     types.NewLongMetadataProperty(-1),
		types.EntityMetadataProperties_OWNER_EID:           types.NewLongMetadataProperty(-1),
		types.EntityMetadataProperties_TARGET_EID:          types.NewLongMetadataProperty(0),
		types.EntityMetadataProperties_NAMETAG:             types.NewStringMetadataProperty(p.nameTag),
		types.EntityMetadataProperties_SCORE_TAG:           types.NewStringMetadataProperty(p.scoreTag),
		types.EntityMetadataProperties_COLOR:               types.NewByteMetadataProperty(0),
		types.EntityMetadataProperties_AIR:                 types.NewShortMetadataProperty(int64(max(0, p.air))),
		types.EntityMetadataProperties_MAX_AIR:             types.NewShortMetadataProperty(fullAir),
		types.EntityMetadataProperties_POTION_AMBIENT:      types.NewByteMetadataProperty(asByte(ambient)),
		types.EntityMetadataProperties_POTION_COLOR:        types.NewIntMetadataProperty(int64(color)),
		types.EntityMetadataProperties_VISIBLE_MOB_EFFECTS: types.NewLongMetadataProperty(visible),
		types.EntityMetadataProperties_PLAYER_FLAGS:        types.NewByteMetadataProperty(0),
		types.EntityMetadataProperties_PLAYER_HAS_DIED:     types.NewByteMetadataProperty(0),
	}
	if p.asleep != nil {
		data[types.EntityMetadataProperties_PLAYER_FLAGS] = types.NewByteMetadataProperty(1 << types.PlayerMetadataFlags_SLEEP)
		data[types.EntityMetadataProperties_BOUNDING_BOX_WIDTH] = types.NewFloatMetadataProperty(0.2)
		// Only for those who sleep: a client that gets up goes to this place, wherever it is.
		data[types.EntityMetadataProperties_PLAYER_BED_POSITION] = types.NewBlockPosMetadataProperty(netPos(p.asleep.at))
	}
	return data
}

func (p *Player) sendMetadata() {
	if p.stage != stagePlaying {
		return
	}
	p.dirtyMetadata = false
	to := p.Viewers()
	p.s.send(append(to, p), packet.SetActorDataPacket_Create(p.id, p.metadata(), types.NewPropertySyncData(nil, nil), 0))
	p.sendViews(to)
}

func (p *Player) sendAttributes() {
	attr := func(id string, max, def, v float64) *types.UpdateAttribute {
		return types.NewUpdateAttribute("minecraft:"+id, 0, max, v, 0, max, def, nil)
	}
	p.dirtyAttributes = false
	p.Send(packet.UpdateAttributesPacket_Create(p.id, []*types.UpdateAttribute{
		attr("health", p.maxHealth, 20, math.Ceil(p.health)), attr("absorption", math.MaxFloat32, 0, p.absorption), attr("knockback_resistance", 1, 0, 0),
		attr("movement", math.MaxFloat32, 0.1, p.walkSpeed()), attr("player.hunger", 20, 20, float64(p.food)), attr("player.saturation", 20, 20, p.saturation),
		attr("player.exhaustion", 5, 0, p.exhaustion), attr("player.level", maxLevel, 0, float64(p.level)), attr("player.experience", 1, 0, p.progress),
	}, 0))
}

func (p *Player) abilities() *types.AbilitiesData {
	op, active := p.IsOp(), p.mode != Spectator
	fly, vertical, walk := p.flySpeed, 1.0, 0.1
	layers := map[int64]*types.AbilitiesLayer{0: types.NewAbilitiesLayer(types.AbilitiesLayer_LAYER_BASE, map[int64]bool{
		// The client needs all of these.
		types.AbilitiesLayer_ABILITY_ALLOW_FLIGHT:       p.allowFlight,
		types.AbilitiesLayer_ABILITY_FLYING:             p.flying,
		types.AbilitiesLayer_ABILITY_NO_CLIP:            p.noClip,
		types.AbilitiesLayer_ABILITY_OPERATOR:           op,
		types.AbilitiesLayer_ABILITY_TELEPORT:           op,
		types.AbilitiesLayer_ABILITY_INVULNERABLE:       p.mode == Creative || p.mode == Spectator,
		types.AbilitiesLayer_ABILITY_MUTED:              false,
		types.AbilitiesLayer_ABILITY_WORLD_BUILDER:      false,
		types.AbilitiesLayer_ABILITY_INFINITE_RESOURCES: p.mode == Creative || p.mode == Spectator,
		types.AbilitiesLayer_ABILITY_LIGHTNING:          false,
		types.AbilitiesLayer_ABILITY_BUILD:              active,
		types.AbilitiesLayer_ABILITY_MINE:               active,
		types.AbilitiesLayer_ABILITY_DOORS_AND_SWITCHES: active,
		types.AbilitiesLayer_ABILITY_OPEN_CONTAINERS:    active,
		types.AbilitiesLayer_ABILITY_ATTACK_PLAYERS:     active,
		types.AbilitiesLayer_ABILITY_ATTACK_MOBS:        active,
		types.AbilitiesLayer_ABILITY_PRIVILEGED_BUILDER: false,
	}, &fly, &vertical, &walk)}
	if p.noClip {
		// Without this the client falls when it's inside of a block.
		layers[1] = types.NewAbilitiesLayer(types.AbilitiesLayer_LAYER_SPECTATOR, map[int64]bool{types.AbilitiesLayer_ABILITY_FLYING: true}, nil, nil, nil)
	}
	command, rank := types.CommandPermissions_NORMAL, types.PlayerPermissions_MEMBER
	if op {
		command, rank = types.CommandPermissions_OPERATOR, types.PlayerPermissions_OPERATOR
	}
	return types.NewAbilitiesData(command, rank, p.id, layers)
}

func (p *Player) sendAbilities() {
	if p.stage != stagePacks {
		p.Send(packet.UpdateAbilitiesPacket_Create(p.abilities()))
	}
}

// ---- messages

// SendMessage writes a line in the player's chat.
func (p *Player) SendMessage(m string) { p.Send(packet.TextPacket_Raw(m)) }

// Messagef is SendMessage with a format like fmt.Printf.
func (p *Player) Messagef(format string, a ...any) { p.SendMessage(fmt.Sprintf(format, a...)) }

// SendTip shows a text above the hotbar for a moment.
func (p *Player) SendTip(m string) { p.Send(packet.TextPacket_Tip(m)) }

// SendPopup is a tip with a different place and look.
func (p *Player) SendPopup(m string) { p.Send(packet.TextPacket_Popup(m)) }

// SendActionBar shows a text above the hotbar.
func (p *Player) SendActionBar(m string) { p.Send(packet.SetTitlePacket_ActionBarMessage(m)) }

// SendTitle shows a big text. Times are in ticks; with all three 0 the usual times are used.
func (p *Player) SendTitle(title, subtitle string, fadeIn, stay, fadeOut int) {
	p.onceThere(func() { p.sendTitle(title, subtitle, fadeIn, stay, fadeOut) })
}

func (p *Player) sendTitle(title, subtitle string, fadeIn, stay, fadeOut int) {
	if fadeIn+stay+fadeOut > 0 {
		p.Send(packet.SetTitlePacket_SetAnimationTimes(int64(fadeIn), int64(stay), int64(fadeOut)))
	} else {
		p.Send(packet.SetTitlePacket_ResetTitleOptions())
	}
	if subtitle != "" {
		p.Send(packet.SetTitlePacket_Subtitle(subtitle))
	}
	p.Send(packet.SetTitlePacket_Title(title))
}

// SendToast shows a notification at the top of the screen.
func (p *Player) SendToast(title, body string) {
	p.onceThere(func() { p.Send(packet.ToastRequestPacket_Create(title, body)) })
}

// PlaySound plays a sound of the game or a resource pack for the player, where they stand.
func (p *Player) PlaySound(name string, volume, pitch float64) {
	v := p.loc.Pos
	p.Send(packet.PlaySoundPacket_Create(name, v.X, v.Y, v.Z, volume, pitch, 0, false, nil, nil, nil, nil))
}

const sidebarName = "sidebar"

// SetSidebar shows a scoreboard at the side. No lines remove it.
func (p *Player) SetSidebar(title string, lines ...string) {
	p.ui.Lock()
	shown := p.sidebar
	p.sidebar = len(lines) > 0
	p.ui.Unlock()
	if shown {
		p.Send(packet.RemoveObjectivePacket_Create(sidebarName))
	}
	if len(lines) == 0 {
		return
	}
	p.Send(packet.SetDisplayObjectivePacket_Create(packet.SetDisplayObjectivePacket_DISPLAY_SLOT_SIDEBAR, sidebarName, title, "dummy",
		packet.SetDisplayObjectivePacket_SORT_ORDER_ASCENDING))
	var entries []*types.ScorePacketEntry
	name := sidebarName
	for i, l := range lines {
		// The client shows equal lines only once.
		for slices.Contains(lines[:i], l) {
			l += "§r"
		}
		entries = append(entries, sidebarLine(name, i, l))
	}
	p.Send(packet.SetScorePacket_Create(entries))
}

func sidebarLine(objective string, i int, text string) *types.ScorePacketEntry {
	e := types.NewScorePacketEntry()
	e.ScoreboardId, e.ObjectiveName, e.Score = int64(i+1), &objective, int64(i)
	e.Action, e.CustomName = types.ScorePacketEntryAction_CHANGE_FAKE_PLAYER, &text
	return e
}
