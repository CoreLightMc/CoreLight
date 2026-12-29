package server

import (
	"errors"
	"image/color"
	"math"
	"math/rand/v2"
	"strings"
	"sync"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

const (
	mapSize    = 128
	mapStripes = 16 // a map is drawn in so many parts, one after the other
)

// Map is a picture of a part of a world, that players hold in their hands or hang on a wall. All methods work from everywhere.
type Map struct {
	id    int64
	w     *World
	scale int // one point is 1<<scale blocks wide
	x, z  int32

	mu      sync.Mutex
	locked  bool
	pixels  [mapSize * mapSize]uint32 // red, green, blue and opacity, from the highest byte
	changed bool
	viewers map[*Player]struct{}
}

func newMap(w *World, x, z int32, scale int) *Map {
	return &Map{id: rand.Int64N(math.MaxInt64-1) + 1, w: w, scale: min(max(scale, 0), 4), x: x, z: z, viewers: map[*Player]struct{}{}}
}

// mapCenter is the middle of the map that has a place on it. Maps don't overlap.
func mapCenter(v float64, scale int) int32 {
	size := float64(int(mapSize) << scale)
	return int32(math.Floor((v+64)/size)*size + size/2 - 64)
}

// NewMap makes an empty map of the land around a place. Its scale goes from 0, one block for a point, to 4, 16 blocks.
// It's drawn while players carry it around, or by a plugin with Draw.
func (w *World) NewMap(at Vec3, scale int) *Map {
	scale = min(max(scale, 0), 4)
	m := newMap(w, mapCenter(at.X, scale), mapCenter(at.Z, scale), scale)
	m.changed = true
	w.s.maps.Store(m.id, m)
	return m
}

// ID is the number that the game knows the map by.
func (m *Map) ID() int64 { return m.id }

// Item is the map as an item.
func (m *Map) Item() item.Stack {
	s := item.Must("filled_map", 1).WithTag("map_uuid", nbt.Long(m.id)).WithTag("map_scale", nbt.Int(m.scale)).WithTag("map_is_init", nbt.Byte(1))
	return s.WithTag("CoreLightWorld", nbt.String(m.w.Name()))
}

// Draw paints the map: f gives the colour of each of the 128x128 points, counted from the top left. Afterwards the land doesn't
// change it any more.
func (m *Map) Draw(f func(x, y int) color.RGBA) {
	m.mu.Lock()
	for i := range m.pixels {
		c := f(i%mapSize, i/mapSize)
		m.pixels[i] = uint32(c.R)<<24 | uint32(c.G)<<16 | uint32(c.B)<<8 | uint32(c.A)
	}
	m.locked, m.changed = true, true
	m.mu.Unlock()
	m.show(0, mapSize)
}

func (m *Map) packet(from, width int) *packet.ClientboundMapItemDataPacket {
	rows := make([][]types.Color, mapSize)
	for y := range rows {
		rows[y] = make([]types.Color, width)
		for x := range width {
			c := m.pixels[y*mapSize+from+x]
			rows[y][x] = types.Color{R: uint8(c >> 24), G: uint8(c >> 16), B: uint8(c >> 8), A: uint8(c)}
		}
	}
	pk := packet.NewClientboundMapItemDataPacket()
	pk.MapId, pk.IsLocked, pk.Scale = m.id, m.locked, new(int64(m.scale))
	pk.Origin = types.NewBlockPosition(int64(m.x), 0, int64(m.z))
	pk.XOffset, pk.YOffset, pk.Colors = new(int64(from)), new(int64(0)), types.NewMapImage(rows)
	return pk
}

// show sends some columns of the map to those who have seen it.
func (m *Map) show(from, width int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var to []*Player
	for p := range m.viewers {
		if p.closed.Load() {
			delete(m.viewers, p)
		} else {
			to = append(to, p)
		}
	}
	if len(to) > 0 {
		m.w.s.send(to, m.packet(from, width))
	}
}

// ---- keeping them

func (m *Map) encode() []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw := make(nbt.ByteArray, 0, len(m.pixels)*4)
	for _, c := range m.pixels {
		raw = append(raw, byte(c>>24), byte(c>>16), byte(c>>8), byte(c))
	}
	t := nbt.NewCompound().SetLong("mapId", m.id).SetLong("parentMapId", -1).SetByte("dimension", number(m.w.Nether())).SetByte("scale", int64(m.scale)).
		SetByte("mapLocked", number(m.locked)).SetByte("fullyExplored", 0).SetByte("unlimitedTracking", 0).SetShort("width", mapSize).SetShort("height", mapSize).
		SetInt("xCenter", int64(m.x)).SetInt("zCenter", int64(m.z)).SetTag("decorations", nbt.NewList()).SetTag("colors", raw)
	return nbt.Append(nil, t, nbt.LittleEndian)
}

