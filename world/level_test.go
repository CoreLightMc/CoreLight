package world

import (
	"sync"
	"testing"
)

// A world is saved while others ask for its spawn, seed or generator.
func TestLevelFromEverywhere(t *testing.T) {
	l := NewLevel("a", "flat", "", 5, BlockPos{X: 1, Y: 2, Z: 3})
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			for i := range int64(5000) {
				l.SetTime(i)
				l.SetDifficulty(int(i % 4))
				l.Encode()
			}
		})
		all.Go(func() {
			for range 50000 {
				if kind, _ := l.Generator(); l.Spawn() != (BlockPos{X: 1, Y: 2, Z: 3}) || l.Seed() != 5 || l.Name() != "a" || kind != "flat" || l.Difficulty() > 3 || l.Time() < 0 {
					t.Error("wrong settings")
					return
				}
			}
		})
	}
	all.Wait()
}
