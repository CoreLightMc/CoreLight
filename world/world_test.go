package world

import (
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"corelight/block"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

func TestPaletted(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, kinds := range []uint32{1, 2, 3, 5, 17, 60, 100, 300, 5000} {
		p := NewPaletted(7)
		want := map[int]uint32{}
		for range 20000 {
			x, y, z, v := uint8(r.IntN(16)), uint8(r.IntN(16)), uint8(r.IntN(16)), r.Uint32N(kinds)+7
			p.Set(x, y, z, v)
			want[index(x, y, z)] = v
		}
		p.collect()
		for i := range 4096 {
			w, ok := want[i]
			if !ok {
				w = 7
			}
			if got := p.At(uint8(i>>8), uint8(i&15), uint8(i>>4&15)); got != w {
				t.Fatalf("%d kinds: %d at %d, want %d", kinds, got, i, w)
			}
		}
		if len(p.palette) > int(kinds)+1 {
			t.Fatalf("%d kinds but %d in the palette", kinds, len(p.palette))
		}
	}
}

func same(t *testing.T, pos ChunkPos, a, b *Chunk) {
	t.Helper()
	for i := range a.Subs {
		for j := range 4096 {
			x, y, z := uint8(j>>8), uint8(j&15), uint8(j>>4&15)
			wy := int32(i*16+int(y)) + MinY
			for l := range 2 {
				if a.Block(x, wy, z, l) != b.Block(x, wy, z, l) {
					t.Fatalf("%v: %d %d %d layer %d: %v became %v", pos, x, wy, z, l, a.Block(x, wy, z, l), b.Block(x, wy, z, l))
				}
			}
			if a.Biome(x, wy, z) != b.Biome(x, wy, z) {
				t.Fatalf("%v: biome at %d %d %d", pos, x, wy, z)
			}
		}
	}
	if len(a.Tiles) != len(b.Tiles) || len(a.Entities) != len(b.Entities) || a.Populated != b.Populated {
		t.Fatalf("%v: %d tiles became %d, %d entities %d", pos, len(a.Tiles), len(b.Tiles), len(a.Entities), len(b.Entities))
	}
	for p, tag := range a.Tiles {
		if !nbt.Equal(tag, b.Tiles[p]) {
			t.Fatalf("tile at %v changed", p)
		}
	}
}

func TestNewWorld(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "w")
	s, err := Create(dir, NewLevel("w", "flat", "", 5, BlockPos{1, 70, -3}))
	if err != nil {
		t.Fatal(err)
	}
	c := NewChunk(1)
	c.SetBlock(3, -64, 4, 0, block.Of("bedrock"))
	c.SetBlock(3, 319, 4, 0, block.Of("red_wool"))
	c.SetBlock(5, 60, 4, 0, block.Of("oak_fence"))
	c.SetBlock(5, 60, 4, 1, block.Of("water"))
	c.SetBiome(1, 50, 1, 12)
	p := BlockPos{-16*3 + 3, 61, 16*2 + 4}
	c.Tiles[p] = nbt.NewCompound().SetString("id", "Sign").SetInt("x", int64(p.X)).SetInt("y", int64(p.Y)).SetInt("z", int64(p.Z))
	pos := ChunkPos{-3, 2}
	if err := s.Save(pos, c, true); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = Open(dir); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	back, err := s.Load(pos)
	if err != nil {
		t.Fatal(err)
	}
	same(t, pos, c, back)
	if s.Level.Spawn() != (BlockPos{1, 70, -3}) || back.Highest(3, 4) != 319 || back.Highest(0, 0) != MinY-1 {
		t.Fatal(s.Level.Spawn(), back.Highest(3, 4))
	}
	if _, err := s.Load(ChunkPos{9, 9}); !errors.Is(err, ErrNoChunk) {
		t.Fatal(err)
	}
}

// TestRealMaps loads and saves copies of real maps: MAPS=<folder of copied worlds>.
func TestRealMaps(t *testing.T) {
	dir := os.Getenv("MAPS")
	if dir == "" {
		t.Skip("MAPS isn't set")
	}
	maps, _ := filepath.Glob(filepath.Join(dir, "*", "level.dat"))
	for _, m := range maps {
		t.Run(filepath.Base(filepath.Dir(m)), func(t *testing.T) {
			t.Parallel()
			src, err := Open(filepath.Dir(m))
			if err != nil {
				t.Fatal(err)
			}
			defer src.Close()
			src.Report = func(p string) { t.Log(p) }
			dst, err := Create(filepath.Join(t.TempDir(), "copy"), &Level{src.Level.Tag.Clone()})
			if err != nil {
				t.Fatal(err)
			}
			defer dst.Close()
			chunks := map[ChunkPos]*Chunk{}
			start := time.Now()
			tiles, unknown := 0, 0
			for pos := range src.Chunks() {
				c, err := src.Load(pos)
				if err != nil {
					t.Error(err)
					continue
				}
				if chunks[pos] = c; len(chunks) >= 400 {
					break
				}
				tiles += len(c.Tiles)
				for _, sub := range c.Subs {
					for _, l := range sub.Layers {
						for _, id := range l.palette {
							if block.ID(id) == block.Unknown() {
								unknown++
							}
						}
					}
				}
			}
			took := time.Since(start)
			for pos, c := range chunks {
				if err := dst.Save(pos, c, true); err != nil {
					t.Fatal(err)
				}
				back, err := dst.Load(pos)
				if err != nil {
					t.Fatal(err)
				}
				same(t, pos, c, back)
			}
			g, o := src.Level.Generator()
			t.Logf("%q spawn %v generator %s %q: %d chunks in %v, %d tiles, %d unknown palette entries",
				src.Level.Name(), src.Level.Spawn(), g, o, len(chunks), took.Round(time.Millisecond), tiles, unknown)
		})
	}
}