func decodeMap(w *World, id int64, b []byte) *Map {
	t, _, err := nbt.ReadCompound(b, nbt.LittleEndian)
	raw, ok := t.Get("colors").(nbt.ByteArray)
	if err != nil || !ok || len(raw) != mapSize*mapSize*4 {
		return nil
	}
	m := newMap(w, int32(t.GetInt("xCenter")), int32(t.GetInt("zCenter")), int(t.GetByte("scale")))
	m.id, m.locked = id, t.GetByte("mapLocked") != 0
	for i := range m.pixels {
		m.pixels[i] = uint32(raw[4*i])<<24 | uint32(raw[4*i+1])<<16 | uint32(raw[4*i+2])<<8 | uint32(raw[4*i+3])
	}
	return m
}

// saveMaps writes the maps of a world. closing also forgets them.
func (w *World) saveMaps(closing bool) {
	w.s.maps.Range(func(k, v any) bool {
		m := v.(*Map)
		if m.w != w {
			return true
		}
		if closing {
			w.s.maps.Delete(k)
		}
		m.mu.Lock()
		changed := m.changed
		m.changed = false
		m.mu.Unlock()
		if changed && !w.ReadOnly() {
			w.write(func() {
				if err := w.storage.SaveMap(m.id, m.encode()); err != nil {
					w.s.Log.Error("a map couldn't be saved", "world", w.folder, "err", err)
				}
			})
		}
		return true
	})
}

// findMap looks for a map among those in memory, and then in the files of the player's world and the one named. f is called for the player,
// later, if there is such a map.
func (p *Player) findMap(id int64, in string, f func(*Map)) {
	s := p.s
	if v, ok := s.maps.Load(id); ok {
		f(v.(*Map))
		return
	}
	worlds := []*World{p.loc.World}
	if w := s.World(in); w != nil && w != worlds[0] {
		worlds = append(worlds, w)
	}
	for _, w := range worlds {
		w.Do(func() { // so that the world isn't closed meanwhile
			if w.s.disk.waiting() > 1024 {
				return // the disk is far behind; the player's client asks again
			}
			w.disk.Add(1)
			w.s.disk.add(soon, func() {
				defer w.disk.Done()
				b, err := w.storage.Map(id)
				if err != nil || b == nil {
					return
				}
				if m := decodeMap(w, id, b); m != nil {
					v, _ := s.maps.LoadOrStore(id, m)
					p.Do(func() { f(v.(*Map)) })
				}
			})
		})
	}
}

func mapID(s item.Stack) int64 {
	if s.Name != "minecraft:filled_map" || s.Empty() {
		return 0
	}
	return s.NBT.GetLong("map_uuid")
}

// wantsMap answers a client that has seen a map it doesn't know.
func (p *Player) wantsMap(id int64) {
	in := ""
	for _, s := range []item.Stack{p.HeldItem(), p.offHand.Item(0)} {
		if mapID(s) == id {
			in = mapWorld(s)
		}
	}
	p.findMap(id, in, func(m *Map) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.viewers[p] = struct{}{}
		p.Send(m.packet(0, mapSize))
	})
}

// ---- drawing

// tickMaps draws the maps in the player's hands.
func (p *Player) tickMaps() {
	if p.now%4 != 0 {
		return
	}
	for i, s := range []item.Stack{p.HeldItem(), p.offHand.Item(0)} {
		id := mapID(s)
		if id == 0 || i == 1 && id == mapID(p.HeldItem()) {
			continue
		}
		v, ok := p.s.maps.Load(id)
		if !ok {
			if p.now%40 == 0 {
				p.findMap(id, mapWorld(s), func(*Map) {})
			}
			continue
		}
		m := v.(*Map)
		if m.w != p.loc.World {
			continue
		}
		stripe := int(p.now/4) % mapStripes
		if m.look(p.loc.Pos, stripe) {
			m.show(stripe*(mapSize/mapStripes), mapSize/mapStripes)
		}
		if p.now%8 == 0 && s.NBT.GetByte("map_display_players") != 0 {
			p.Send(m.markers(p))
		}
	}
}

