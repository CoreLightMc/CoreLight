package server

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"corelight/block"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// Vec3 is a point or direction.
type Vec3 = types.Vector3

// Location is a place in a world and where someone there looks.
type Location struct {
	World      *World
	Pos        Vec3
	Yaw, Pitch float64

	spawn bool // the world finds the place itself when someone arrives
	rest  bool // the place is a bed or a respawn anchor, and the player appears beside it
}

// Block is the position of the block at the location.
func (l Location) Block() world.BlockPos { return blockAt(l.Pos) }

func blockAt(v Vec3) world.BlockPos {
	return world.BlockPos{X: int32(math.Floor(v.X)), Y: int32(math.Floor(v.Y)), Z: int32(math.Floor(v.Z))}
}

func netPos(p world.BlockPos) *types.BlockPosition {
	return types.NewBlockPosition(int64(p.X), int64(p.Y), int64(p.Z))
}

// World is a loaded world.
type World struct {
	// VoidY is how deep players fall until it kills them.
	VoidY float64

	loop
	s              *Server
	folder         string
	now            int64     // ticks since the world was loaded
	players        []*Player // everyone who is here, also those still loading
	over           bool
	err            error // from closing
	storage        *world.Storage
	gen            generator
	chunks         map[world.ChunkPos]*column
	entities       map[int64]Entity
	writes         serial
	disk           pending                            // reads and writes that aren't done
	moved          stamp                              // when something was written last
	levelSaved     atomic.Bool                        // the last level.dat could be written
	coming         map[world.ChunkPos][]func(*column) // chunks that are being read or made, and who waits for them
	leaving        []world.ChunkPos                   // chunks to remove from the memory, a few in every tick
	leavingPerTick int
	unsaved        unsaved
	moves          []move              // see noteMove
	settled        map[string]struct{} // notes that aren't needed any more, see journal
	notes          pending             // those that are
	failures       failures
	told           func() // for who unloads the world, in the server's loop after the end
	saveAt         int64  // so that not all worlds save in the same tick
	time           int64
	readOnly       atomic.Bool
	// TimeStopped keeps the time as it is.
	TimeStopped bool
	// NothingGrows turns off what happens to blocks at random moments: plants grow, ice melts, leaves fall, farmland dries out.
	// It's the opposite of the part "random-ticks" in gameplay.yml, which follows it in the next tick.
	NothingGrows              bool
	closed                    atomic.Bool
	work                      []laterWork
	entityCount, tickingCount atomic.Int64
	chunkCount                atomic.Int64                // the number of chunks
	pressed                   map[world.BlockPos]int64    // buttons, and when they come out again
	machines                  map[world.BlockPos]struct{} // furnaces that may have something to do
	plan                      schedule                    // blocks with something to do later
	gameplay                  map[string]func()           // the parts of the game that are on, and what ends them
	growthOn                  bool                        // the one that NothingGrows is about
	nowTicking                []*column                   // where things grow
	lights                    *lightSearch
	systems                   []*system
	growing                   int                          // where growing goes on in nowTicking
	busy                      []*column                    // chunks in which something has moved lately
	places                    map[world.ChunkPos][]*Player // who is where, or nil if someone has moved since
}

// column is a loaded chunk.
type column struct {
	*world.Chunk
	viewers  map[*Player]struct{}
	online   []*Player // see watching
	listed   int       // the number of viewers when online was made, or 0
	entities map[int64]Entity
	idle     int64                // the tick since when nobody has used it
	by       map[*Player]struct{} // who has exchanged items with it since it was saved
	with     map[*column]struct{} // the same for other chunks
	saving   int                  // how often it's waiting for the disk
	failed   atomic.Bool          // it couldn't be written
	damaged  bool                 // couldn't be read, so it must not be written either
	encoded  map[int64]encodedChunk
	encoding map[int64]*chunkWait               // by version
	boxes    map[world.BlockPos]*blockInventory // what is in the chests that were opened
	picture  *world.Chunk                       // see Area
	at       world.ChunkPos
	trails   []*trail    // what has moved here lately
	busy     bool        // whether it's in the world's list
	sky      *[256]int16 // see skyAt
}

