package server

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"corelight/internal/keep"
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
	since   time.Time // who was saved after this has been saved with others
	chunks  []world.ChunkPos
}

// saveAll saves the world and the players in it. What doesn't fit into this tick follows in the next ones.
func (w *World) saveAll() {
	w.unsaved.players, w.unsaved.since = w.here(), time.Now()
	w.Save()
}

// Save writes what has changed to the disk, in the background.
func (w *World) Save() {
	if err := w.failures.take(); err != nil { // what has failed is among the changes again
		w.s.Log.Warn("the last saving of a world wasn't complete", "world", w.folder, "err", err)
	}
	if w.writes.waiting() < w.s.maxWrites { // or else the disk is far behind, and this has time until the next saving
		w.saveMaps()
		w.saveLevel()
	}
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
			if p.in(w) && p.joined.Load() && !p.left && !p.savedAt.After(u.since) { // otherwise they were saved when they left, or will be with the other world
				w.s.protect("saving a player", p.save)
			}
		case len(u.chunks) > 0:
			if w.writes.waiting() >= w.s.maxWrites {
				return
			}
			pos := u.chunks[0]
			u.chunks = u.chunks[1:]
			if c := w.chunks[pos]; c != nil && c.Changed() && !c.damaged && !w.ReadOnly() {
				w.saveColumn(c)
			}
		default:
			*u = unsaved{}
			return
		}
	}
}

// close saves everything and closes the files. What can't be written is tried again for a while. The error says what is lost, or that
// nobody knows, because the disk doesn't answer. In that case the files are closed when it does, and the world can't be loaded
// before.
func (w *World) close() error {
	w.closed.Store(true)
	moved := w.moved.last
	if w.s.stopping.Load() { // all worlds wait for the same disk, and nothing new comes
		moved = w.s.moved.last
	}
	patience := w.s.patience
	defer w.s.maps.Range(func(k, v any) bool {
		if v.(*Map).w == w {
			w.s.maps.Delete(k)
		}
		return true
	})
	if !await(w.disk.until(0), patience, moved) {
		return w.abandon(nil)
	}
	w.failures.take() // what this was about is among the changes again
	w.levelSaved.Store(false)
	var err error
	for begin, wait := time.Now(), firstWait; ; wait = min(2*wait, time.Second) {
		w.saveMaps()
		if !w.levelSaved.Load() {
			w.saveLevel()
		}
		if !w.ReadOnly() {
			for pos, c := range w.chunks {
				if c.failed.Load() { // the loop has ended, so nobody else looks at it
					c.fail()
				}
				if c.Changed() && !c.damaged {
					if !await(w.disk.until(w.s.maxWrites), patience, moved) { // or there would be a copy of every chunk
						return w.abandon(err)
					}
					w.saveChunk(pos, c)
				}
			}
		}
		if !await(w.disk.until(0), patience, moved) {
			return w.abandon(err)
		}
		if err = w.failures.take(); err == nil || min(time.Since(begin), time.Since(moved()))+wait > patience {
			break
		}
		time.Sleep(wait)
	}
	if err == nil && await(w.notes.until(0), patience, w.s.moved.last) { // the players' own files are written
		b := &world.Batch{}
		if w.s.journal.clean(w, b); b.Len() > 0 {
			err = w.storage.Write(b, false)
		}
	}
	return errors.Join(err, w.closeStorage(patience))
}

// abandon is for a world whose disk doesn't answer.
func (w *World) abandon(err error) error {
	n, changed := w.disk.left(), 0
	for _, c := range w.chunks {
		if c.Changed() && !c.damaged {
			changed++
		}
	}
	rest := ""
	if changed > 0 {
		rest = fmt.Sprintf(", and %d chunks are lost", changed)
	}
	return errors.Join(err, w.failures.take(), fmt.Errorf("the disk didn't get on for %v with %d things to do%s: %w", w.s.patience, n, rest, keep.ErrUnfinished), w.closeStorage(0))
}

// closeStorage closes the files as soon as nobody uses them any more, and waits for that for a while.
func (w *World) closeStorage(patience time.Duration) error {
	closed := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.disk.Wait()
		closed <- w.storage.Close()
		w.s.mu.Lock()
		delete(w.s.folders, strings.ToLower(w.folder))
		w.s.mu.Unlock()
	}()
	if patience == 0 {
		return nil // it's said already that it isn't finished
	}
	if !await(done, patience, func() time.Time { return time.Time{} }) {
		return fmt.Errorf("the database didn't close: %w", keep.ErrUnfinished)
	}
	return <-closed
}

const (
	firstWait = 100 * time.Millisecond
	// defaultPatience is for how long nothing at all may be written before the server gives up writing the last things.
	defaultPatience = 10 * time.Second
)

// failures are the things of a world that couldn't be written.
type failures struct {
	mu    sync.Mutex
	n     int
	first error
	said  bool // it's in the log that writing fails
}

// add returns whether the log should have it: only the first one since everything worked.
func (f *failures) add(err error) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.n++; f.n == 1 {
		f.first = err
	}
	news := !f.said
	f.said = true
	return news
}

// take returns the failures since the last time as one error, or nil.
func (f *failures) take() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.n, f.first
	f.n, f.first, f.said = 0, nil, n > 0
	if n > 1 {
		return fmt.Errorf("%w (and %d more failures)", err, n-1)
	}
	return err
}

