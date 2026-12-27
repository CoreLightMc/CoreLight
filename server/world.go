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

	"apex/block"
	"apex/protocol"
	"apex/world"
)

// Vec3 is a point or direction.
type Vec3 = protocol.Vector3

// Location is a place in a world and where someone there looks.
type Location struct {
	World      *World
	Pos        Vec3
	Yaw, Pitch float64
}

// Block is the position of the block at the location.
func (l Location) Block() world.BlockPos { return blockAt(l.Pos) }

func blockAt(v Vec3) world.BlockPos {
	return world.BlockPos{X: int32(math.Floor(v.X)), Y: int32(math.Floor(v.Y)), Z: int32(math.Floor(v.Z))}
}

func netPos(p world.BlockPos) *protocol.BlockPosition {
	return protocol.NewBlockPosition(int64(p.X), int64(p.Y), int64(p.Z))
}

// World is a loaded world.
type World struct {
	// VoidY is how deep players fall until it kills them.
	VoidY float64

	s       *Server
	folder  string
	storage *world.Storage
	gen     generator
	chunks  map[world.ChunkPos]*column
	items   map[*DroppedItem]struct{}
	io      chan func() // the world's reads and writes, in order
	ioDone  chan struct{}
	time    int64
	// TimeStopped keeps the time as it is.
	TimeStopped bool
	closed      bool
	work        []laterWork
	pressed     map[world.BlockPos]int64 // buttons, and when they come out again
}

// column is a loaded chunk.
type column struct {
	*world.Chunk
	viewers map[*Player]struct{}
	items   map[*DroppedItem]struct{}
	idle    int64 // the tick since when nobody has used it
	saving  bool
	damaged bool // couldn't be read, so it must not be written either
	encoded map[int64]encodedChunk
	boxes   map[world.BlockPos]*blockInventory // what is in the chests that were opened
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
	if w := s.World(name); w != nil {
		return w, nil
	}
	path, err := s.worldPath(name)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(path, "level.dat")); err != nil {
		return nil, err
	}
	st, err := world.Open(path)
	if err != nil {
		return nil, err
	}
	return s.addWorld(name, st), nil
}

// CreateWorld makes a new world of the type "flat" or "void".
func (s *Server) CreateWorld(name, kind, options string, seed int64) (*World, error) {
	path, err := s.worldPath(name)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err == nil {
		return nil, fmt.Errorf("the folder of world %s exists already", name)
	}
	if kind != "flat" && kind != "void" {
		return nil, fmt.Errorf("there is no world type %q yet; use flat or void", kind)
	}
	gen, err := newGenerator(kind, options)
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
	w := &World{VoidY: world.MinY - 16, s: s, folder: name, storage: st, chunks: map[world.ChunkPos]*column{}, items: map[*DroppedItem]struct{}{}, io: make(chan func(), 1024), ioDone: make(chan struct{}),
		time: st.Level.Time()}
	log := s.Log.With("world", name)
	st.Report = func(problem string) { log.Warn("problem in the map", "problem", problem) }
	kind, options := st.Level.Generator()
	var err error
	if w.gen, err = newGenerator(kind, options); err != nil {
		log.Warn("new land of this world will be empty", "reason", err)
		w.gen = voidGenerator{}
	}
	go func() {
		defer close(w.ioDone)
		for f := range w.io {
			f()
		}
	}()
	s.worlds[strings.ToLower(name)] = w
	Call(s, &WorldLoadEvent{World: w})
	return w
}

// World returns the loaded world with the name of its folder, or nil.
func (s *Server) World(name string) *World { return s.worlds[strings.ToLower(name)] }

// DefaultWorld is where new players start.
func (s *Server) DefaultWorld() *World { return s.defaultWorld }

// Worlds returns the loaded worlds, sorted by name.
func (s *Server) Worlds() []*World {
	out := make([]*World, 0, len(s.worlds))
	for _, n := range sorted(s.worlds) {
		out = append(out, s.worlds[n])
	}
	return out
}

// UnloadWorld saves and closes a world. Its players are sent to the default world.
func (s *Server) UnloadWorld(w *World) error {
	if w == s.defaultWorld {
		return errors.New("the default world can't be unloaded")
	}
	if w.closed || Call(s, &WorldUnloadEvent{World: w}).Cancelled() {
		return errors.New("the world wasn't unloaded")
	}
	for _, p := range mapValues(s.players) {
		if p.loc.World == w {
			p.teleport(s.defaultWorld.SafeSpawn(), true)
		}
	}
	delete(s.worlds, strings.ToLower(w.folder))
	return w.close()
}

// Name is the name of the world's folder.
func (w *World) Name() string { return w.folder }

// Players returns the players in the world.
func (w *World) Players() []*Player {
	return slices.DeleteFunc(w.s.Players(), func(p *Player) bool { return p.loc.World != w })
}

func (w *World) close() error {
	w.closed = true
	w.save(true)
	close(w.io)
	<-w.ioDone
	return w.storage.Close()
}

// Save writes what has changed to the disk, in the background.
func (w *World) Save() { w.save(false) }