type encodedChunk struct {
	version uint64
	batch   []byte
}

var worldName = regexp.MustCompile(`^[\w][\w .\-]{0,63}$`)

func (s *Server) worldPath(name string) (string, error) {
	if !worldName.MatchString(name) || strings.Contains(name, "..") {
		return "", fmt.Errorf("%q can't be the name of a world", name)
	}
	return filepath.Join(s.Path, "worlds", name), nil
}

// LoadWorld opens a world from the folder "worlds", or returns it if it's open already.
func (s *Server) LoadWorld(name string) (*World, error) {
	w, fresh, err := s.openWorld(name)
	if fresh {
		Call(s, &WorldLoadEvent{World: w})
	}
	return w, err
}

func (s *Server) openWorld(name string) (w *World, fresh bool, err error) {
	s.loading.Lock()
	defer s.loading.Unlock()
	if w := s.World(name); w != nil {
		return w, false, nil
	}
	path, err := s.worldPath(name)
	if err != nil {
		return nil, false, err
	}
	if s.folderOpen(name) {
		return nil, false, fmt.Errorf("world %s is still being closed", name)
	}
	if _, err := os.Stat(filepath.Join(path, "level.dat")); err != nil {
		return nil, false, err
	}
	st, err := world.Open(path)
	if err != nil {
		return nil, false, err
	}
	return s.addWorld(name, st), true, nil
}

// CreateWorld makes a new world of the type "normal", "flat", "void" or "nether".
func (s *Server) CreateWorld(name, kind, options string, seed int64) (*World, error) {
	w, err := s.makeWorld(name, kind, options, seed)
	if err == nil {
		Call(s, &WorldLoadEvent{World: w})
	}
	return w, err
}

func (s *Server) makeWorld(name, kind, options string, seed int64) (*World, error) {
	path, err := s.worldPath(name)
	if err != nil {
		return nil, err
	}
	s.loading.Lock()
	defer s.loading.Unlock()
	if _, err := os.Stat(path); err == nil {
		return nil, fmt.Errorf("the folder of world %s exists already", name)
	}
	if !slices.Contains(WorldTypes(), kind) {
		return nil, fmt.Errorf("there is no world type %q; use one of %s", kind, strings.Join(WorldTypes(), ", "))
	}
	gen, err := newGenerator(kind, options, seed)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	st, err := world.Create(path, world.NewLevel(name, kind, options, seed, gen.spawn()))
	if err != nil {
		return nil, err
	}
	return s.addWorld(name, st), nil
}

func (s *Server) addWorld(name string, st *world.Storage) *World {
	w := &World{VoidY: world.MinY - 16, NothingGrows: true, s: s, folder: name, storage: st, chunks: map[world.ChunkPos]*column{}, entities: map[int64]Entity{}, machines: map[world.BlockPos]struct{}{}, coming: map[world.ChunkPos][]func(*column){}, writes: serial{pool: s.disk},
		time: st.Level.Time()}
	log := s.Log.With("world", name)
	st.Report = func(problem string) { log.Warn("problem in the map", "problem", problem) }
	if st.Lost {
		log.Error("a part of what was saved last in this world was damaged on the disk and is missing now, so some chunks may be as they were earlier. That happens after a power failure or with a faulty disk. Look at the world, and put back a backup if it isn't right")
	}
	w.readOnly.Store(slices.ContainsFunc(s.Conf.ReadOnlyWorlds, func(n string) bool { return strings.EqualFold(n, name) }))
	kind, options := st.Level.Generator()
	var err error
	if w.gen, err = newGenerator(kind, options, st.Level.Seed()); err != nil {
		log.Warn("new land of this world will be empty", "reason", err)
		w.gen = voidGenerator{}
	}
	w.init()
	w.gate, w.place, w.loop.name, w.loop.world = s.worldGate, newPlace(), name, w
	w.startGameplay()
	s.open.Add(1)
	s.mu.Lock()
	w.saveAt = int64(len(s.worlds)) * 7
	s.worlds[strings.ToLower(name)] = w
	s.folders[strings.ToLower(name)] = struct{}{}
	s.mu.Unlock()
	s.recover(w)
	go w.live()
	return w
}

