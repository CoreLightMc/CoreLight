package world

import (
	"os"
	"path/filepath"
	"testing"
)

// The database leaves out what is damaged and goes on without a word. Somebody must tell.
func TestLost(t *testing.T) {
	for name, c := range map[string]struct {
		damage func(b []byte) []byte
		lost   bool
	}{
		"nothing":      {func(b []byte) []byte { return b }, false},
		"a wrong byte": {func(b []byte) []byte { b[len(b)/2] ^= 0xff; return b }, true},
		"random":       {func(b []byte) []byte { clear(b[:len(b)/2]); b[6] = 0x9e; return b }, true},
		"unfinished":   {func(b []byte) []byte { return b[:len(b)-20] }, false}, // the program was ended while it wrote
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "w")
			s, err := Create(dir, NewLevel("w", "void", "", 1, BlockPos{}))
			if err != nil {
				t.Fatal(err)
			}
			for i := range 20 {
				var b Batch
				b.Player("steve", make([]byte, 100+i))
				if err := s.Write(&b, false); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			logs, _ := filepath.Glob(filepath.Join(dir, "db", "*.log"))
			n := 0
			for _, l := range logs {
				b, err := os.ReadFile(l)
				if err != nil {
					t.Fatal(err)
				}
				if len(b) > 0 {
					n++
					if err := os.WriteFile(l, c.damage(b), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			if n == 0 {
				t.Fatal("nothing to damage")
			}
			for _, want := range []bool{c.lost, false} { // it's told once
				s, err = Open(dir)
				if err != nil {
					t.Fatal(err)
				}
				s.Close()
				if s.Lost != want {
					b, _ := os.ReadFile(filepath.Join(dir, "db", "LOG"))
					t.Fatalf("lost is %v\n%s", s.Lost, b)
				}
			}
		})
	}
}
