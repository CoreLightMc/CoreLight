package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"corelight/block"
	"corelight/gamedata"
	"corelight/item"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// Packets that are the same for all players, made once.

func networkCompound(name string) *types.CacheableNbt {
	c, _, err := nbt.ReadCompound(gamedata.Read(name), nbt.Network)
	if err != nil {
		panic(fmt.Errorf("%s: %w", name, err))
	}
	n := types.NewCacheableNbt(c)
	n.GetEncodedNbt() // fill the cache now, as several goroutines use it later
	return n
}

var actorIdentifiers = sync.OnceValue(func() packet.Packet {
	return packet.AvailableActorIdentifiersPacket_Create(networkCompound("entity_identifiers.nbt"))
})

var jigsawStructures = sync.OnceValue(func() packet.Packet {
	return packet.JigsawStructureDataPacket_Create(networkCompound("jigsaw_structures_data.nbt"))
})

var legacyBiomes = sync.OnceValue(func() packet.Packet {
	return packet.BiomeDefinitionListPacket_CreateLegacy(networkCompound("biome_definitions.nbt"))
})

var biomes = sync.OnceValue(func() packet.Packet {
	var defs map[string]struct {
		ID, Depth, Scale, Temperature, Downfall, FoliageSnow           float64
		AshDensity, WhiteAshDensity, RedSporeDensity, BlueSporeDensity float64
		MapWaterColour                                                 struct{ R, G, B, A uint8 }
		Rain                                                           bool
		Tags                                                           []string
	}
	gamedata.JSON("biome_definitions.json", &defs)
	var strings []string
	index := map[string]int64{}
	add := func(s string) int64 {
		i, ok := index[s]
		if !ok {
			i = int64(len(strings))
			index[s] = i
			strings = append(strings, s)
		}
		return i
	}
	var data []*types.BiomeDefinitionData
	for _, name := range sorted(defs) {
		d := defs[name]
		n := add(name)
		var tags *[]int64
		if len(d.Tags) > 0 {
			t := make([]int64, len(d.Tags))
			for i, s := range d.Tags {
				t[i] = add(s)
			}
			tags = &t
		}
		w := d.MapWaterColour
		data = append(data, types.NewBiomeDefinitionData(n, int64(d.ID), d.Temperature, d.Downfall, d.RedSporeDensity, d.BlueSporeDensity,
			d.AshDensity, d.WhiteAshDensity, d.FoliageSnow, d.Depth, d.Scale, types.Color{R: w.R, G: w.G, B: w.B, A: w.A}, d.Rain, tags, nil))
	}
	return packet.BiomeDefinitionListPacket_Create(data, strings)
})

var voxelShapes = sync.OnceValue(func() packet.Packet {
	var v struct {
		NameMap map[string]int64 `json:"nameMap"`
		Shapes  []struct {
			Cells struct {
				XSize, YSize, ZSize int64
				Storage             []int64
			}
			X, Y, Z []float64
		} `json:"shapes"`
	}
	gamedata.JSON("voxel_shapes.json", &v)
	var shapes []*types.SerializableVoxelShape
	for _, s := range v.Shapes {
		shapes = append(shapes, types.NewSerializableVoxelShape(
			types.NewSerializableVoxelCells(s.Cells.XSize, s.Cells.YSize, s.Cells.ZSize, s.Cells.Storage), s.X, s.Y, s.Z))
	}
	return packet.VoxelShapesPacket_Create(shapes, v.NameMap, 0)
})

var itemTables sync.Map // *item.Version -> []*types.ItemTypeEntry

func itemTable(proto int64) []*types.ItemTypeEntry {
	v := item.ForProtocol(int32(proto))
	if t, ok := itemTables.Load(v); ok {
		return t.([]*types.ItemTypeEntry)
	}
	out := make([]*types.ItemTypeEntry, 0, len(v.Entries))
	for _, e := range v.Entries {
		n := types.NewCacheableNbt(e.Components)
		n.GetEncodedNbt()
		out = append(out, types.NewItemTypeEntry(e.Name, int64(e.ID), e.ComponentBased, int64(e.Version), n))
	}
	t, _ := itemTables.LoadOrStore(v, out)
	return t.([]*types.ItemTypeEntry)
}

var allBlockProperties sync.Map // protocol -> []*types.BlockPaletteEntry

// blockProperties describes the blocks that the client doesn't know by itself.
func blockProperties(proto int64) []*types.BlockPaletteEntry {
	if t, ok := allBlockProperties.Load(proto); ok {
		return t.([]*types.BlockPaletteEntry)
	}
	out := slices.Clone(gameBlockProperties(proto))
	for _, d := range block.Describe(int32(proto)) {
		n := types.NewCacheableNbt(d.Properties)
		n.GetEncodedNbt()
		out = append(out, types.NewBlockPaletteEntry(d.Name, n))
	}
	t, _ := allBlockProperties.LoadOrStore(proto, out)
	return t.([]*types.BlockPaletteEntry)
}

var dataDrivenBlocks sync.Map // file -> []*types.BlockPaletteEntry

func gameBlockProperties(proto int64) []*types.BlockPaletteEntry {
	file, ok := gamedata.ForProtocol(int32(proto)).BlockProperties()
	if !ok {
		return nil
	}
	if t, ok := dataDrivenBlocks.Load(file); ok {
		return t.([]*types.BlockPaletteEntry)
	}
	root := networkCompound(file).GetRoot().(*nbt.Compound)
	var out []*types.BlockPaletteEntry
	for _, t := range root.GetListTag("blockPalette").Values {
		c := t.(*nbt.Compound)
		n := types.NewCacheableNbt(c.GetCompoundTag("states"))
		n.GetEncodedNbt()
		out = append(out, types.NewBlockPaletteEntry(c.GetString("name"), n))
	}
	dataDrivenBlocks.Store(file, out)
	return out
}

func sorted[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func toJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
