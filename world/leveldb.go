package world

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"iter"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"corelight/block"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/df-mc/goleveldb/leveldb"
	"github.com/df-mc/goleveldb/leveldb/filter"
	"github.com/df-mc/goleveldb/leveldb/opt"
	"github.com/df-mc/goleveldb/leveldb/util"
)

// The kinds of data a chunk has in the database, written after its position.
const (
	keyBiomes3D     = 0x2b
	keyVersion      = 0x2c
	keyBiomes2D     = 0x2d
	keyBiomeColours = 0x2e
	keySubChunk     = 0x2f
	keyLegacy       = 0x30
	keyTiles        = 0x31
	keyEntities     = 0x32
	keyFinalised    = 0x36
	keyOldVersion   = 0x76

	chunkVersion  = 42 // 1.21.120
	finalisedDone = 2
	finalisedWait = 1
)

// Storage is a Bedrock world on disk. Its methods may be used from several goroutines.
type Storage struct {
	Path  string
	Level *Level
	// Report is called for damaged or unknown data that was replaced, once for each different problem.
	Report func(problem string)

	db *leveldb.DB
	// Lost is set if a part of what was written last turned out to be damaged when the world was opened, and is missing now.
	Lost   bool
	blocks sync.Map // the NBT of a block state -> block.ID, as it's the same in all chunks
	known  sync.Map

	use   sync.RWMutex // locked while db is replaced
	open  func(readOnly bool) (*leveldb.DB, error)
	probe func() error // tells whether the disk has room

	writing sync.Mutex
	broken  error // why the last write failed
	tried   time.Time
}

// ErrNoChunk is returned for a chunk that isn't saved in the world.
var ErrNoChunk = errors.New("the world doesn't have this chunk")

func options() *opt.Options {
	return &opt.Options{Compression: opt.FlateCompression, BlockSize: 64 * opt.KiB, Filter: filter.NewBloomFilter(10)}
}

// Open opens a world folder.
func Open(path string) (*Storage, error) {
	l, err := readLevel(path)
	if err != nil {
		return nil, err
	}
	o := options()
	o.ErrorIfMissing = true
	s := &Storage{Path: path, Level: l}
	if err := s.openDB(o); err != nil {
		return nil, fmt.Errorf("open world %s: %w", path, err)
	}
	s.Lost = lost(path)
	return s, nil
}