// markers are the arrows for the players on a map.
func (m *Map) markers(p *Player) packet.Packet {
	pk := packet.NewClientboundMapItemDataPacket()
	pk.MapId, pk.IsLocked, pk.Scale, pk.Origin = m.id, m.locked, new(int64(m.scale)), types.NewBlockPosition(int64(m.x), 0, int64(m.z))
	things, marks := []*types.MapTrackedObject{}, []*types.MapDecoration{}
	for _, o := range m.w.here() {
		x, z := (o.loc.Pos.X-float64(m.x))*2/float64(int(1)<<m.scale), (o.loc.Pos.Z-float64(m.z))*2/float64(int(1)<<m.scale)
		icon := int64(0)
		if x < -128 || x > 127 || z < -128 || z > 127 {
			if o != p {
				continue
			}
			icon, x, z = 6, min(max(x, -128), 127), min(max(z, -128), 127)
		}
		if o.mode == Spectator && o != p {
			continue
		}
		t := types.NewMapTrackedObject()
		t.Type, t.ActorUniqueId = types.MapTrackedObject_TYPE_ENTITY, new(o.id)
		things = append(things, t)
		turn := int64(math.Floor(o.loc.Yaw*16/360+0.5)) & 15
		marks = append(marks, types.NewMapDecoration(icon, turn, int64(x), int64(z), "", types.Color{R: 255, G: 255, B: 255, A: 255}))
		if len(marks) >= 64 {
			break
		}
	}
	pk.TrackedEntities, pk.Decorations = &things, &marks
	return pk
}

// look draws a part of the map as far as one can see from a place. It returns whether something is new.
func (m *Map) look(from Vec3, stripe int) (news bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locked {
		return false
	}
	w, step := m.w, int32(1)<<m.scale
	const width = mapSize / mapStripes
	far := 128.0
	for px := stripe * width; px < (stripe+1)*width; px++ {
		x := m.x + (int32(px)-mapSize/2)*step + step/2
		before, known := int32(0), false
		for pz := -1; pz < mapSize; pz++ {
			z := m.z + (int32(pz)-mapSize/2)*step + step/2
			dx, dz := float64(x)-from.X, float64(z)-from.Z
			c := w.chunks[world.BlockPos{X: x, Z: z}.Chunk()]
			if c == nil || dx*dx+dz*dz > far*far {
				known = false
				continue
			}
			tone, y, deep := w.seenFromAbove(c, uint8(x&15), uint8(z&15))
			light := uint32(220)
			odd := float64((px+pz)&1) - 0.5
			switch {
			case tone == 0:
			case deep > 0:
				if d := float64(deep)*0.1 + (odd+0.5)*0.2; d < 0.5 {
					light = 255
				} else if d > 0.9 {
					light = 180
				}
			case known:
				if d := float64(y-before)*4/float64(step+4) + odd*0.4; d > 0.6 {
					light = 255
				} else if d < -0.6 {
					light = 180
				}
			}
			before, known = y, true
			if pz < 0 {
				continue
			}
			now := uint32(0)
			if tone != 0 {
				now = (tone>>16&255)*light/255<<24 | (tone>>8&255)*light/255<<16 | (tone&255)*light/255<<8 | 255
			}
			if i := pz*mapSize + px; m.pixels[i] != now {
				m.pixels[i], news, m.changed = now, true, true
			}
		}
	}
	return news
}

// seenFromAbove finds the highest block of a column that shows on a map: its colour, its height and how deep it's under water.
func (w *World) seenFromAbove(c *column, x, z uint8) (tone uint32, y int32, deep int32) {
	for y = c.Highest(x, z); y >= world.MinY; y-- {
		id := c.Block(x, y, z, 0)
		if tone = mapColor(id); tone == 0 {
			continue
		}
		if id.Water() {
			for d := y; d >= world.MinY && c.Block(x, d, z, 0).Water(); d-- {
				deep++
			}
		}
		return tone, y, deep
	}
	return 0, world.MinY, 0
}

var mapColors sync.Map // block.ID -> uint32

var mapPalette = map[string]uint32{"white": 0xffffff, "orange": 0xd87f33, "magenta": 0xb24cd8, "light_blue": 0x6699d8, "yellow": 0xe5e533, "lime": 0x7fcc19, "pink": 0xf27fa5,
	"gray": 0x4c4c4c, "light_gray": 0x999999, "silver": 0x999999, "cyan": 0x4c7f99, "purple": 0x7f3fb2, "blue": 0x334cb2, "brown": 0x664c33, "green": 0x667f33, "red": 0x993333, "black": 0x191919}