// write has something written after all that was given to it before. Only the first of many failures is in the log.
func (w *World) write(what string, f func() error) {
	w.disk.Add(1)
	w.writes.add(func() {
		defer w.disk.Done()
		err := errors.New("it crashed")
		defer func() {
			if err == nil {
				return
			}
			if err = fmt.Errorf("%s: %w", what, err); w.failures.add(err) {
				w.s.Log.Error("a world couldn't be saved; it's tried again", "world", w.folder, "err", err)
			}
		}()
		if err = f(); err == nil {
			w.moved.now()
			w.s.moved.now()
		}
	})
}

func (w *World) saveLevel() {
	if w.ReadOnly() {
		return
	}
	w.storage.Level.SetTime(w.time)
	b := w.storage.Level.Encode()
	w.write("level.dat", func() error {
		err := w.storage.WriteLevel(b)
		w.levelSaved.Store(err == nil)
		return err
	})
}

func (w *World) saveChunk(pos world.ChunkPos, c *column) { w.writeTogether(nil, []*column{c}) }

// writeTogether writes players and chunks in one go: after a crash the disk has all of them as they are now, or none.
func (w *World) writeTogether(players []*Player, columns []*column) {
	type noted struct {
		name    string
		data    []byte
		release func()
	}
	var notes []noted
	for _, p := range players {
		w.s.protect("saving a player", func() {
			data := p.encode()
			name := strings.ToLower(p.Name())
			notes = append(notes, noted{name, data, w.s.files.Hold(p.data.path, data)})
			w.s.journal.add(w, p.data.path, name, p.data.tag.GetLong(savedTag))
		})
	}
	snapshots := make([]*world.Chunk, len(columns))
	for i, c := range columns {
		for _, b := range c.boxes {
			b.store()
		}
		snapshots[i] = c.Clone()
		for _, e := range c.entities {
			if t := e.save(); t != nil {
				snapshots[i].Entities = append(snapshots[i].Entities, t)
			}
		}
		c.BlocksChanged, c.BiomesChanged, c.OtherChanged = false, false, false
		c.saving++
	}
	what := "a chunk"
	if len(players) > 0 {
		what = "players with their chunks"
	}
	w.write(what, func() error {
		err := errors.New("it crashed")
		defer func() {
			for _, n := range notes { // if it failed, the files are better than nothing
				n.release()
			}
			for _, c := range columns {
				if err != nil {
					c.failed.Store(true)
				}
			}
			w.Do(func() {
				for _, c := range columns {
					c.saving--
					if err == nil {
						c.Stored = true
					} else if c.failed.Load() {
						c.fail()
					}
				}
				if err != nil { // the next time they belong together again
					for _, p := range players {
						for _, c := range columns {
							if p.in(w) && !p.left {
								p.exchange(c)
							}
						}
					}
				}
			})
		}()
		w.s.timed("saving", "writing chunks", func() {
			b, id := &world.Batch{}, ""
			if len(notes) > 0 {
				if id, err = w.s.journal.mark(); err != nil {
					return
				}
			}
			w.s.journal.clean(w, b)
			for _, n := range notes {
				b.Player(n.name, append([]byte(id), n.data...))
			}
			for i, c := range snapshots {
				b.Chunk(columns[i].at, c, false)
			}
			err = w.storage.Write(b, len(notes) > 0)
		})
		return err
	})
}

// fail is called after the chunk couldn't be written: everything in it has to be written again.
func (c *column) fail() {
	c.failed.Store(false)
	c.BlocksChanged, c.BiomesChanged, c.OtherChanged = true, true, true
}

// ---- players

const (
	// mostUnsaved is how many files of players may fail to be written before nobody else can join. They stay in memory until the
	// disk works again.
	mostUnsaved = 1000
	// tooOld is how long as many files may wait for a disk that doesn't answer before it's the same.
	tooOld = 10 * time.Second
)

// playerFiles writes the files of players in the background. Until a file is written, its new content is read from here.
type playerFiles struct{ keep.Files } // by path

func (f *playerFiles) init(s *Server) {
	f.Run = func(work func()) { s.disk.add(later, work) }
	f.Write = func(path string, data []byte) error {
		err := writePlayer(path, data)
		if err == nil {
			s.moved.now()
			s.journal.written(path, data)
		}
		return err
	}
	f.Moved = s.moved.last
	f.Budget = &keep.Budget{Limit: unsavedLimit(s.memory.limit)}
	f.Report = func(n int, path string, err error) {
		if n == 0 {
			s.Log.Info("the data of all players is saved again")
			return
		}
		s.Log.Error("player data couldn't be saved; it's kept in memory and tried again", "players", n, "file", path, "err", err)
	}
}

// unsavedLimit is how much memory files may take that wait for the disk, of players and of plugins each: 1/64 of what the server may
// use, but not less than 16 MiB and not more than 64.
func unsavedLimit(memory int64) int64 {
	if memory <= 0 {
		return 64 << 20
	}
	return max(16<<20, min(64<<20, memory/64))
}

// full returns an error if nobody new should join, because what they do might not be saved. Those who are there are always kept.
func (f *playerFiles) full() error {
	waiting, failing := f.Count()
	if failing < mostUnsaved && !f.Budget.Full() && (waiting < mostUnsaved || f.State().Oldest < tooOld) {
		return nil
	}
	return fmt.Errorf("the data of %d players couldn't be saved, so nobody else can join until the disk works again", waiting)
}

// load reads a player's file. It may be called from anywhere, but it waits for the disk.
func (f *playerFiles) load(dir, name string) (*playerData, error) {
	path, err := playerPath(dir, name)
	if err != nil {
		return nil, err
	}
	if b, ok := f.Get(path); ok {
		return parsePlayer(path, b)
	}
	if err := f.full(); err != nil {
		return nil, err
	}
	return loadPlayerData(dir, name)
}