// folderOpen tells whether the files of a world are in use. Nobody else may read or write them until then.
func (s *Server) folderOpen(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, open := s.folders[strings.ToLower(name)]
	return open
}

// World returns the loaded world with the name of its folder, or nil.
func (s *Server) World(name string) *World {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.worlds[strings.ToLower(name)]
}

// DefaultWorld is where new players start.
func (s *Server) DefaultWorld() *World { return s.defaultWorld }

// Worlds returns the loaded worlds, sorted by name.
func (s *Server) Worlds() []*World {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*World, 0, len(s.worlds))
	for _, n := range sorted(s.worlds) {
		out = append(out, s.worlds[n])
	}
	return out
}

// UnloadWorld saves and closes a world. Its players are sent to the default world. It doesn't wait; done is called in the
// server's loop when the world is closed, and may be nil. Its error says that something couldn't be saved, although it was tried for
// a while. If it's a keep.ErrUnfinished, the disk didn't answer: what is left may still be written later, and the world can't be
// loaded until then.
func (s *Server) UnloadWorld(w *World, done func(error)) error {
	if w == s.defaultWorld {
		return errors.New("the default world can't be unloaded")
	}
	if w.closed.Load() || Call(s, &WorldUnloadEvent{World: w}).Cancelled() || w.closed.Swap(true) {
		return errors.New("the world wasn't unloaded")
	}
	s.mu.Lock()
	delete(s.worlds, strings.ToLower(w.folder))
	s.mu.Unlock()
	if !w.Do(func() {
		w.told = func() {
			if w.err != nil {
				s.Log.Error("world couldn't be saved", "world", w.folder, "err", w.err)
			}
			if done != nil {
				done(w.err)
			}
		}
	}) {
		return errors.New("the world is closed already")
	}
	w.end()
	return nil
}

// end stops the world's loop, after its players have gone.
func (w *World) end() {
	w.Do(func() {
		if w != w.s.defaultWorld {
			for _, p := range slices.Clone(w.players) {
				home := w.s.defaultWorld.SpawnLocation()
				w.s.protect("leaving world "+w.folder, func() { p.teleport(home, true) })
				if p.to == nil {
					p.goTo(home)
				}
			}
		}
		w.over = true
	})
}

// live is the world's own goroutine.
func (w *World) live() {
	w.run(w.s, w.tick, func() bool { return w.over })
	w.stopGameplay()
	w.finish(w.s)
	w.err = errors.New("it crashed")
	w.s.protect("closing world "+w.folder, func() { w.err = w.close() })
	// Nothing may keep the closed world in memory.
	loops.Delete(w.id.Load())
	w.s.forgetTasks(w)
	close(w.ended)
	if w.told != nil {
		w.s.Do(w.told) // before the server can go on stopping, or it might be too late
	}
	w.s.open.Done()
}

// Name is the name of the world's folder.
func (w *World) Name() string { return w.folder }

// Players returns the players in the world. It can be called from anywhere.
func (w *World) Players() []*Player {
	return slices.DeleteFunc(w.s.Players(), func(p *Player) bool { return !p.in(w) })
}

// here is Players for use in the world's own loop.
func (w *World) here() []*Player {
	return slices.DeleteFunc(slices.Clone(w.players), func(p *Player) bool { return !p.joined.Load() })
}

// Server is the server that the world belongs to.
func (w *World) Server() *Server { return w.s }

// SpawnLocation is the world's spawn as a place to teleport to. Unlike SafeSpawn it can be used from everywhere: the
// exact place is found when the player arrives.
func (w *World) SpawnLocation() Location { return Location{World: w, spawn: true} }

