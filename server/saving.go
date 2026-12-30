package server

import (
	"sync"
	"time"

	"corelight/world"
)

// ---- worlds

const (
	// saveTime is how much of a tick saving may take. Most of the time everything fits into one tick.
	saveTime = 10 * time.Millisecond
	// defaultWrites is how many chunks may wait for the disk. The others stay in the world until it's their turn.
	defaultWrites = 512
)

// unsaved is what a world still has to save.
type unsaved struct {
	players []*Player
	chunks  []world.ChunkPos
}

// saveAll saves the world and the players in it. What doesn't fit into this tick follows in the next ones.
func (w *World) saveAll() {
	w.unsaved.players = w.here()
	w.Save()
}

// Save writes what has changed to the disk, in the background.
func (w *World) Save() {
	w.saveMaps(false)
	w.saveLevel()
	w.unsaved.chunks = w.unsaved.chunks[:0]
	if !w.ReadOnly() {
		for pos, c := range w.chunks {
			if c.Changed() && !c.damaged {
				w.unsaved.chunks = append(w.unsaved.chunks, pos)
			}
		}
	}
	w.saveMore()
}

func (w *World) saveMore() {
	u := &w.unsaved
	if len(u.players)+len(u.chunks) == 0 {
		return
	}
	for begin := time.Now(); time.Since(begin) < saveTime; {
		switch {
		case len(u.players) > 0:
			p := u.players[0]
			u.players = u.players[1:]
			if p.in(w) && p.joined.Load() && !p.left { // otherwise they were saved when they left, or will be with the other world
				w.s.protect("saving a player", p.save)
			}
		case len(u.chunks) > 0:
			if w.writes.waiting() >= w.s.maxWrites {
				return
			}
			pos := u.chunks[0]
			u.chunks = u.chunks[1:]
			if c := w.chunks[pos]; c != nil && c.Changed() && !c.damaged && !w.ReadOnly() {
				w.saveChunk(pos, c)
			}
		default:
			*u = unsaved{}
			return
		}
	}
}

func (w *World) close() error {
	w.closed.Store(true)
	w.saveMaps(true)
	w.saveLevel()
	if !w.ReadOnly() {
		for pos, c := range w.chunks {
			if c.Changed() && !c.damaged {
				w.saveChunk(pos, c)
			}
		}
	}
	w.disk.Wait()
	return w.storage.Close()
}

// write has something written after all that was given to it before.
func (w *World) write(f func()) {
	w.disk.Add(1)
	w.writes.add(func() {
		defer w.disk.Done()
		f()
	})
}

func (w *World) saveLevel() {
	if w.ReadOnly() {
		return
	}
	w.storage.Level.SetTime(w.time)
	b := w.storage.Level.Encode()
	w.write(func() {
		if err := w.storage.WriteLevel(b); err != nil {
			w.s.Log.Error("level.dat couldn't be saved", "world", w.folder, "err", err)
		}
	})
}

func (w *World) saveChunk(pos world.ChunkPos, c *column) {
	for _, b := range c.boxes {
		b.store()
	}
	snapshot := c.Clone()
	for _, e := range c.entities {
		if t := e.save(); t != nil {
			snapshot.Entities = append(snapshot.Entities, t)
		}
	}
	c.BlocksChanged, c.BiomesChanged, c.OtherChanged = false, false, false
	c.saving++
	w.write(func() {
		var err error
		w.s.timed("saving", "writing chunks", func() { err = w.storage.Save(pos, snapshot, false) })
		if err != nil {
			w.s.Log.Error("chunk couldn't be saved", "world", w.folder, "err", err)
		}
		w.Do(func() {
			c.saving--
			if err != nil {
				c.BlocksChanged, c.OtherChanged = true, true // try again next time
				return
			}
			c.Stored = true
		})
	})
}

// ---- players

// playerFiles writes the files of players in the background. Until a file is written, its new content is read from here.
type playerFiles struct {
	pool    *pool
	mu      sync.Mutex
	waiting map[string]*playerFile // by path
	all     sync.WaitGroup
}

type playerFile struct{ nbt []byte }

func (f *playerFiles) write(path string, nbt []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, queued := f.waiting[path]
	f.waiting[path] = &playerFile{nbt}
	if !queued {
		f.all.Add(1)
		f.pool.add(later, func() { f.flush(path) })
	}
}

func (f *playerFiles) flush(path string) {
	defer f.all.Done()
	for {
		f.mu.Lock()
		now := f.waiting[path]
		f.mu.Unlock()
		var err error
		for try := range 4 { // another program, such as a backup, may have the file open for a moment
			time.Sleep(time.Duration(try) * 100 * time.Millisecond)
			if err = writePlayer(path, now.nbt); err == nil {
				break
			}
		}
		if err != nil {
			f.pool.s.Log.Error("player data couldn't be saved", "file", path, "err", err)
		}
		f.mu.Lock()
		done := f.waiting[path] == now // or else it has changed again
		if done {
			delete(f.waiting, path)
		}
		f.mu.Unlock()
		if done {
			return
		}
	}
}

// load reads a player's file. It may be called from anywhere, but it waits for the disk.
func (f *playerFiles) load(dir, name string) (*playerData, error) {
	path, err := playerPath(dir, name)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	now := f.waiting[path]
	f.mu.Unlock()
	if now != nil {
		return parsePlayer(path, now.nbt)
	}
	return loadPlayerData(dir, name)
}
