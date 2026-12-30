package world

import (
	"corelight/block"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

const (
	// MinY and MaxY are the lowest and highest block of a world (the highest one not included).
	MinY = -64
	MaxY = 320
	// MinSub is the number of the lowest cube of a chunk.
	MinSub = MinY >> 4
	// SubCount is the number of cubes in a chunk.
	SubCount = (MaxY - MinY) >> 4
	// Ocean is the biome used where none is known.
	Ocean = 0
)

// ChunkPos is the position of a chunk, in chunks.
type ChunkPos struct{ X, Z int32 }

// BlockPos is the position of a block.
type BlockPos struct{ X, Y, Z int32 }

// Chunk returns the position of the chunk the block is in.
func (p BlockPos) Chunk() ChunkPos { return ChunkPos{p.X >> 4, p.Z >> 4} }

// Add moves the position.
func (p BlockPos) Add(x, y, z int32) BlockPos { return BlockPos{p.X + x, p.Y + y, p.Z + z} }

// SubChunk is a cube of 16 blocks. Layer 0 holds the blocks, layer 1 the water around them.
type SubChunk struct {
	Layers []*Paletted
	Biomes *Paletted
}

// Chunk is a column of 16x16 blocks.
type Chunk struct {
	Subs      [SubCount]*SubChunk
	Tiles     map[BlockPos]*nbt.Compound // the data of chests, signs, heads, ...
	Entities  []*nbt.Compound            // saved entities that aren't in the world (yet)
	Populated bool

	// BlocksChanged and BiomesChanged tell what has to be saved. OtherChanged is for tiles and entities.
	BlocksChanged, BiomesChanged, OtherChanged bool
	// Stored tells that the disk has the blocks and biomes in today's format. If not, Save writes them even if they haven't
	// changed: a chunk of a flat world isn't saved until there is something else to save in it.
	Stored bool
	// Version goes up with every change, to know when encoded copies of the chunk are out of date.
	Version uint64
}

// NewChunk makes a chunk of air.
func NewChunk(biome uint32) *Chunk {
	c := &Chunk{Tiles: map[BlockPos]*nbt.Compound{}, Populated: true}
	for i := range c.Subs {
		c.Subs[i] = &SubChunk{Biomes: NewPaletted(biome)}
	}
	return c
}

// Block returns the block at a position; x and z count from the chunk's corner.
func (c *Chunk) Block(x uint8, y int32, z uint8, layer int) block.ID {
	if y < MinY || y >= MaxY {
		return block.Air()
	}
	s := c.Subs[(y-MinY)>>4]
	if layer >= len(s.Layers) {
		return block.Air()
	}
	return block.ID(s.Layers[layer].At(x, uint8(y&15), z))
}

// SetBlock changes the block at a position; x and z count from the chunk's corner.
func (c *Chunk) SetBlock(x uint8, y int32, z uint8, layer int, id block.ID) {
	if y < MinY || y >= MaxY || layer < 0 || layer > 1 {
		return
	}
	s := c.Subs[(y-MinY)>>4]
	for layer >= len(s.Layers) {
		if id == block.Air() {
			return
		}
		s.Layers = append(s.Layers, NewPaletted(uint32(block.Air())))
	}
	s.Layers[layer].Set(x, uint8(y&15), z, uint32(id))
	c.BlocksChanged = true
	c.Version++
}

// Biome returns the biome at a position.
func (c *Chunk) Biome(x uint8, y int32, z uint8) uint32 {
	y = max(MinY, min(MaxY-1, y))
	return c.Subs[(y-MinY)>>4].Biomes.At(x, uint8(y&15), z)
}

// SetBiome changes the biome at a position.
func (c *Chunk) SetBiome(x uint8, y int32, z uint8, biome uint32) {
	if y >= MinY && y < MaxY {
		c.Subs[(y-MinY)>>4].Biomes.Set(x, uint8(y&15), z, biome)
		c.BiomesChanged = true
		c.Version++
	}
}

// Highest returns the height of the highest block that isn't air, or MinY-1.
func (c *Chunk) Highest(x, z uint8) int32 {
	for i := SubCount - 1; i >= 0; i-- {
		s := c.Subs[i]
		if len(s.Layers) == 0 {
			continue
		}
		for y := 15; y >= 0; y-- {
			if s.Layers[0].At(x, uint8(y), z) != uint32(block.Air()) {
				return int32(i*16+y) + MinY
			}
		}
	}
	return MinY - 1
}

// Empty reports whether the cube has only air.
func (s *SubChunk) Empty() bool {
	for _, l := range s.Layers {
		if v, only := l.Only(); !only || v != uint32(block.Air()) {
			return false
		}
	}
	return true
}

// Changed reports whether the chunk has to be saved.
func (c *Chunk) Changed() bool { return c.BlocksChanged || c.BiomesChanged || c.OtherChanged }

// Blocks is a copy of the blocks alone, without what is in them, and with the same Version.
func (c *Chunk) Blocks() *Chunk {
	n := &Chunk{Populated: c.Populated, Version: c.Version}
	for i, s := range c.Subs {
		n.Subs[i] = &SubChunk{}
		for _, l := range s.Layers {
			n.Subs[i].Layers = append(n.Subs[i].Layers, l.Clone())
		}
	}
	return n
}

// Clone copies the chunk, for work outside the server's main loop.
func (c *Chunk) Clone() *Chunk {
	n := *c
	n.Tiles = make(map[BlockPos]*nbt.Compound, len(c.Tiles))
	for p, t := range c.Tiles {
		n.Tiles[p] = t.Clone()
	}
	n.Entities = nil
	for _, e := range c.Entities {
		n.Entities = append(n.Entities, e.Clone())
	}
	for i, s := range c.Subs {
		m := &SubChunk{Biomes: s.Biomes.Clone()}
		for _, l := range s.Layers {
			m.Layers = append(m.Layers, l.Clone())
		}
		n.Subs[i] = m
	}
	return &n
}
