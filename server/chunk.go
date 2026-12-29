package server

import (
	"encoding/binary"
	"sync"

	"corelight/block"
	"corelight/gamedata"
	"corelight/network"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

var knownBiomes = sync.OnceValue(func() map[uint32]bool {
	var ids map[string]uint32
	gamedata.JSON("biome_id_map.json", &ids)
	out := make(map[uint32]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
})

func appendLayer(b []byte, p *world.Paletted, id func(uint32) int64) []byte {
	bits, words, palette := p.Data()
	b = append(b, bits<<1|1)
	for _, w := range words {
		b = binary.LittleEndian.AppendUint32(b, w)
	}
	if bits != 0 {
		b = binary.AppendVarint(b, int64(len(palette)))
	}
	for _, v := range palette {
		b = binary.AppendVarint(b, id(v))
	}
	return b
}

// tileTags are the tags of saved tiles that the client doesn't need. Showing what is in a chest would help cheaters.
var hiddenTileTags = []string{"Items", "Lock", "LootTable", "LootTableSeed", "Command", "LastOutput", "PMMPDataVersion"}

// encodeChunk makes a chunk ready for one version. c must not be in use by others.
func encodeChunk(pos world.ChunkPos, c *world.Chunk, proto int64, comp network.Compression) ([]byte, error) {
	return network.Batch(proto, comp, chunkPacket(pos, c, proto))
}

func chunkPacket(pos world.ChunkPos, c *world.Chunk, proto int64) packet.Packet {
	palette := block.ForProtocol(int32(proto))
	count := 0
	for i, s := range c.Subs {
		if !s.Empty() {
			count = i + 1
		}
	}
	var b []byte
	for _, s := range c.Subs[:count] {
		b = append(b, 8, byte(len(s.Layers)))
		for _, l := range s.Layers {
			b = appendLayer(b, l, func(v uint32) int64 { return int64(int32(palette.Network(block.ID(v)))) })
		}
	}
	known := knownBiomes()
	for _, s := range c.Subs {
		b = appendLayer(b, s.Biomes, func(v uint32) int64 {
			if !known[v] {
				v = world.Ocean
			}
			return int64(v)
		})
	}
	b = append(b, 0) // border blocks
	for _, t := range c.Tiles {
		b = nbt.Append(b, publicTile(t, proto), nbt.Network)
	}
	return packet.LevelChunkPacket_Create(
		types.NewChunkPosition(int64(pos.X), int64(pos.Z)), types.DimensionIds_OVERWORLD, int64(count), nil, false, nil, string(b), false)
}

// chunkOffsets returns the chunks around a player within a radius, nearest first.
var chunkOffsets = func() func(int) []world.ChunkPos {
	var mu sync.Mutex
	cache := map[int][]world.ChunkPos{}
	return func(radius int) []world.ChunkPos {
		mu.Lock()
		defer mu.Unlock()
		if o, ok := cache[radius]; ok {
			return o
		}
		var out []world.ChunkPos
		for r := range radius {
			for x := -radius; x <= radius; x++ {
				for z := -radius; z <= radius; z++ {
					if d := x*x + z*z; d >= r*r && d < (r+1)*(r+1) {
						out = append(out, world.ChunkPos{X: int32(x), Z: int32(z)})
					}
				}
			}
		}
		cache[radius] = out
		return out
	}
}()