// ReadOnly tells whether the world stays on the disk as it is.
func (w *World) ReadOnly() bool { return w.readOnly.Load() }

// SetReadOnly makes a world forget its changes when it's closed instead of saving them. That's good for the maps of small games:
// after unloading and loading, the map is as new. It works from everywhere.
func (w *World) SetReadOnly(on bool) { w.readOnly.Store(on) }

// read loads or makes a chunk.
func (w *World) read(pos world.ChunkPos) (*world.Chunk, error) {
	c, err := w.load(pos)
	if errors.Is(err, world.ErrNoChunk) {
		return w.make(pos, c), nil
	}
	return c, err
}

// make generates a chunk. saved is what Load found of it, or nil.
func (w *World) make(pos world.ChunkPos, saved *world.Chunk) *world.Chunk {
	c := w.gen.chunk(pos)
	if saved != nil {
		c.Entities, c.Tiles, c.OtherChanged = saved.Entities, saved.Tiles, true // saved again, with the ground this time
		w.s.Log.Info("Restored missing chunk terrain", "category", "WORLD", "world", w.folder, "x", pos.X, "z", pos.Z)
	}
	return c
}

func (w *World) load(pos world.ChunkPos) (*world.Chunk, error) {
	c, err := w.storage.Load(pos)
	if err == nil {
		joinInside(c)
	}
	return c, err
}

func (w *World) add(pos world.ChunkPos, c *world.Chunk, err error) *column {
	if old := w.chunks[pos]; old != nil {
		return old
	}
	if err != nil {
		// Show nothing there rather than something wrong, and never write over the damaged chunk.
		w.s.Log.Error("chunk couldn't be loaded", "world", w.folder, "err", err)
		c = world.NewChunk(world.Ocean)
	}
	col := &column{Chunk: c, at: pos, viewers: map[*Player]struct{}{}, entities: map[int64]Entity{}, idle: w.now, encoded: map[int64]encodedChunk{}, encoding: map[int64]*chunkWait{}, damaged: err != nil, boxes: map[world.BlockPos]*blockInventory{}}
	w.chunks[pos] = col
	w.takeEntities(col)
	w.joinBorders(pos)
	w.wake(col)
	return col
}

// column returns a chunk, waiting for the disk if it isn't loaded.
func (w *World) column(pos world.ChunkPos) *column {
	w.mine()
	c := w.chunks[pos]
	if c == nil {
		at := w.clock.begin("chunks", "needed at once, so the world waited for the disk")
		raw, err := w.read(pos)
		c = w.add(pos, raw, err)
		w.clock.end(at)
	}
	c.idle = w.now
	return c
}

// withColumn passes a chunk to f, as soon as it's loaded. It doesn't hold up the loop.
func (w *World) withColumn(pos world.ChunkPos, f func(*column)) {
	if c := w.chunks[pos]; c != nil {
		f(c)
		return
	}
	fs, coming := w.coming[pos]
	w.coming[pos] = append(fs, f)
	if coming {
		return
	}
	arrive := func(c *world.Chunk, err error) {
		w.Do(func() {
			at := w.clock.begin("chunks", "arriving")
			defer w.clock.end(at)
			fs := w.coming[pos]
			delete(w.coming, pos)
			col := w.add(pos, c, err)
			for _, f := range fs {
				w.s.protect("a new chunk", func() { f(col) })
			}
		})
	}
	w.disk.Add(1)
	w.s.disk.add(soon, func() {
		c, err := (*world.Chunk)(nil), errors.New("reading it failed")
		func() {
			defer w.disk.Done()
			w.s.timed("chunks", "reading", func() {
				w.s.protect("reading a chunk", func() { c, err = w.load(pos) })
			})
		}()
		if !errors.Is(err, world.ErrNoChunk) {
			arrive(c, err)
			return
		}
		w.s.workers.add(later, func() {
			if w.closed.Load() {
				return
			}
			saved := c
			c, err := (*world.Chunk)(nil), errors.New("making it failed")
			w.s.timed("chunks", "making new ones", func() {
				w.s.protect("making a chunk", func() { c, err = w.make(pos, saved), nil })
			})
			arrive(c, err)
		})
	})
}