// lost tells whether the database has left something out because it was damaged on the disk. It only writes that to its own log.
func lost(path string) bool {
	f, err := os.Open(filepath.Join(path, "db", "LOG"))
	if err != nil {
		return false
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil {
		f.Seek(max(0, st.Size()-64<<10), io.SeekStart)
	}
	b, _ := io.ReadAll(f)
	return dropped.Match(b[max(0, bytes.LastIndex(b, []byte("db@open opening"))):])
}

// The other reasons are about a write that wasn't finished when the program was ended. Nobody was told that it was saved.
var dropped = regexp.MustCompile(`@drop .*(checksum mismatch|invalid chunk type|orphan chunk|zero header)`)

// Create makes an empty world in a new folder.
func Create(path string, l *Level) (*Storage, error) {
	if err := l.save(path); err != nil {
		return nil, err
	}
	s := &Storage{Path: path, Level: l}
	if err := s.openDB(options()); err != nil {
		return nil, fmt.Errorf("create world %s: %w", path, err)
	}
	return s, nil
}

// Close closes the database. Chunks must have been saved before.
func (s *Storage) Close() error {
	s.use.Lock()
	defer s.use.Unlock()
	if s.db == nil {
		return errNotOpen
	}
	return s.db.Close()
}

func (s *Storage) report(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	if _, dup := s.known.LoadOrStore(msg, true); !dup && s.Report != nil {
		s.Report(msg)
	}
}

func chunkKey(p ChunkPos, kind ...byte) []byte {
	b := binary.LittleEndian.AppendUint32(make([]byte, 0, 10), uint32(p.X))
	return append(binary.LittleEndian.AppendUint32(b, uint32(p.Z)), kind...)
}

func (s *Storage) get(key []byte) ([]byte, error) {
	s.use.RLock()
	defer s.use.RUnlock()
	if s.db == nil {
		return nil, errNotOpen
	}
	b, err := s.db.Get(key, nil)
	if errors.Is(err, leveldb.ErrNotFound) {
		return nil, nil
	}
	return b, err
}

// Chunks lists the positions of all chunks in the world.
func (s *Storage) Chunks() iter.Seq[ChunkPos] {
	return func(yield func(ChunkPos) bool) {
		var all []ChunkPos
		s.scan(nil, func(k, _ []byte) {
			if len(k) == 9 && (k[8] == keyVersion || k[8] == keyOldVersion) {
				all = append(all, ChunkPos{int32(binary.LittleEndian.Uint32(k)), int32(binary.LittleEndian.Uint32(k[4:]))})
			}
		})
		for _, p := range all {
			if !yield(p) {
				return
			}
		}
	}
}

// scan calls f with everything in a part of the database. f must not use the Storage.
func (s *Storage) scan(part *util.Range, f func(key, value []byte)) error {
	s.use.RLock()
	defer s.use.RUnlock()
	if s.db == nil {
		return errNotOpen
	}
	it := s.db.NewIterator(part, nil)
	defer it.Release()
	for it.Next() {
		f(it.Key(), it.Value())
	}
	return it.Error()
}

type cursor struct{ b []byte }

var errShort = errors.New("chunk data ends too early")

func (c *cursor) take(n int) ([]byte, error) {
	if n < 0 || n > len(c.b) {
		return nil, errShort
	}
	v := c.b[:n]
	c.b = c.b[n:]
	return v, nil
}

func (c *cursor) byte() (byte, error) {
	b, err := c.take(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (c *cursor) int32() (int32, error) {
	b, err := c.take(4)
	if err != nil {
		return 0, err
	}
	return int32(binary.LittleEndian.Uint32(b)), nil
}

func (c *cursor) words(bits uint8) (*Paletted, error) {
	if !validBits(bits) {
		return nil, fmt.Errorf("%d bits per block", bits)
	}
	raw, err := c.take(wordCount(bits) * 4)
	if err != nil {
		return nil, err
	}
	p := &Paletted{bits: bits, words: make([]uint32, len(raw)/4)}
	for i := range p.words {
		p.words[i] = binary.LittleEndian.Uint32(raw[i*4:])
	}
	return p, nil
}

func (p *Paletted) checked() (*Paletted, error) {
	if len(p.palette) == 0 {
		return nil, errors.New("empty palette")
	}
	return p, nil
}

func (s *Storage) blockLayer(c *cursor) (*Paletted, error) {
	head, err := c.byte()
	if err != nil {
		return nil, err
	}
	p, err := c.words(head >> 1)
	if err != nil {
		return nil, err
	}
	n := int32(1)
	if p.bits != 0 || (len(c.b) > 0 && c.b[0] != nbt.TagCompound) { // some old plugins wrote a length here too
		if n, err = c.int32(); err != nil {
			return nil, err
		}
	}
	if n < 1 || n > 4096 {
		return nil, fmt.Errorf("palette of %d blocks", n)
	}
	for range n {
		tag, used, err := nbt.ReadCompound(c.b, nbt.LittleEndian)
		if err != nil {
			return nil, err
		}
		raw := string(c.b[:used])
		c.b = c.b[used:]
		id, ok := s.blocks.Load(raw)
		if !ok {
			b, err := block.FromNBT(tag)
			if err != nil {
				s.report("%v", err)
				if e := (*block.UnknownStateError)(nil); errors.As(err, &e) {
					b = block.Keep(e.State) // so that it isn't lost
				}
			}
			id, _ = s.blocks.LoadOrStore(raw, b)
		}
		p.palette = append(p.palette, uint32(id.(block.ID)))
	}
	return p, nil
}

func biomeCount(version byte) int {
	switch {
	case version >= 40:
		return 24
	case version >= 39:
		return 25
	case version >= 37:
		return 32
	case version >= 35:
		return 65
	}
	return 32
}

func (s *Storage) biomes(pos ChunkPos, version byte, c *Chunk) error {
	raw, err := s.get(chunkKey(pos, keyBiomes2D))
	if err != nil {
		return err
	}
	if raw != nil {
		cur := &cursor{raw}
		if _, err := cur.take(512); err != nil {
			return err
		}
		flat, err := cur.take(256)
		if err != nil {
			return err
		}
		cube := NewPaletted(uint32(flat[0]))
		for i, b := range flat {
			for y := range uint8(16) {
				cube.Set(uint8(i&15), y, uint8(i>>4), uint32(b))
			}
		}
		for _, sub := range c.Subs {
			sub.Biomes = cube.Clone()
		}
		return nil
	}
	if raw, err = s.get(chunkKey(pos, keyBiomes3D)); err != nil {
		return err
	}
	if raw == nil {
		return nil // stays ocean
	}
	cur := &cursor{raw}
	if _, err := cur.take(512); err != nil {
		return err
	}
	var prev *Paletted
	for i := range biomeCount(version) {
		if i >= SubCount {
			break // older versions wrote more than the world is high
		}
		head, err := cur.byte()
		if err != nil {
			return err
		}
		if head>>1 == 127 {
			if prev == nil {
				return errors.New("biomes refer to a cube before the first")
			}
			prev = prev.Clone()
		} else {
			if prev, err = cur.words(head >> 1); err != nil {
				return err
			}
			n := int32(1)
			if prev.bits != 0 {
				if n, err = cur.int32(); err != nil {
					return err
				}
			}
			if n < 1 || n > 4096 {
				return fmt.Errorf("palette of %d biomes", n)
			}
			for range n {
				v, err := cur.int32()
				if err != nil {
					return err
				}
				prev.palette = append(prev.palette, uint32(v))
			}
		}
		c.Subs[i].Biomes = prev
	}
	return nil
}

func legacyLayer(blocks, metas []byte) *Paletted {
	p := NewPaletted(uint32(block.Air()))
	cache := map[int]uint32{}
	for i, id := range blocks {
		meta := metas[i>>1] >> (i & 1 * 4) & 15
		k := int(id)<<4 | int(meta)
		v, ok := cache[k]
		if !ok {
			v = uint32(block.Unknown())
			if d, found := block.FromLegacyID(int(id), int(meta)); found {
				b, _ := block.FromData(d)
				v = uint32(b)
			}
			cache[k] = v
		}
		p.Set(uint8(i>>8), uint8(i&15), uint8(i>>4&15), v)
	}
	return p
}

func (s *Storage) subChunk(c *cursor, sub *SubChunk) error {
	version, err := c.byte()
	if err != nil {
		return err
	}
	layers := byte(1)
	switch version {
	case 0, 2, 3, 4, 5, 6, 7: // before 1.2.13: numbers and meta values
		blocks, err := c.take(4096)
		if err != nil {
			return err
		}
		metas, err := c.take(2048)
		if err != nil {
			return err
		}
		sub.Layers = []*Paletted{legacyLayer(blocks, metas)}
		return nil
	case 1:
	case 8, 9:
		if layers, err = c.byte(); err != nil {
			return err
		}
		if version == 9 {
			if _, err = c.byte(); err != nil { // the height, which the key has as well
				return err
			}
		}
	default:
		return fmt.Errorf("unknown cube version %d", version)
	}
	for range layers {
		l, err := s.blockLayer(c)
		if err != nil {
			return err
		}
		sub.Layers = append(sub.Layers, l)
	}
	return nil
}

// Load reads a chunk. It returns ErrNoChunk if the world doesn't have it. Up to v0.6.9, chunks of flat worlds could be saved with
// their entities but without their ground. For these it returns ErrNoChunk as well, and a chunk that has only what was saved.
func (s *Storage) Load(pos ChunkPos) (*Chunk, error) {
	v, err := s.get(chunkKey(pos, keyVersion))
	if err == nil && v == nil {
		v, err = s.get(chunkKey(pos, keyOldVersion))
	}
	if err != nil {
		return nil, err
	}
	if len(v) == 0 {
		return nil, ErrNoChunk
	}
	fail := func(err error) (*Chunk, error) {
		return nil, fmt.Errorf("chunk %d %d (version %d): %w", pos.X, pos.Z, v[0], err)
	}
	if v[0] < 3 || v[0] > chunkVersion {
		return fail(errors.New("this version isn't supported"))
	}
	c := NewChunk(Ocean)
	if err := s.biomes(pos, v[0], c); err != nil {
		return fail(err)
	}
	c.Stored = v[0] == chunkVersion
	bare := c.Stored // a whole chunk always has biomes, also if it's empty
	if bare {
		b, err := s.get(chunkKey(pos, keyBiomes3D))
		if err != nil {
			return fail(err)
		}
		bare = b == nil
	}
	offset := 0
	if v[0] >= 24 && v[0] <= 26 { // test versions of Caves and Cliffs counted from 4 lower
		offset = 4
	}
	for i, sub := range c.Subs {
		raw, err := s.get(chunkKey(pos, keySubChunk, byte(i+MinSub+offset)))
		if err != nil {
			return fail(err)
		}
		if raw == nil {
			continue
		}
		bare = false
		if err := s.subChunk(&cursor{raw}, sub); err != nil {
			return fail(fmt.Errorf("cube %d: %w", i+MinSub, err))
		}
	}
	raw, err := s.get(chunkKey(pos, keyTiles))
	if err != nil {
		return fail(err)
	}
	tiles, err := nbt.ReadAll(raw, nbt.LittleEndian)
	if err != nil {
		return fail(fmt.Errorf("tiles: %w", err))
	}
	for _, t := range tiles {
		c.Tiles[BlockPos{int32(t.GetInt("x")), int32(t.GetInt("y")), int32(t.GetInt("z"))}] = t
	}
	if raw, err = s.get(chunkKey(pos, keyEntities)); err != nil {
		return fail(err)
	}
	if c.Entities, err = nbt.ReadAll(raw, nbt.LittleEndian); err != nil {
		return fail(fmt.Errorf("entities: %w", err))
	}
	fin, err := s.get(chunkKey(pos, keyFinalised))
	if err != nil {
		return fail(err)
	}
	c.Populated = len(fin) == 0 || fin[0] == finalisedDone
	if bare {
		return c, ErrNoChunk
	}
	return c, nil
}

func appendWords(b []byte, p *Paletted) []byte {
	b = append(b, p.bits<<1)
	for _, w := range p.words {
		b = binary.LittleEndian.AppendUint32(b, w)
	}
	if p.bits != 0 {
		b = binary.LittleEndian.AppendUint32(b, uint32(len(p.palette)))
	}
	return b
}

func appendTags(tags []*nbt.Compound) (b []byte) {
	for _, t := range tags {
		b = nbt.Append(b, t, nbt.LittleEndian)
	}
	return b
}

// Batch is a number of changes that are written together: after a crash or a power failure the world has all of them or none.
type Batch struct{ leveldb.Batch }

// Save writes the changed parts of a chunk, and all of it if it isn't Stored. all writes everything in any case.
func (s *Storage) Save(pos ChunkPos, c *Chunk, all bool) error {
	b := &Batch{}
	b.Chunk(pos, c, all)
	if err := s.Write(b, false); err != nil {
		return fmt.Errorf("save chunk %d %d: %w", pos.X, pos.Z, err)
	}
	return nil
}

// Write writes the changes. With sync it returns when they are really on the disk, with all that was written before, and not only
// with the operating system.
func (s *Storage) Write(b *Batch, sync bool) error {
	return s.write(func() error { return s.db.Write(&b.Batch, &opt.WriteOptions{Sync: sync}) })
}

// write calls f to write something. After a failure, such as a full disk, the database refuses everything for ever. So it's closed and
// opened again as soon as the disk has room. Until then it's only read.
func (s *Storage) write(f func() error) error {
	s.writing.Lock()
	defer s.writing.Unlock()
	if s.broken != nil {
		if time.Since(s.tried) < time.Second {
			return s.broken
		}
		if err := s.renew(); err != nil {
			s.broken, s.tried = err, time.Now()
			return err
		}
	}
	s.broken = f()
	return s.broken
}

func (s *Storage) renew() error {
	if err := s.probe(); err != nil {
		return err
	}
	s.use.Lock() // who wants to read waits a moment
	defer s.use.Unlock()
	if s.db != nil {
		s.db.Close() // what it says is known already
	}
	db, err := s.open(false)
	if err != nil {
		db, _ = s.open(true)
	}
	s.db = db
	return err
}

// room tells whether a few megabytes can be written to a folder, which is what the database needs for its next steps.
func room(dir string) error {
	f, err := os.CreateTemp(dir, "room-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	part := make([]byte, 1<<20)
	for range 8 {
		if _, err = f.Write(part); err != nil {
			break
		}
	}
	return errors.Join(err, f.Close())
}

// openDB opens the database of the world in a folder.
func (s *Storage) openDB(o *opt.Options) (err error) {
	s.open = func(readOnly bool) (*leveldb.DB, error) {
		o := options()
		o.ErrorIfMissing, o.ReadOnly = true, readOnly
		return leveldb.OpenFile(filepath.Join(s.Path, "db"), o)
	}
	s.probe = func() error { return room(s.Path) }
	s.db, err = leveldb.OpenFile(filepath.Join(s.Path, "db"), o)
	return err
}

var errNotOpen = errors.New("the database of the world couldn't be opened again")

const keyPlayer = "CoreLightPlayer_"

// Player notes what a player has, in the format of the caller, until Forget.
func (b *Batch) Player(name string, data []byte) { b.Put([]byte(keyPlayer+name), data) }

// Forget removes what Player has noted.
func (b *Batch) Forget(name string) { b.Delete([]byte(keyPlayer + name)) }

// Players returns what Player has noted.
func (s *Storage) Players() (map[string][]byte, error) {
	out := map[string][]byte{}
	err := s.scan(util.BytesPrefix([]byte(keyPlayer)), func(k, v []byte) { out[string(k[len(keyPlayer):])] = bytes.Clone(v) })
	return out, err
}

// Chunk adds the changed parts of a chunk, as Save does.
func (w *Batch) Chunk(pos ChunkPos, c *Chunk, all bool) {
	all = all || !c.Stored
	w.Put(chunkKey(pos, keyVersion), []byte{chunkVersion})
	if all || c.BlocksChanged {
		for i, sub := range c.Subs {
			key := chunkKey(pos, keySubChunk, byte(i+MinSub))
			if sub.Empty() {
				w.Delete(key)
				continue
			}
			b := []byte{8, byte(len(sub.Layers))}
			for _, l := range sub.Layers {
				b = appendWords(b, l)
				for _, id := range l.palette {
					b = nbt.Append(b, block.ID(id).Data().NBT(), nbt.LittleEndian)
				}
			}
			w.Put(key, b)
		}
	}
	if all || c.BiomesChanged || c.BlocksChanged {
		// Always written with the blocks: the old formats of biomes don't fit the new chunk version.
		b := make([]byte, 512)
		for _, sub := range c.Subs {
			b = appendWords(b, sub.Biomes)
			for _, v := range sub.Biomes.palette {
				b = binary.LittleEndian.AppendUint32(b, v)
			}
		}
		w.Put(chunkKey(pos, keyBiomes3D), b)
		w.Delete(chunkKey(pos, keyBiomes2D))
	}
	fin := byte(finalisedWait)
	if c.Populated {
		fin = finalisedDone
	}
	w.Put(chunkKey(pos, keyFinalised), []byte{fin, 0, 0, 0})
	tiles := make([]*nbt.Compound, 0, len(c.Tiles))
	for _, t := range c.Tiles {
		tiles = append(tiles, t)
	}
	for kind, tags := range map[byte][]*nbt.Compound{keyTiles: tiles, keyEntities: c.Entities} {
		if len(tags) == 0 {
			w.Delete(chunkKey(pos, kind))
		} else {
			w.Put(chunkKey(pos, kind), appendTags(tags))
		}
	}
	w.Delete(chunkKey(pos, keyBiomeColours))
	w.Delete(chunkKey(pos, keyLegacy))
	w.Delete(chunkKey(pos, keyOldVersion))
}

// SaveLevel writes level.dat.
func (s *Storage) SaveLevel() error { return s.Level.save(s.Path) }

// WriteLevel writes what Level.Encode returned to level.dat. Unlike SaveLevel it doesn't use the Level.
func (s *Storage) WriteLevel(b []byte) error { return writeLevel(s.Path, b) }

// Map reads the data of a map, as it's saved, or nil if the world doesn't have it.
func (s *Storage) Map(id int64) ([]byte, error) { return s.get(fmt.Appendf(nil, "map_%d", id)) }

// SaveMap writes the data of a map.
func (s *Storage) SaveMap(id int64, b []byte) error {
	return s.write(func() error { return s.db.Put(fmt.Appendf(nil, "map_%d", id), b, nil) })
}