// The first rule whose text is in the name of a block counts.
var mapRules = []struct {
	names string
	tone  uint32
}{
	{"air barrier light_block structure_void glass_pane tripwire button lever rail torch redstone_wire repeater comparator frame string", 0},
	{"grass_block grass_path", 0x7fb238}, {"short_grass tall_grass fern large_fern vine sapling leaves lily waterlily cactus bamboo seagrass kelp wheat potatoes carrots beetroot melon_block azalea moss sugar reeds bush leaf_litter", 0x007c00},
	{"mycelium", 0x7f3fb2}, {"podzol", 0x815631}, {"farmland dirt mud coarse granite jukebox", 0x976d4d}, {"red_sand", 0xd87f33},
	{"birch sandstone sand glowstone end_stone end_brick bone scaffolding candle turtle", 0xf7e9a3},
	{"snow powder_snow", 0xffffff}, {"packed_ice blue_ice frosted_ice ice", 0xa0a0ff}, {"water", 0x4040ff}, {"lava fire tnt magma redstone_block", 0xff0000},
	{"diorite quartz sea_lantern calcite", 0xfffcf5}, {"andesite", 0x707070}, {"clay", 0xa4a8b8}, {"iron", 0xa7a7a7}, {"gold bell", 0xfaee4d}, {"diamond beacon prismarine conduit", 0x5cdbd5},
	{"lapis", 0x4a80ff}, {"emerald", 0x00d93a}, {"copper", 0xd87f33}, {"amethyst chorus purpur", 0x7f3fb2}, {"deepslate", 0x646464}, {"tuff", 0x392923}, {"dripstone", 0x4c3223},
	{"crimson_nylium", 0xbd3031}, {"crimson_stem crimson_planks", 0x943f61}, {"warped_nylium", 0x167e86}, {"warped_stem warped_planks", 0x3a8e8c}, {"warped_wart", 0x14b485},
	{"nether netherrack", 0x700200}, {"soul_sand soul_soil", 0x664c33}, {"obsidian basalt blackstone coal dragon anvil", 0x191919}, {"sculk", 0x0d1217},
	{"spruce", 0x815631}, {"dark_oak", 0x664c33}, {"acacia pumpkin honey terracotta hardened", 0xd87f33}, {"jungle", 0x976d4d}, {"mangrove", 0x993333}, {"cherry", 0xd1b1a1}, {"pale", 0xfffcf5},
	{"oak wood chest crafting bookshelf barrel lectern composter loom planks log beehive nest", 0x8f7748}, {"wool carpet web mushroom_stem", 0xc7c7c7}, {"mushroom_block", 0x976d4d},
	{"slime", 0x7fb238}, {"poppy tulip flower dandelion orchid allium bluet daisy lilac peony rose petals mushroom torchflower", 0x007c00}, {"glass", 0},
}

// mapColor is the colour of a block on maps, or 0 if it doesn't show.
func mapColor(id block.ID) uint32 {
	if id == block.Air() {
		return 0
	}
	if c, ok := mapColors.Load(id); ok {
		return c.(uint32)
	}
	c := func() uint32 {
		n := id.Vanilla()
		best, tone := 0, uint32(0)
		for color, v := range mapPalette { // wool, concrete, terracotta, ...
			if strings.HasPrefix(n, color+"_") && len(color) > best && !strings.HasSuffix(n, "stained_glass_pane") {
				for _, kind := range []string{"wool", "carpet", "concrete", "terracotta", "shulker_box", "stained_glass", "candle", "bed"} {
					if strings.Contains(n[len(color):], kind) {
						best, tone = len(color), v
					}
				}
			}
		}
		if best > 0 {
			return tone
		}
		for _, r := range mapRules {
			for _, name := range strings.Fields(r.names) {
				if n == name || strings.HasPrefix(n, name+"_") || strings.HasSuffix(n, "_"+name) || strings.Contains(n, "_"+name+"_") {
					return r.tone
				}
			}
		}
		return 0x707070
	}()
	mapColors.Store(id, c)
	return c
}

// ---- making, copying, zooming, locking