func (w *World) tick() {
	begun := time.Now()
	w.now++
	w.places = nil
	players := slices.Clone(w.players)
	for _, p := range players {
		p.conn.Hold() // all of this tick goes out as one batch
	}
	defer func() {
		for _, p := range players {
			p.conn.Release()
		}
	}()
	w.happen(players)
	w.settleMoves()                   // of plugins since the last tick
	if w.NothingGrows == w.growthOn { // someone has changed it
		w.SetGameplay(growth, !w.NothingGrows)
	}
	w.tickSystems(begun)
	w.entityCount.Store(int64(len(w.entities)))
	w.tickingCount.Store(int64(len(w.nowTicking)))
	at := w.clock.begin("players", "sending movements")
	w.s.protect("sending movements", w.sendTrails)
	w.clock.end(at)
	at = w.clock.begin("chunks", "leaving the memory")
	w.cleanUp()
	w.clock.end(at)
}

// happen is everything that happens in a tick.
func (w *World) happen(players []*Player) {
	for _, p := range players {
		at := w.clock.begin("players", "ticks")
		w.s.protect("tick of a player", p.tick)
		w.clock.end(at)
	}
	at := w.clock.begin("saving", "collecting what has changed")
	if n := int64(w.s.Conf.AutosaveMinutes) * 60 * TicksPerSecond; n > 0 && (w.now+w.saveAt)%n == 0 && !w.s.noSaving.Load() {
		w.saveAll()
	} else {
		w.saveMore()
	}
	w.clock.end(at)
	if !w.TimeStopped {
		w.time++
	}
	if w.now%(30*TicksPerSecond) == 0 {
		for _, p := range w.here() {
			p.Send(packet.SetTimePacket_Create(w.time))
		}
	}
	w.tickSleep()
	w.tickEntities()
	at = w.clock.begin("blocks", "furnaces and the like")
	w.tickMachines()
	w.clock.end(at)
	w.runLater()
	at = w.clock.begin("blocks", "planned ticks")
	w.tickScheduled()
	w.clock.end(at)
}

// cleanUp takes chunks out of the memory that nobody needs.
func (w *World) cleanUp() {
	patience := int64(30 * TicksPerSecond)
	if w.s.memory.level.Load() > enough {
		patience = 2 * TicksPerSecond
	}
	if w.now%TicksPerSecond == 0 {
		w.chunkCount.Store(int64(len(w.chunks)))
		w.leaving = w.leaving[:0]
		for pos, c := range w.chunks {
			if len(c.viewers) > 0 {
				c.idle = w.now
				continue
			}
			clear(c.encoded)
			c.picture = nil
			if c.saving == 0 && w.now-c.idle >= patience {
				w.leaving = append(w.leaving, pos)
			}
		}
		w.leavingPerTick = (len(w.leaving) + TicksPerSecond - 1) / TicksPerSecond // all of them until the next time
	}
	n := min(len(w.leaving), w.leavingPerTick)
	now := w.leaving[len(w.leaving)-n:]
	w.leaving = w.leaving[:len(w.leaving)-n]
	for _, pos := range now {
		c := w.chunks[pos]
		if c == nil || len(c.viewers) > 0 || c.saving > 0 || w.now-c.idle < patience { // things have changed since then
			continue
		}
		if c.Changed() && !c.damaged {
			if !w.ReadOnly() && w.writes.waiting() < w.s.maxWrites { // otherwise it stays in memory, or the change would be lost too early
				w.saveColumn(c)
			}
			continue // it's removed when that is done
		}
		for _, e := range c.entities {
			e.get().forget()
		}
		delete(w.chunks, pos)
	}
}

// Block returns the block at a position. Outside the world's height it's air.
func (w *World) Block(p world.BlockPos) block.ID {
	if p.Y < world.MinY || p.Y >= world.MaxY {
		return block.Air()
	}
	return w.column(p.Chunk()).Block(uint8(p.X&15), p.Y, uint8(p.Z&15), 0)
}

