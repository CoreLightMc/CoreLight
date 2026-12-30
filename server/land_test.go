package server

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strconv"
	"sync"
	"testing"

	"corelight/world"
)

// landHash is a fingerprint of all blocks and biomes in some places of a world, by their names.
func landHash(g generator, areas, size int32) string {
	h := sha256.New()
	names := map[uint32]string{}
	for a := range areas {
		for x := range size {
			for z := range size {
				c := g.chunk(world.ChunkPos{X: a*37 - 60 + x, Z: a*-53 + 40 + z})
				for bx := range uint8(16) {
					for bz := range uint8(16) {
						for y := int32(world.MinY); y < world.MaxY; y++ {
							id := c.Block(bx, y, bz, 0)
							n, ok := names[uint32(id)]
							if !ok {
								n = id.String()
								names[uint32(id)] = n
							}
							io.WriteString(h, n)
							h.Write([]byte{byte(c.Biome(bx, y, bz))})
						}
					}
				}
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// The land of a seed must never change: chunks that are made later have to fit those that are saved already.
func TestLandStaysTheSame(t *testing.T) {
	type world struct {
		kind string
		seed int64
	}
	want := map[world]string{
		{"normal", 1}:            "3a610dec4f27afe7",
		{"normal", -98765432123}: "0b696532e3ebeb98",
		{"normal", 12345}:        "1be81c200f096df6",
		{"nether", 1}:            "376f5ad5bc1d1f0f",
		{"nether", 777}:          "99c0f1c0c1e1bffd",
	}
	areas, size := int32(6), int32(2)
	if n, _ := strconv.Atoi(os.Getenv("LAND_SIZE")); n > 0 { // for a thorough comparison of two versions
		size, want = int32(n), nil
	}
	var wg sync.WaitGroup
	for _, w := range []world{{"normal", 1}, {"normal", -98765432123}, {"normal", 12345}, {"nether", 1}, {"nether", 777}} {
		wg.Go(func() {
			g, err := newGenerator(w.kind, "", w.seed)
			if err != nil {
				t.Error(err)
				return
			}
			if got := landHash(g, areas, size); want == nil {
				t.Logf("LAND %s %d %v %s", w.kind, w.seed, g.spawn(), got)
			} else if got != want[w] {
				t.Errorf("%s %d is different: %s instead of %s", w.kind, w.seed, got, want[w])
			}
		})
	}
	wg.Wait()
}
