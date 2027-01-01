package server

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"corelight/world"
)

// journal makes the files of players and the worlds one. What a player has is written into the world first, in one go with the
// chunks that they have exchanged items with, and only then into their own file. If the process dies in between, the world still
// has the newer one, and it's brought back when the world is opened. When the file is written, the note in the world is removed.
type journal struct {
	making sync.Mutex // for id
	id     string     // of these players, because worlds are copied to other servers
	path   string     // of the file with the id

	mu    sync.Mutex
	notes map[string][]note // by the path of the player's file
}

type note struct {
	w     *World
	name  string
	saved int64 // see savedTag
}

// savedTag is the time of the saving in a player's data. It always grows.
const savedTag = "CoreLightSaved"

// open reads the id, if there is one.
func (j *journal) open(dir string) error {
	j.path = filepath.Join(dir, "players", ".id")
	b, err := os.ReadFile(j.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(b) == 32 {
		j.id = string(b)
	}
	return nil
}

// mark returns the id. The first time it's made, which waits for the disk.
func (j *journal) mark() (string, error) {
	j.making.Lock()
	defer j.making.Unlock()
	if j.id != "" {
		return j.id, nil
	}
	b := make([]byte, 16)
	rand.Read(b)
	id := hex.EncodeToString(b)
	if err := os.MkdirAll(filepath.Dir(j.path), 0o755); err != nil {
		return "", err
	}
	if err := writeSafe(j.path, []byte(id)); err != nil {
		return "", err
	}
	j.id = id
	return id, nil
}

// add is called when a player is going to be noted in a world.
func (j *journal) add(w *World, path, name string, saved int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(w.settled, name)
	for i, n := range j.notes[path] {
		if n.w == w {
			j.notes[path][i].saved = saved
			return
		}
	}
	if j.notes == nil {
		j.notes = map[string][]note{}
	}
	j.notes[path] = append(j.notes[path], note{w, name, saved})
	w.notes.Add(1)
}

// written is called when a player's file is on the disk.
func (j *journal) written(path string, data []byte) {
	j.mu.Lock()
	n := len(j.notes[path])
	j.mu.Unlock()
	if n == 0 {
		return
	}
	d, err := parsePlayer(path, data)
	if err != nil {
		return
	}
	saved := d.tag.GetLong(savedTag)
	j.mu.Lock()
	defer j.mu.Unlock()
	var rest []note
	for _, n := range j.notes[path] {
		if n.saved > saved {
			rest = append(rest, n)
			continue
		}
		if n.w.settled == nil {
			n.w.settled = map[string]struct{}{}
		}
		n.w.settled[n.name] = struct{}{}
		n.w.notes.Done()
	}
	if j.notes[path] = rest; rest == nil {
		delete(j.notes, path)
	}
}

// clean adds the removal of notes that aren't needed any more. If the batch can't be written, they stay, which does no harm.
func (j *journal) clean(w *World, b *world.Batch) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for name := range w.settled {
		b.Forget(name)
	}
	clear(w.settled)
}

// recover brings back what players had when the process died.
func (s *Server) recover(w *World) {
	all, err := w.storage.Players()
	if err != nil {
		s.Log.Error("can't look for players who weren't saved", "world", w.folder, "err", err)
	}
	if len(all) == 0 {
		return
	}
	b := &world.Batch{}
	for name, data := range all {
		if s.bringBack(w, name, data) {
			s.Log.Info("the last things of a player were only in the world; they are saved now", "player", name, "world", w.folder)
		} else {
			b.Forget(name)
		}
	}
	if b.Len() > 0 && !w.ReadOnly() {
		w.write("removing notes about players", func() error { return w.storage.Write(b, false) })
	}
}

// bringBack returns false if the note is of no use.
func (s *Server) bringBack(w *World, name string, data []byte) bool {
	path, err := playerPath(s.Path, name)
	s.journal.making.Lock()
	id := s.journal.id
	s.journal.making.Unlock()
	data, mine := bytes.CutPrefix(data, []byte(id))
	if err != nil || !mine || id == "" {
		return false
	}
	d, err := parsePlayer(path, data)
	if err != nil {
		return false
	}
	s.mu.RLock()
	_, here := s.players[name]
	s.mu.RUnlock()
	if here { // the world was loaded late, and what they have now counts
		return false
	}
	saved := d.tag.GetLong(savedTag)
	var old *playerData
	if b, ok := s.files.Get(path); ok {
		old, err = parsePlayer(path, b)
	} else {
		old, err = loadPlayerData(s.Path, name)
	}
	if err == nil && old.tag.GetLong(savedTag) >= saved {
		return false
	}
	s.journal.add(w, path, name, saved)
	s.files.Put(path, data)
	return true
}
