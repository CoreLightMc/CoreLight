package computer

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFacts(t *testing.T) {
	if b := Boot(); b == "" || b != Boot() {
		t.Error("start of the computer:", b)
	}
	if n := FreeDisk(t.TempDir()); n < 1<<20 || n > 1<<60 {
		t.Error("free space:", n)
	}
	if n := FreeDisk(filepath.Join(t.TempDir(), "nowhere")); n != -1 {
		t.Error("free space nowhere:", n)
	}
}

func TestHold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	open := func() *os.File {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	a, b := open(), open()
	if err := Hold(a); err != nil {
		t.Fatal(err)
	}
	if err := Hold(b); !errors.Is(err, ErrHeld) {
		t.Fatal(err)
	}
	if _, err := a.WriteString("hello"); err != nil {
		t.Fatal(err)
	}
	if text, err := os.ReadFile(path); string(text) != "hello" {
		t.Fatal(string(text), err)
	}
	a.Close()
	if err := Hold(b); err != nil {
		t.Fatal(err)
	}
}
