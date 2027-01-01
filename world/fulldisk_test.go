package world

import (
	"errors"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/df-mc/goleveldb/leveldb"
	"github.com/df-mc/goleveldb/leveldb/storage"
)

// fullDisk has no more room while full is set.
type fullDisk struct {
	storage.Storage
	full     atomic.Bool
	surprise atomic.Bool // it looked as if there was room
}

type fullFile struct {
	storage.Writer
	d *fullDisk
}

func (d *fullDisk) Create(fd storage.FileDesc) (storage.Writer, error) {
	w, err := d.Storage.Create(fd) // the name still fits
	return &fullFile{w, d}, err
}

func (f *fullFile) Write(b []byte) (int, error) {
	if f.d.full.Load() {
		n, _ := f.Writer.Write(b[:len(b)/2])
		return n, syscall.ENOSPC
	}
	return f.Writer.Write(b)
}

// When a disk was full and has room again, the world is saved again, and what was written before is still there.
func TestFullDisk(t *testing.T) {
	files, err := storage.OpenFile(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	d := &fullDisk{Storage: files}
	open := func() *Storage {
		s := &Storage{}
		s.open = func(readOnly bool) (*leveldb.DB, error) {
			o := options()
			o.ReadOnly = readOnly
			return leveldb.Open(d, o)
		}
		s.probe = func() error {
			if d.full.Load() && !d.surprise.Load() {
				return syscall.ENOSPC
			}
			return nil
		}
		db, err := s.open(false)
		if err != nil {
			t.Fatal(err)
		}
		s.db = db
		return s
	}
	s := open()
	note := func(name string) error {
		b := &Batch{}
		b.Player(name, []byte(name+"'s things"))
		return s.Write(b, name == "synced")
	}
	for round, before := range []string{"", "a", "b"} { // also when nothing has been written yet
		if before != "" {
			if err := note(before); err != nil {
				t.Fatal(round, err)
			}
		}
		d.full.Store(true)
		for try := range 4 {
			if err := note("lost"); !errors.Is(err, syscall.ENOSPC) {
				t.Errorf("round %d: writing to a full disk: %v", round, err)
			}
			if got, err := s.Players(); err != nil || before != "" && string(got[before]) != before+"'s things" {
				t.Errorf("round %d: reading while the disk is full: %q %v", round, got, err)
			}
			if try > 0 {
				d.surprise.Store(try == 2)
				s.tried = time.Time{} // instead of waiting for a second
			}
		}
		d.surprise.Store(false)
		d.full.Store(false)
		begin := time.Now() // the database looks by itself every few seconds
		for err := note("after"); err != nil; err = note("after") {
			if time.Since(begin) > 20*time.Second {
				t.Fatalf("round %d: the disk has room again, but: %v", round, err)
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Logf("round %d: written again after %v", round, time.Since(begin).Round(time.Millisecond))
	}
	if err := note("synced"); err != nil {
		t.Error(err)
	}
	check := func(when string) {
		t.Helper()
		got, err := s.Players()
		if err != nil || len(got) != 4 || string(got["a"]) != "a's things" || string(got["after"]) != "after's things" {
			t.Errorf("%s: %q %v", when, got, err)
		}
	}
	check("before closing")
	if err := s.Close(); err != nil {
		t.Error(err)
	}
	s = open()
	check("opened again")
	s.Close()
}