// SetBlock changes the block at a position. Data of a chest, sign, ... that was there is removed, with what was in it.
// Fences and the like reach out to the new block, but nothing falls off; see Update for that.
func (w *World) SetBlock(p world.BlockPos, id block.ID) {
	w.set(p, id)
	w.join(p)
	for f := block.Down; f <= block.East; f++ {
		w.join(side(p, f))
	}
}

func (w *World) set(p world.BlockPos, id block.ID) {
	if p.Y < world.MinY || p.Y >= world.MaxY {
		return
	}
	c := w.column(p.Chunk())
	x, z := uint8(p.X&15), uint8(p.Z&15)
	if o, ok := w.partner(p); ok { // the other half of a big chest is on its own now
		t := w.Tile(o)
		t.Remove("pairx", "pairz")
		w.putTile(o, t)
	}
	c.SetBlock(x, p.Y, z, 0, id)
	liquid := c.Block(x, p.Y, z, 1) != block.Air()
	if liquid {
		c.SetBlock(x, p.Y, z, 1, block.Air())
	}
	if _, ok := c.Tiles[p]; ok {
		w.closeBox(c, p)
		delete(c.Tiles, p)
		c.OtherChanged = true
		c.Version++
	}
	for v := range c.viewers {
		v.sendBlock(p, id)
		if liquid {
			v.Send(packet.UpdateBlockPacket_Create(netPos(p), v.blockID(block.Air()), packet.UpdateBlockPacket_FLAG_NETWORK, packet.UpdateBlockPacket_DATA_LAYER_LIQUID))
		}
	}
}

// Time is the time of day; a day has 24000 ticks and starts in the morning.
func (w *World) Time() int64 { return w.time }

// SetTime changes the time for everyone in the world.
func (w *World) SetTime(t int64) {
	w.time = t
	w.s.send(w.here(), packet.SetTimePacket_Create(t))
}

// Spawn is the block where players appear.
func (w *World) Spawn() world.BlockPos { return w.storage.Level.Spawn() }

// SetSpawn moves the place where players appear.
func (w *World) SetSpawn(p world.BlockPos) {
	w.storage.Level.SetSpawn(p)
	w.saveLevel()
	w.s.send(w.here(), packet.SetSpawnPositionPacket_WorldSpawn(netPos(p), types.DimensionIds_OVERWORLD))
}

// Difficulty is 0 (peaceful) to 3 (hard).
func (w *World) Difficulty() int { return w.storage.Level.Difficulty() }

// SetDifficulty changes the difficulty.
func (w *World) SetDifficulty(d int) {
	w.storage.Level.SetDifficulty(d)
	w.s.send(w.here(), packet.SetDifficultyPacket_Create(int64(d)))
}

// solid is a rough check for blocks one can't stand in.
func solid(id block.ID) bool { return id.Height() >= 0.4 }

// SafeSpawn is a free place near the spawn.
func (w *World) SafeSpawn() Location {
	sp := w.Spawn()
	return w.SafeAt(Vec3{X: float64(sp.X) + 0.5, Y: float64(sp.Y), Z: float64(sp.Z) + 0.5})
}

// SafeAt finds the ground below a place, or the first free space above it.
func (w *World) SafeAt(v Vec3) Location {
	p := blockAt(v)
	start := min(world.MaxY-2, max(world.MinY, p.Y))
	p.Y = start
	for p.Y > world.MinY && !solid(w.Block(p.Add(0, -1, 0))) {
		p.Y--
	}
	if p.Y == world.MinY { // no ground at all
		p.Y = start
	}
	for p.Y < world.MaxY && (solid(w.Block(p)) || solid(w.Block(p.Add(0, 1, 0)))) {
		p.Y++
	}
	if p.Y != start {
		v.Y = float64(p.Y)
	}
	return Location{World: w, Pos: v}
}
