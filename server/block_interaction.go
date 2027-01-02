package server

import (
	"math/rand/v2"
	"slices"
	"strings"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// BellRingEvent is called before a bell rings.
type BellRingEvent struct {
	Cancellable
	World  *World
	Pos    world.BlockPos
	Player *Player // nil if a projectile has hit it
}

// SpongeAbsorbEvent is called before a sponge takes the water around it.
type SpongeAbsorbEvent struct {
	Cancellable
	World *World
	Pos   world.BlockPos
	Water []world.BlockPos // plugins may change it
}

// BlockTeleportEvent is called before a dragon egg goes to another place.
type BlockTeleportEvent struct {
	Cancellable
	World    *World
	Pos      world.BlockPos
	To       world.BlockPos // plugins may change it
	Teleport block.ID
}

// useSmall is a click on one of the blocks that only do a little thing: a bell, a repeater, a composter, ...
func (p *Player) useSmall(pos world.BlockPos, id block.ID) (done bool) {
	w, held := p.loc.World, p.HeldItem()
	face, hit := block.Face(p.lastClick.face), p.lastClick.hit
	switch n := id.Vanilla(); {
	case n == "lectern":
		return p.useLectern(pos, id)
	case n == "chiseled_bookshelf":
		return p.useShelf(pos, id, face, hit)
	case n == "bell":
		return bellRings(id, face, hit) && w.ringBell(pos, face, p)
	case strings.HasSuffix(n, "powered_repeater"):
		w.change(pos, id.WithInt("repeater_delay", (id.Int("repeater_delay")+1)%4))
	case strings.HasSuffix(n, "powered_comparator"):
		w.change(pos, id.WithBit("output_subtract_bit", !id.Bit("output_subtract_bit")))
	case n == "dragon_egg":
		w.moveEgg(pos, id)
	case n == "noteblock":
		t := w.tileOf(pos, id)
		w.SetTile(pos, t.SetByte("note", (t.GetByte("note")+1)%25))
		w.playNote(pos)
	case n == "composter":
		return p.useComposter(pos, id)
	case n == "pumpkin" && held.Name == "minecraft:shears" && !face.Vertical():
		w.change(pos, block.Of("carved_pumpkin").WithFacing(face))
		w.DropItem(middle(side(pos, face)), item.Must("pumpkin_seeds", 1), nil)
		w.Sound(pos, types.LevelSoundEvent_PUMPKIN_CARVE)
		if p.mode != Creative {
			p.wearHeld(held.Wear(1))
		}
	default:
		return false
	}
	return true
}

// hitSmall is the start of breaking a block. It returns true if the block has done something and won't break.
func (p *Player) hitSmall(pos world.BlockPos, id block.ID) bool {
	w := p.loc.World
	switch id.Vanilla() {
	case "lectern":
		return p.takeBook(pos, id)
	case "dragon_egg":
		if p.mode != Creative && p.mode != Spectator && p.mode != Adventure {
			w.moveEgg(pos, id)
			return true
		}
	case "noteblock":
		if p.mode != Creative {
			w.playNote(pos)
		}
	}
	return false
}

// ---- bells

func bellRings(id block.ID, face block.Face, hit Vec3) bool {
	if face.Vertical() || hit.Y > 0.8124 {
		return false
	}
	front, _ := id.Facing()
	switch id.Text("attachment") {
	case "hanging":
		return true
	case "standing":
		return face.Axis() == front.Axis()
	}
	return face.Axis() != front.Axis()
}

func (w *World) ringBell(pos world.BlockPos, face block.Face, by *Player) bool {
	if emit(w, &BellRingEvent{World: w, Pos: pos, Player: by}).Cancelled() {
		return true
	}
	id := w.loaded(pos)
	if id == block.Missing || id.Vanilla() != "bell" {
		return true
	}
	way := map[block.Face]int64{block.South: 0, block.West: 1, block.North: 2, block.East: 3}[face]
	t := w.tileOf(pos, id).SetInt("x", int64(pos.X)).SetInt("y", int64(pos.Y)).SetInt("z", int64(pos.Z)).SetByte("Ringing", 1).SetInt("Direction", way).SetInt("Ticks", 0)
	w.s.send(w.watching(pos), packet.BlockActorDataPacket_Create(netPos(pos), types.NewCacheableNbt(t)))
	w.Sound(pos, types.LevelSoundEvent_BLOCK_BELL_HIT)
	return true
}

// ---- notes

// instrument is what a note block sounds like above a block.
func instrument(under block.ID) int64 {
	n := under.Vanilla()
	switch {
	case n == "gold_block":
		return 5
	case n == "clay":
		return 6
	case n == "packed_ice":
		return 7
	case strings.HasSuffix(n, "_wool"):
		return 8
	case n == "bone_block":
		return 9
	case n == "iron_block":
		return 10
	case n == "soul_sand":
		return 11
	case n == "pumpkin":
		return 12
	case n == "emerald_block":
		return 13
	case n == "hay_block":
		return 14
	case n == "glowstone":
		return 15
	case n == "sand" || n == "red_sand" || n == "gravel" || strings.HasSuffix(n, "concrete_powder"):
		return 2
	case strings.Contains(n, "glass") || n == "sea_lantern" || n == "beacon":
		return 3
	}
	switch kind, _ := under.Mining(); {
	case under == block.Air() || !under.Solid():
		return 0
	case kind == block.Axe:
		return 4
	case kind == block.Pickaxe:
		return 1
	}
	return 0
}

func (w *World) playNote(pos world.BlockPos) {
	if above := w.loaded(side(pos, block.Up)); above == block.Missing || above != block.Air() {
		return
	}
	kind, note, at := instrument(w.loaded(side(pos, block.Down))), w.Tile(pos).GetByte("note"), middle(pos)
	w.s.send(w.watching(pos), packet.BlockEventPacket_Create(netPos(pos), kind, note),
		packet.LevelSoundEventPacket_NonActorSound(types.LevelSoundEvent_NOTE, at, false, kind<<8|note))
}

// ---- dragon eggs

func (w *World) moveEgg(pos world.BlockPos, id block.ID) {
	for range 1000 {
		to := pos.Add(rand.Int32N(31)-15, rand.Int32N(15)-7, rand.Int32N(31)-15)
		if to.Y < world.MinY || to.Y >= world.MaxY || w.loaded(to) != block.Air() {
			continue
		}
		e := emit(w, &BlockTeleportEvent{World: w, Pos: pos, To: to, Teleport: id})
		if e.Cancelled() || w.loaded(pos) != id || w.loaded(e.To) == block.Missing {
			return
		}
		size := func(d int32) int64 { return int64(max(d, -d)) }
		less := func(d int32) int64 { return number(d < 0) }
		dx, dy, dz := pos.X-e.To.X, pos.Y-e.To.Y, pos.Z-e.To.Z
		w.levelEvent(pos, types.LevelEvent_PARTICLE_DRAGON_EGG_TELEPORT, size(dx)<<16|size(dy)<<8|size(dz)|less(dx)<<24|less(dy)<<25|less(dz)<<26)
		w.SetBlock(pos, block.Air())
		w.SetBlock(e.To, id)
		w.Update(pos, e.To)
		return
	}
}

// ---- composters

// composts is how likely something fills a composter, in percent.
func composts(s item.Stack) int {
	n := s.Vanilla()
	has := func(names string) bool { return slices.Contains(strings.Fields(names), n) }
	switch {
	case has("cake pumpkin_pie"):
		return 100
	case has("baked_potato bread cookie flowering_azalea hay_block brown_mushroom_block red_mushroom_block nether_wart_block warped_wart_block torchflower pitcher_plant"):
		return 85
	case has(`apple azalea beetroot big_dripleaf carrot cocoa_beans fern large_fern waterlily melon_block brown_mushroom red_mushroom moss_block pale_moss_block mushroom_stem
		nether_wart potato pumpkin carved_pumpkin sea_pickle spore_blossom wheat crimson_fungus warped_fungus crimson_roots warped_roots shroomlight dandelion poppy
		blue_orchid allium azure_bluet red_tulip orange_tulip white_tulip pink_tulip oxeye_daisy cornflower lily_of_the_valley wither_rose sunflower lilac rose_bush
		peony open_eyeblossom closed_eyeblossom cactus_flower wildflowers`):
		return 65
	case has("cactus dried_kelp_block azalea_leaves_flowered melon_slice nether_sprouts sugar_cane tall_grass vine weeping_vines twisting_vines glow_lichen"):
		return 50
	case has(`beetroot_seeds melon_seeds pumpkin_seeds wheat_seeds torchflower_seeds pitcher_pod dried_kelp short_grass seagrass sweet_berries glow_berries kelp moss_carpet
		pale_moss_carpet pale_hanging_moss pink_petals small_dripleaf_block hanging_roots mangrove_roots mangrove_propagule leaf_litter short_dry_grass tall_dry_grass
		bush firefly_bush`), strings.HasSuffix(n, "leaves"), strings.HasSuffix(n, "_sapling"):
		return 30
	}
	return 0
}

func (p *Player) useComposter(pos world.BlockPos, id block.ID) bool {
	w, held, level := p.loc.World, p.HeldItem(), id.Int("composter_fill_level")
	if level >= 8 {
		w.change(pos, id.WithInt("composter_fill_level", 0))
		w.DropItem(Vec3{X: float64(pos.X) + 0.5, Y: float64(pos.Y) + 1, Z: float64(pos.Z) + 0.5}, item.Must("bone_meal", 1), nil)
		w.Sound(pos, types.LevelSoundEvent_BLOCK_COMPOSTER_EMPTY)
		return true
	}
	luck := composts(held)
	if held.Empty() || luck == 0 {
		return false
	}
	if level == 7 || !p.useUp(held) {
		return true
	}
	if rand.IntN(100) >= luck {
		w.Sound(pos, types.LevelSoundEvent_BLOCK_COMPOSTER_FILL)
		return true
	}
	w.change(pos, id.WithInt("composter_fill_level", level+1))
	w.Sound(pos, types.LevelSoundEvent_BLOCK_COMPOSTER_FILL_SUCCESS)
	at := middle(pos)
	w.s.send(w.watching(pos), packet.LevelEventPacket_Create(types.LevelEvent_BONE_MEAL_USE, 0, &at))
	if level == 6 {
		w.Schedule(pos, 20)
	}
	return true
}

// ---- copper

// scraped is a copper block one step back: without wax, or less green.
func scraped(n string) (to string, wax, ok bool) {
	if rest, ok := strings.CutPrefix(n, "waxed_"); ok {
		if rest == "copper" {
			rest = "copper_block"
		}
		return rest, true, true
	}
	if !strings.Contains(n, "copper") {
		return "", false, false
	}
	for from, to := range map[string]string{"oxidized_": "weathered_", "weathered_": "exposed_", "exposed_": ""} {
		if rest, ok := strings.CutPrefix(n, from); ok {
			if to+rest == "copper" {
				return "copper_block", false, true
			}
			return to + rest, false, true
		}
	}
	return "", false, false
}

// as is the same block of another type, with everything that both have in common.
func as(id block.ID, name string) (block.ID, bool) {
	t, ok := block.Lookup(name)
	if !ok {
		return id, false
	}
	to := t.States[0]
	for k, v := range id.Data().States {
		if to.Property(k) != nil {
			to = to.With(k, v)
		}
	}
	return to, true
}

// useCopper waxes copper with honeycomb, or scrapes it with an axe.
func (p *Player) useCopper(pos world.BlockPos, id block.ID) bool {
	w, held, n := p.loc.World, p.HeldItem(), id.Vanilla()
	if !strings.Contains(n, "copper") {
		return false
	}
	kind, _ := held.Tool()
	axe := kind == block.Axe && !held.Empty()
	to, wax, event := "", false, int64(types.LevelEvent_COPPER_WAX_ON)
	switch {
	case held.Name == "minecraft:honeycomb":
		to = "waxed_" + strings.TrimSuffix(n, "_block")
		if n != "copper_block" {
			to = "waxed_" + n
		}
	case axe:
		if to, wax, _ = scraped(n); to == "" {
			return false
		}
		if event = types.LevelEvent_COPPER_SCRAPE; wax {
			event = types.LevelEvent_COPPER_WAX_OFF
		}
	}
	now, ok := as(id, to)
	if to == "" || !ok {
		return false
	}
	e := emit(p, &BlockPlaceEvent{Player: p, World: w, Pos: pos, Block: now, Item: held, Against: pos})
	if e.Cancelled() || w.Block(pos) != id || !p.HeldItem().Equal(held) {
		return true
	}
	if f, ok := id.OtherHalf(); ok {
		if o := w.loaded(side(pos, f)); o != block.Missing && o.Is(id) {
			if half, ok := as(o, to); ok {
				w.change(side(pos, f), half)
			}
		}
	}
	w.change(pos, e.Block)
	w.levelEvent(pos, event, 0)
	if !axe {
		p.useUp(held)
	} else if p.mode != Creative {
		p.wearHeld(held.Wear(1))
	}
	return true
}

// ---- sponges

// soak lets a dry sponge take the water around it. It returns true if there was some.
func (w *World) soak(pos world.BlockPos) bool {
	type step struct {
		pos world.BlockPos
		far int
	}
	seen := map[world.BlockPos]struct{}{pos: {}}
	var wet []world.BlockPos
	for queue := []step{{pos, 0}}; len(queue) > 0 && len(wet) < 65; queue = queue[1:] {
		at := queue[0]
		for f := block.Down; f <= block.East; f++ {
			q := side(at.pos, f)
			if _, ok := seen[q]; ok || at.far >= 7 {
				continue
			}
			seen[q] = struct{}{}
			if w.loaded(q) != block.Missing && w.water(q) && len(wet) < 65 {
				wet = append(wet, q)
				queue = append(queue, step{q, at.far + 1})
			}
		}
	}
	if len(wet) == 0 {
		return false
	}
	e := emit(w, &SpongeAbsorbEvent{World: w, Pos: pos, Water: wet})
	if e.Cancelled() || w.loaded(pos).Vanilla() != "sponge" {
		return false
	}
	w.SetBlock(pos, block.Of("wet_sponge"))
	for _, q := range e.Water {
		id := w.loaded(q)
		if id == block.Missing {
			continue
		}
		if !id.Water() { // in the water, or only around the block
			w.dry(q)
			if n := id.Vanilla(); n == "kelp" || n == "seagrass" {
				w.fallApart(q, id)
			}
			continue
		}
		w.SetBlock(q, block.Air())
	}
	w.Sound(pos, types.LevelSoundEvent_SPONGE_ABSORB)
	w.Update(append(slices.Clone(e.Water), pos)...)
	return true
}

// dry takes away the water around a block.
func (w *World) dry(p world.BlockPos) {
	c := w.chunks[p.Chunk()]
	if c == nil || p.Y < world.MinY || p.Y >= world.MaxY {
		return
	}
	c.SetBlock(uint8(p.X&15), p.Y, uint8(p.Z&15), 1, block.Air())
	for v := range c.viewers {
		v.Send(packet.UpdateBlockPacket_Create(netPos(p), v.blockID(block.Air()), packet.UpdateBlockPacket_FLAG_NETWORK, packet.UpdateBlockPacket_DATA_LAYER_LIQUID))
	}
}

// ---- small things to hold

// useSmallItem is a click into the air with an item that does something at once.
func (p *Player) useSmallItem() bool {
	s := p.HeldItem()
	if s.Name != "minecraft:goat_horn" || s.Empty() {
		return false
	}
	calls := [...]string{types.LevelSoundEvent_HORN_CALL0, types.LevelSoundEvent_HORN_CALL1, types.LevelSoundEvent_HORN_CALL2, types.LevelSoundEvent_HORN_CALL3,
		types.LevelSoundEvent_HORN_CALL4, types.LevelSoundEvent_HORN_CALL5, types.LevelSoundEvent_HORN_CALL6, types.LevelSoundEvent_HORN_CALL7}
	p.sound(calls[max(0, s.Meta)%len(calls)], -1)
	p.SetCooldown(s.Name, 140)
	return true
}

// wearing is what armour does while it's worn: a turtle shell helps to breathe.
func (p *Player) wearing() {
	if p.now%10 == 0 && p.armor.Item(0).Vanilla() == "turtle_helmet" && !p.underwater() {
		p.AddEffect(effect.Effect{Type: effect.WaterBreathing, Duration: 200, Hidden: true})
	}
}

// ---- things that hang or stand around and break at once

// strikable is an entity without health that something happens to when it's hit.
type strikable interface {
	Entity
	struck(by *Player)
}

type motive struct {
	name          string
	width, height int32
	old           bool // since the beginning; the others came with 1.21
}

var motives = []motive{{"Alban", 1, 1, true}, {"Aztec", 1, 1, true}, {"Aztec2", 1, 1, true}, {"Bomb", 1, 1, true}, {"Kebab", 1, 1, true}, {"meditative", 1, 1, false},
	{"Plant", 1, 1, true}, {"Wasteland", 1, 1, true}, {"Graham", 1, 2, true}, {"prairie_ride", 1, 2, false}, {"Wanderer", 1, 2, true}, {"Courbet", 2, 1, true},
	{"Creebet", 2, 1, true}, {"Pool", 2, 1, true}, {"Sea", 2, 1, true}, {"Sunset", 2, 1, true}, {"Bust", 2, 2, true}, {"baroque", 2, 2, false}, {"Earth", 2, 2, true},
	{"Fire", 2, 2, true}, {"humble", 2, 2, false}, {"Match", 2, 2, true}, {"SkullAndRoses", 2, 2, true}, {"Stage", 2, 2, true}, {"Void", 2, 2, true}, {"Water", 2, 2, true},
	{"Wind", 2, 2, true}, {"Wither", 2, 2, true}, {"bouquet", 3, 3, false}, {"cavebird", 3, 3, false}, {"cotan", 3, 3, false}, {"endboss", 3, 3, false}, {"fern", 3, 3, false},
	{"owlemons", 3, 3, false}, {"sunflowers", 3, 3, false}, {"tides", 3, 3, false}, {"backyard", 3, 4, false}, {"pond", 3, 4, false}, {"changing", 4, 2, false},
	{"Fighters", 4, 2, true}, {"finding", 4, 2, false}, {"lowmist", 4, 2, false}, {"passage", 4, 2, false}, {"DonkeyKong", 4, 3, true}, {"Skeleton", 4, 3, true},
	{"BurningSkull", 4, 4, true}, {"orb", 4, 4, false}, {"Pigscene", 4, 4, true}, {"Pointer", 4, 4, true}, {"unpacked", 4, 4, false}}

// Paintings returns the names of all pictures.
func Paintings() (out []string) {
	for _, m := range motives {
		out = append(out, m.name)
	}
	return out
}

// Painting is a picture on a wall.
type Painting struct {
	body
	picture motive
	wall    world.BlockPos // the block that it was put on
	face    block.Face     // to the front
}

// Picture is the name of what it shows.
func (a *Painting) Picture() string { return a.picture.name }

var paintingSides = [4]block.Face{block.South, block.West, block.North, block.East}

// area is where a picture hangs: from the lowest left block, as one sees it, all blocks in front of the wall.
func (m motive) area(wall world.BlockPos, face block.Face) (out []world.BlockPos) {
	right := face.Opposite().Right()
	x, _, z := right.Offset()
	left, down := (m.width+1)/2-1, (m.height+1)/2-1
	at := side(wall, face)
	for w := -left; w < m.width-left; w++ {
		for h := -down; h < m.height-down; h++ {
			out = append(out, at.Add(x*w, h, z*w))
		}
	}
	return out
}

func (w *World) paintingFits(m motive, wall world.BlockPos, face block.Face, ignore *Painting) bool {
	area := m.area(wall, face)
	for _, p := range area {
		front, back := w.loaded(p), w.loaded(side(p, face.Opposite()))
		if front == block.Missing || back == block.Missing || front.Solid() || !back.Solid() {
			return false
		}
	}
	free := true
	w.around(middle(wall), 12, func(e Entity) {
		if o, ok := e.(*Painting); ok && o != ignore && o.face == face {
			for _, p := range o.picture.area(o.wall, o.face) {
				free = free && !slices.Contains(area, p)
			}
		}
	})
	return free
}

func (w *World) newPainting(m motive, wall world.BlockPos, face block.Face) *Painting {
	a := &Painting{picture: m, wall: wall, face: face}
	area := m.area(wall, face)
	lo, hi := middle(area[0]), middle(area[len(area)-1])
	fx, _, fz := face.Offset()
	at := Vec3{X: (lo.X+hi.X)/2 - float64(fx)*0.46875, Y: (lo.Y + hi.Y) / 2, Z: (lo.Z+hi.Z)/2 - float64(fz)*0.46875}
	a.body = w.newBody("minecraft:painting", "Painting", Location{Pos: at}, 0.5, 0.5, 0, 0)
	a.still = true
	return a
}

// SpawnPainting hangs a picture on a side of a block. It's nil if there's no room for it.
func (w *World) SpawnPainting(name string, wall world.BlockPos, face block.Face) *Painting {
	for _, m := range motives {
		if strings.EqualFold(m.name, name) && !face.Vertical() && w.paintingFits(m, wall, face, nil) {
			if a := w.newPainting(m, wall, face); w.spawn(a) {
				return a
			}
		}
	}
	return nil
}

func (a *Painting) SetMotion(Vec3) {}

func (a *Painting) tick() {
	if (a.w.now+a.id)%20 == 0 && a.w.chunks[a.wall.Chunk()] != nil && !a.w.paintingHolds(a) {
		a.fallOff(nil)
	}
}

func (w *World) paintingHolds(a *Painting) bool {
	for _, p := range a.picture.area(a.wall, a.face) {
		if front, back := w.loaded(p), w.loaded(side(p, a.face.Opposite())); front != block.Missing && back != block.Missing && (front.Solid() || !back.Solid()) {
			return false
		}
	}
	return true
}

func (a *Painting) struck(by *Player) { a.fallOff(by) }

func (a *Painting) fallOff(by *Player) {
	w, at := a.w, a.pos
	a.Remove()
	if by == nil || by.mode != Creative {
		w.DropItem(at, item.Must("painting", 1), nil)
	}
	w.particles(blockAt(at), block.Of("oak_planks"))
}

func (a *Painting) addPackets(proto int64) []packet.Packet {
	name := a.picture.name
	if proto < protocol.PROTOCOL_1_21_0 && !a.picture.old {
		name = "Kebab"
		for _, m := range motives {
			if m.old && m.width == a.picture.width && m.height == a.picture.height {
				name = m.name
				break
			}
		}
	}
	return []packet.Packet{packet.AddPaintingPacket_Create(a.id, a.id, a.pos, int64(slices.Index(paintingSides[:], a.face)), name)}
}

func (a *Painting) save() *nbt.Compound {
	way := int64(slices.Index(paintingSides[:], a.face))
	return a.body.save().SetInt("TileX", int64(a.wall.X)).SetInt("TileY", int64(a.wall.Y)).SetInt("TileZ", int64(a.wall.Z)).
		SetByte("Facing", way).SetByte("Direction", way).SetString("Motive", a.picture.name)
}

func loadPainting(w *World, t *nbt.Compound, _ Location) Entity {
	if !t.Has("TileX") { // written by the game itself, which stores it differently
		return nil
	}
	way := t.GetByte("Direction", t.GetByte("Facing", -1))
	if way < 0 || way > 3 {
		return nil
	}
	for _, m := range motives {
		if m.name == t.GetString("Motive") {
			return w.newPainting(m, world.BlockPos{X: int32(t.GetInt("TileX")), Y: int32(t.GetInt("TileY")), Z: int32(t.GetInt("TileZ"))}, paintingSides[way])
		}
	}
	return nil
}

func (p *Player) hangPainting(pos world.BlockPos, face block.Face) bool {
	held, w := p.HeldItem(), p.loc.World
	if held.Name != "minecraft:painting" || held.Empty() {
		return false
	}
	if face.Vertical() {
		return true
	}
	var fit []motive
	size := int32(0)
	for _, m := range motives {
		if m.width*m.height >= size && w.paintingFits(m, pos, face, nil) {
			if m.width*m.height > size {
				size, fit = m.width*m.height, nil
			}
			fit = append(fit, m)
		}
	}
	if len(fit) == 0 || !p.useUp(held) {
		return true
	}
	w.spawn(w.newPainting(fit[rand.IntN(len(fit))], pos, face))
	w.levelEvent(side(pos, face), types.LevelEvent_SOUND_ITEMFRAME_PLACE, 0)
	return true
}

// EndCrystal explodes when something hits it.
type EndCrystal struct {
	body
	// Base is whether the stand below it is shown.
	Base bool
}

// SpawnEndCrystal puts an end crystal somewhere.
func (w *World) SpawnEndCrystal(at Vec3) *EndCrystal {
	c := w.newCrystal(at)
	if !w.spawn(c) {
		return nil
	}
	return c
}

func (w *World) newCrystal(at Vec3) *EndCrystal {
	c := &EndCrystal{body: w.newBody("minecraft:ender_crystal", "EnderCrystal", Location{Pos: at}, 2, 2, 0, 0)}
	c.still = true
	return c
}

func (c *EndCrystal) SetMotion(Vec3) {}
func (c *EndCrystal) tick()          { c.broadcast() }

func (c *EndCrystal) metadata(proto int64) map[int64]types.MetadataProperty {
	m := c.body.metadata(proto)
	m[types.EntityMetadataProperties_FLAGS] = types.NewLongMetadataProperty(c.flags() | number(c.Base)<<types.EntityMetadataFlags_SHOWBASE)
	return m
}

func (c *EndCrystal) save() *nbt.Compound { return c.body.save().SetByte("ShowBottom", number(c.Base)) }

func loadCrystal(w *World, t *nbt.Compound, at Location) Entity {
	c := w.newCrystal(at.Pos)
	c.Base = t.GetByte("ShowBottom") != 0
	return c
}

func (c *EndCrystal) struck(*Player) {
	w, at := c.w, c.pos
	// Cast from the crystal's centre. At its feet the supporting block can
	// intercept both the exposure rays and all downward blast rays.
	at.Y += c.height * c.scale / 2
	c.Remove()
	if e := emit(w, &EntityPreExplodeEvent{Entity: c, Radius: 6, Blocks: true}); !e.Cancelled() {
		w.explode(at, e.Radius, e.Blocks, false, c)
	}
}

func (p *Player) placeCrystal(pos world.BlockPos, id block.ID) bool {
	held, w := p.HeldItem(), p.loc.World
	if held.Name != "minecraft:end_crystal" || held.Empty() {
		return false
	}
	if n := id.Vanilla(); n != "obsidian" && n != "bedrock" || w.loaded(pos.Add(0, 1, 0)) != block.Air() || w.loaded(pos.Add(0, 2, 0)) != block.Air() {
		return true
	}
	at := Vec3{X: float64(pos.X) + 0.5, Y: float64(pos.Y) + 1, Z: float64(pos.Z) + 0.5}
	room := box{Vec3{X: float64(pos.X), Y: at.Y, Z: float64(pos.Z)}, Vec3{X: float64(pos.X) + 1, Y: at.Y + 2, Z: float64(pos.Z) + 1}}
	free := !slices.ContainsFunc(w.here(), func(o *Player) bool { return o.mode != Spectator && o.box().touches(room) })
	w.around(at, 4, func(e Entity) { free = free && !e.get().box().touches(room) })
	if free && p.useUp(held) {
		w.SpawnEndCrystal(at)
	}
	return true
}

// nameEntity uses a name tag on a mob.
func (p *Player) nameEntity(m *Mob) bool {
	held := p.HeldItem()
	if held.Name != "minecraft:name_tag" || held.CustomName() == "" || !m.Alive() || !p.useUp(held) {
		return false
	}
	m.SetNameTag(held.CustomName())
	return true
}