func (w *World) save(closing bool) {
	w.storage.Level.SetTime(w.time)
	for pos, c := range w.chunks {
		if c.Changed() && !c.damaged {
			w.saveChunk(pos, c)
		}
	}
	if closing {
		w.io <- w.saveLevel
	} else {
		w.saveLevel() // level.dat isn't safe to use in the background
	}
}

func (w *World) saveLevel() {
	if err := w.storage.SaveLevel(); err != nil {
		w.s.Log.Error("level.dat couldn't be saved", "world", w.folder, "err", err)
	}
}

func (w *World) saveChunk(pos world.ChunkPos, c *column) {
	for _, b := range c.boxes {
		b.store()
	}
	snapshot := c.Clone()
	for d := range c.items {
		snapshot.Entities = append(snapshot.Entities, d.save())
	}
	c.BlocksChanged, c.BiomesChanged, c.OtherChanged = false, false, false
	c.saving = true
	w.io <- func() {
		err := w.storage.Save(pos, snapshot, false)
		if err != nil {
			w.s.Log.Error("chunk couldn't be saved", "world", w.folder, "err", err)
		}
		w.s.Do(func() {
			c.saving = false
			if err != nil {
				c.BlocksChanged, c.OtherChanged = true, true // try again next time
			}
		})
	}
}

// read loads or makes a chunk. It runs outside the main loop.
func (w *World) read(pos world.ChunkPos) (*world.Chunk, error) {
	c, err := w.storage.Load(pos)
	if errors.Is(err, world.ErrNoChunk) {
		return w.gen.chunk(pos), nil
	}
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
	col := &column{Chunk: c, viewers: map[*Player]struct{}{}, items: map[*DroppedItem]struct{}{}, idle: w.s.tick, encoded: map[int64]encodedChunk{}, damaged: err != nil, boxes: map[world.BlockPos]*blockInventory{}}
	w.chunks[pos] = col
	w.takeItems(col)
	w.joinBorders(pos)
	return col
}

// column returns a chunk, waiting for the disk if it isn't loaded.
func (w *World) column(pos world.ChunkPos) *column {
	c := w.chunks[pos]
	if c == nil {
		raw, err := w.read(pos)
		c = w.add(pos, raw, err)
	}
	c.idle = w.s.tick
	return c
}

// withColumn passes a chunk to f, as soon as it's loaded. It doesn't hold up the main loop.
func (w *World) withColumn(pos world.ChunkPos, f func(*column)) {
	if c := w.chunks[pos]; c != nil {
		f(c)
		return
	}
	select {
	case w.io <- func() {
		raw, err := w.read(pos)
		w.s.Do(func() {
			if !w.closed {
				f(w.add(pos, raw, err))
			}
		})
	}:
	default: // the disk is far behind; don't let the main loop hang on a full queue
		go w.s.Do(func() { f(w.column(pos)) })
	}
}

func (w *World) tick() {
	if !w.TimeStopped {
		w.time++
	}
	if w.s.tick%(30*TicksPerSecond) == 0 {
		for _, p := range w.Players() {
			p.Send(protocol.SetTimePacket_Create(w.time))
		}
	}
	w.tickItems()
	w.runLater()
	if w.s.tick%TicksPerSecond != 0 {
		return
	}
	for pos, c := range w.chunks {
		if len(c.viewers) > 0 {
			c.idle = w.s.tick
			continue
		}
		clear(c.encoded)
		if c.saving || w.s.tick-c.idle < 30*TicksPerSecond {
			continue
		}
		if c.Changed() && !c.damaged {
			w.saveChunk(pos, c)
			continue // it's removed when that is done
		}
		for d := range c.items {
			d.forget()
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
			v.Send(protocol.UpdateBlockPacket_Create(netPos(p), v.blockID(block.Air()), protocol.UpdateBlockPacket_FLAG_NETWORK, protocol.UpdateBlockPacket_DATA_LAYER_LIQUID))
		}
	}
}

// Time is the time of day; a day has 24000 ticks and starts in the morning.
func (w *World) Time() int64 { return w.time }

// SetTime changes the time for everyone in the world.
func (w *World) SetTime(t int64) {
	w.time = t
	w.s.send(w.Players(), protocol.SetTimePacket_Create(t))
}

// Spawn is the block where players appear.
func (w *World) Spawn() world.BlockPos { return w.storage.Level.Spawn() }

// SetSpawn moves the place where players appear.
func (w *World) SetSpawn(p world.BlockPos) {
	w.storage.Level.SetSpawn(p)
	w.saveLevel()
	w.s.send(w.Players(), protocol.SetSpawnPositionPacket_WorldSpawn(netPos(p), protocol.DimensionIds_OVERWORLD))
}

// Difficulty is 0 (peaceful) to 3 (hard).
func (w *World) Difficulty() int { return w.storage.Level.Difficulty() }

// SetDifficulty changes the difficulty.
func (w *World) SetDifficulty(d int) {
	w.storage.Level.SetDifficulty(d)
	w.s.send(w.Players(), protocol.SetDifficultyPacket_Create(int64(d)))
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