// openMap makes an empty map one of the land around the player.
func (p *Player) openMap() bool {
	held := p.HeldItem()
	if held.Name != "minecraft:empty_map" || held.Empty() || !p.useUp(held) {
		return false
	}
	s := p.loc.World.NewMap(p.loc.Pos, 0).Item()
	if held.Meta == 2 {
		s = s.WithTag("map_display_players", nbt.Byte(1))
	}
	if p.HeldItem().Empty() {
		p.SetHeldItem(s)
	} else {
		p.Give(s)
	}
	return true
}

func (p *Player) mapOf(s item.Stack) *Map {
	if v, ok := p.s.maps.Load(mapID(s)); ok {
		return v.(*Map)
	}
	return nil
}

// zoomMap makes a map of four times the land. What was drawn stays, only smaller. It's empty if that isn't possible.
func (p *Player) zoomMap(s item.Stack) item.Stack {
	old := p.mapOf(s)
	if old == nil || old.scale >= 4 {
		return item.Stack{}
	}
	old.mu.Lock()
	defer old.mu.Unlock()
	if old.locked {
		return item.Stack{}
	}
	m := newMap(old.w, mapCenter(float64(old.x), old.scale+1), mapCenter(float64(old.z), old.scale+1), old.scale+1)
	step := int32(1) << m.scale
	for y := range int32(mapSize) {
		for x := range int32(mapSize) {
			ox, oz := (m.x+(x-mapSize/2)*step-old.x)>>old.scale+mapSize/2, (m.z+(y-mapSize/2)*step-old.z)>>old.scale+mapSize/2
			if ox >= 0 && ox < mapSize && oz >= 0 && oz < mapSize {
				m.pixels[y*mapSize+x] = old.pixels[oz*mapSize+ox]
			}
		}
	}
	return p.replaceMap(s, m)
}

func (p *Player) lockMap(s item.Stack) item.Stack {
	old := p.mapOf(s)
	if old == nil {
		return item.Stack{}
	}
	old.mu.Lock()
	defer old.mu.Unlock()
	if old.locked {
		return item.Stack{}
	}
	m := newMap(old.w, old.x, old.z, old.scale)
	m.pixels, m.locked = old.pixels, true
	return p.replaceMap(s, m)
}

func (p *Player) replaceMap(s item.Stack, m *Map) item.Stack {
	m.changed = true
	p.s.maps.Store(m.id, m)
	return s.WithTag("map_uuid", nbt.Long(m.id)).WithTag("map_scale", nbt.Int(m.scale)).WithCount(1)
}

// chart is what a cartography table does with a map.
func (t *transaction) chart() error {
	p := t.p
	in, with := t.at(0), t.at(1)
	if in.Empty() {
		return errors.New("there's nothing on the table")
	}
	one, out := in.WithCount(1), item.Stack{}
	var extra item.Stack
	if !with.Empty() {
		extra = with.WithCount(1)
	}
	switch {
	case in.Name == "minecraft:paper" && with.Empty():
		out = item.Must("empty_map", 1)
	case (in.Name == "minecraft:paper" || in.Name == "minecraft:empty_map") && with.Name == "minecraft:compass":
		out = item.Must("empty_map", 1)
		out.Meta = 2
	case in.Name != "minecraft:filled_map":
	case with.Empty():
		out = one
	case with.Name == "minecraft:paper":
		out = p.zoomMap(one)
	case with.Name == "minecraft:empty_map":
		out = one.WithCount(2)
	case with.Name == "minecraft:glass_pane":
		out = p.lockMap(one)
	case with.Name == "minecraft:compass":
		out = one.WithTag("map_display_players", nbt.Byte(1))
	}
	if out.Empty() {
		return errors.New("a cartography table can't do that")
	}
	for _, a := range t.request.Actions {
		if a, ok := a.(*types.CraftRecipeOptionalStackRequestAction); ok && a.FilterStringIndex >= 0 && a.FilterStringIndex < int64(len(t.names)) {
			if name := t.names[a.FilterStringIndex]; name != "" && name != in.CustomName() && len([]rune(name)) <= longestName {
				out = out.WithCustomName(name)
			}
		}
	}
	if out.Equal(one) {
		return errors.New("nothing would change")
	}
	want := []item.Stack{one}
	if !extra.Empty() {
		want = append(want, extra)
	}
	return t.make(&making{station: item.Cartography, times: 1, output: []item.Stack{out}, right: exactly(want...), paid: t.sound(types.LevelSoundEvent_BLOCK_CARTOGRAPHY_TABLE_USE)})
}
