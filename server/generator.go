package server

import (
	"fmt"
	"strconv"
	"strings"

	"corelight/block"
	"corelight/world"
)

// generator makes the land of chunks that aren't saved yet. It's used by several goroutines at once.
type generator interface {
	chunk(world.ChunkPos) *world.Chunk
	spawn() world.BlockPos
}

// WorldTypes are the kinds of land that can be made.
func WorldTypes() []string { return []string{"normal", "flat", "void", "nether"} }

func newGenerator(kind, options string, seed int64) (generator, error) {
	switch strings.ToLower(kind) {
	case "normal", "default":
		return newNormal(seed), nil
	case "nether", "hell":
		return newNether(seed), nil
	case "flat":
		return newFlat(options)
	case "void":
		return voidGenerator{}, nil
	}
	return nil, fmt.Errorf("the world type %q isn't supported yet", kind)
}

type voidGenerator struct{}

func (voidGenerator) chunk(world.ChunkPos) *world.Chunk {
	c := world.NewChunk(1)
	c.Populated = true
	return c
}
func (voidGenerator) spawn() world.BlockPos { return world.BlockPos{X: 0, Y: 64, Z: 0} }

// flat is made from a preset like PocketMine's: "2;bedrock,2xdirt,grass;1;".
type flat struct {
	layers []block.ID
	biome  uint32
}

func newFlat(preset string) (*flat, error) {
	if strings.TrimSpace(preset) == "" {
		preset = "2;bedrock,2xdirt,grass;1;"
	}
	parts := strings.Split(preset, ";")
	if len(parts) < 2 {
		return nil, fmt.Errorf("invalid flat world %q", preset)
	}
	f := &flat{biome: 1}
	for _, l := range strings.Split(parts[1], ",") {
		n := 1
		if a, b, ok := strings.Cut(l, "x"); ok {
			if v, err := strconv.Atoi(strings.TrimSpace(a)); err == nil {
				n, l = v, b
			}
		}
		name := strings.TrimPrefix(strings.TrimSpace(l), "minecraft:")
		if name == "grass" {
			name = "grass_block"
		}
		t, ok := block.Lookup("minecraft:" + name)
		if !ok || n < 0 || len(f.layers)+n > world.MaxY {
			return nil, fmt.Errorf("invalid layer %q in the flat world", l)
		}
		for range n {
			f.layers = append(f.layers, block.Of(t.Name))
		}
	}
	if len(parts) > 2 {
		if v, err := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 16); err == nil {
			f.biome = uint32(v)
		}
	}
	return f, nil
}

func (f *flat) chunk(world.ChunkPos) *world.Chunk {
	c := world.NewChunk(f.biome)
	for y, id := range f.layers {
		for x := range uint8(16) {
			for z := range uint8(16) {
				c.SetBlock(x, int32(y), z, 0, id)
			}
		}
	}
	c.Populated = true
	c.BlocksChanged, c.BiomesChanged = false, false // it can be made again, so it needn't be saved
	return c
}

func (f *flat) spawn() world.BlockPos { return world.BlockPos{X: 0, Y: int32(len(f.layers)), Z: 0} }
