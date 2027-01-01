package server

import (
	"cmp"
	"math"
	"slices"

	"corelight/block"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// Entity is anything in a world that is neither a block nor a player: a DroppedItem, an Orb, a Projectile, a Mob, an NPC, a FloatingText
// or a Cloud. Like everything in a world it may only be used in the world's loop.
type Entity interface {
	// ID is the number that the clients know it by.
	ID() int64
	// Kind is its type in the game, such as "minecraft:zombie".
	Kind() string
	Location() Location
	// Teleport puts it somewhere else in its world.
	Teleport(to Location) bool
	Motion() Vec3
	// SetMotion gives it a speed in blocks per tick. NPCs and texts stay where they are.
	SetMotion(Vec3)
	NameTag() string
	SetNameTag(string)
	Remove()
	Removed() bool

	get() *body
	tick()
	addPackets(proto int64) []packet.Packet
	metadata(proto int64) map[int64]types.MetadataProperty
	save() *nbt.Compound // nil if it isn't kept
}

// body is what all entities have in common.
type body struct {
	self   Entity
	w      *World
	col    *column
	id     int64
	kind   string
	saveAs string // its name in the files of the world, "" if it isn't saved

	pos       Vec3 // the middle of its bottom
	motion    Vec3
	yaw       float64
	pitch     float64
	sentAt    Vec3
	sentYaw   float64
	sentPitch float64
	sent      Vec3 // motion

	width, height, gravity, drag float64
	gravityFirst                 bool    // before the drag
	up                           float64 // the client counts the position from here
	onGround                     bool
	removed                      bool
	rest                         uint64 // the version of the chunk when it came to rest

	name       string
	alwaysName bool // also from afar and through walls
	button     string
	scale      float64
	invisible  bool
	still      bool // the client must not move it itself
	fire       int  // ticks
	goods      bool // it is an item of someone
	heavy      bool // water doesn't carry it along
	dirty      bool // its looks have changed
	personal   bool // players may see it move in different ways
	trail      trail
	tag        *nbt.Compound
}

func (w *World) newBody(kind, saveAs string, at Location, width, height, gravity, drag float64) body {
	return body{w: w, id: w.s.nextEntity.Add(1), kind: kind, saveAs: saveAs, pos: at.Pos, yaw: at.Yaw, pitch: at.Pitch, sentAt: at.Pos, sentYaw: at.Yaw, sentPitch: at.Pitch,
		width: width, height: height, gravity: gravity, drag: drag, scale: 1}
}

func (b *body) get() *body      { return b }
func (b *body) ID() int64       { return b.id }
func (b *body) Kind() string    { return b.kind }
func (b *body) Removed() bool   { return b.removed }
func (b *body) Motion() Vec3    { return b.motion }
func (b *body) NameTag() string { return b.name }
func (b *body) Location() Location {
	return Location{World: b.w, Pos: b.pos, Yaw: b.yaw, Pitch: b.pitch}
}

// SetMotion throws it.
func (b *body) SetMotion(v Vec3) {
	if finite(v.X, v.Y, v.Z) {
		b.motion, b.rest = v, 0
	}
}

// SetNameTag changes the name above it; "" takes it away.
func (b *body) SetNameTag(s string) { b.name, b.dirty = s, true; b.changed() }

// ShowNameAlways shows the name also from afar, and not only to those who look at it.
func (b *body) ShowNameAlways(on bool) { b.alwaysName, b.dirty = on, true; b.changed() }

// SetScale makes it bigger or smaller; 1 is the normal size.
func (b *body) SetScale(v float64) {
	if v > 0 && finite(v) {
		b.scale, b.dirty = v, true
		b.changed()
	}
}

// SetInvisible hides it, but not its name.
func (b *body) SetInvisible(on bool) { b.invisible, b.dirty = on, true }

// SetButton is the text of the button that players on phones see when they look at it.
func (b *body) SetButton(s string) { b.button, b.dirty = s, true }

// Tag is a copy of what was saved with it, also things that this server doesn't know. It may be nil.
func (b *body) Tag() *nbt.Compound { return b.tag.Clone() }

// changed makes sure that the chunk is saved.
func (b *body) changed() {
	if b.col != nil && b.saveAs != "" {
		b.col.OtherChanged = true
	}
}

// Remove takes it out of the world.
func (b *body) Remove() {
	if b.removed || b.col == nil {
		return
	}
	b.w.s.send(b.col.watching(), packet.RemoveActorPacket_Create(b.id))
	b.changed()
	b.forget()
}

func (b *body) forget() {
	b.removed, b.trail.col = true, nil
	delete(b.col.entities, b.id)
	delete(b.w.entities, b.id)
}

// Teleport moves it to another place in its world.
func (b *body) Teleport(to Location) bool {
	if b.removed || to.World != nil && to.World != b.w || !finite(to.Pos.X, to.Pos.Y, to.Pos.Z, to.Yaw, to.Pitch) {
		return false
	}
	b.w.column(blockAt(to.Pos).Chunk())
	b.pos, b.yaw, b.pitch, b.motion, b.rest, b.onGround = to.Pos, to.Yaw, to.Pitch, Vec3{}, 0, false
	b.changed()
	b.changeColumn()
	b.trail.col = nil
	b.sendMove(b.col.watching(), b.yaw, b.pitch, packet.MoveActorAbsolutePacket_FLAG_TELEPORT)
	b.sentAt, b.sentYaw, b.sentPitch = b.pos, b.yaw, b.pitch
	return true
}

// Entities returns the entities of the world.
func (w *World) Entities() []Entity {
	w.mine()
	out := make([]Entity, 0, len(w.entities))
	for _, e := range w.entities {
		out = append(out, e)
	}
	return out
}

// Entity returns the entity with a number, or nil.
func (w *World) Entity(id int64) Entity { w.mine(); return w.entities[id] }

// EntitiesNear returns the entities in a radius around a point, the nearest first.
func (w *World) EntitiesNear(at Vec3, radius float64) []Entity {
	w.mine()
	var out []Entity
	w.around(at, radius, func(e Entity) {
		if dist2(e.get().pos, at) <= radius*radius {
			out = append(out, e)
		}
	})
	slices.SortFunc(out, func(a, b Entity) int {
		return int(math.Copysign(1, dist2(a.get().pos, at)-dist2(b.get().pos, at)))
	})
	return out
}

// around calls f for the entities in the chunks near a point.
func (w *World) around(at Vec3, radius float64, f func(Entity)) {
	lo, hi := blockAt(Vec3{X: at.X - radius, Z: at.Z - radius}).Chunk(), blockAt(Vec3{X: at.X + radius, Z: at.Z + radius}).Chunk()
	if n := int64(hi.X-lo.X+1) * int64(hi.Z-lo.Z+1); n > int64(len(w.chunks)) {
		for _, e := range w.entities {
			f(e)
		}
		return
	}
	for x := lo.X; x <= hi.X; x++ {
		for z := lo.Z; z <= hi.Z; z++ {
			if c := w.chunks[world.ChunkPos{X: x, Z: z}]; c != nil {
				for _, e := range c.entities {
					f(e)
				}
			}
		}
	}
}

// spawn puts a new entity in the world. It returns false if that's not possible.
func (w *World) spawn(e Entity) bool {
	w.mine()
	b := e.get()
	if w.closed.Load() || !finite(b.pos.X, b.pos.Y, b.pos.Z, b.yaw, b.pitch, b.motion.X, b.motion.Y, b.motion.Z) {
		return false
	}
	w.column(blockAt(b.pos).Chunk())
	w.put(e)
	b.changed()
	return true
}

// put adds a new entity to its chunk, which must be loaded.
func (w *World) put(e Entity) {
	b := e.get()
	b.self = e
	b.sent = b.motion
	b.col = w.chunks[blockAt(b.pos).Chunk()]
	b.col.entities[b.id] = e
	w.entities[b.id] = e
	w.show(e, b.col.watching())
	w.tellSystems(e)
}

func (w *World) show(e Entity, to []*Player) {
	if len(to) == 0 {
		return
	}
	w.s.sendFor(to, e.addPackets)
	for _, p := range to {
		if v, ok := p.views[e.ID()]; ok {
			p.Send(e.get().tagPacket(v))
		}
	}
}

func (p *Player) showEntities(c *column) {
	for _, e := range c.entities {
		p.loc.World.show(e, []*Player{p})
	}
}

func (p *Player) hideEntities(c *column) {
	for id := range c.entities {
		p.Send(packet.RemoveActorPacket_Create(id))
	}
}

// ViewEntity changes what this player reads above an entity, for example their own points on a FloatingText. An empty View undoes it.
func (p *Player) ViewEntity(e Entity, v View) {
	b := e.get()
	if v == (View{}) {
		delete(p.views, b.id)
	} else {
		if p.views == nil {
			p.views = map[int64]View{}
		}
		p.views[b.id] = v
	}
	if !b.removed && b.col != nil && p.joined.Load() {
		if _, ok := b.col.viewers[p]; ok {
			p.Send(b.tagPacket(v))
		}
	}
}

func (b *body) tagPacket(v View) packet.Packet {
	if v.NameTag == "" {
		v.NameTag = b.name
	}
	return packet.SetActorDataPacket_Create(b.id, map[int64]types.MetadataProperty{
		types.EntityMetadataProperties_NAMETAG:   types.NewStringMetadataProperty(v.NameTag),
		types.EntityMetadataProperties_SCORE_TAG: types.NewStringMetadataProperty(v.ScoreTag),
	}, types.NewPropertySyncData(nil, nil), 0)
}

// metadata is how the client shows it.
func (b *body) metadata(int64) map[int64]types.MetadataProperty {
	return map[int64]types.MetadataProperty{
		types.EntityMetadataProperties_FLAGS: types.NewLongMetadataProperty(b.flags()),
		// Without the second part some clients keep an old one.
		types.EntityMetadataProperties_FLAGS2:              types.NewLongMetadataProperty(0),
		types.EntityMetadataProperties_BOUNDING_BOX_HEIGHT: types.NewFloatMetadataProperty(b.height),
		types.EntityMetadataProperties_BOUNDING_BOX_WIDTH:  types.NewFloatMetadataProperty(b.width),
		types.EntityMetadataProperties_SCALE:               types.NewFloatMetadataProperty(b.scale),
		types.EntityMetadataProperties_NAMETAG:             types.NewStringMetadataProperty(b.name),
		types.EntityMetadataProperties_ALWAYS_SHOW_NAMETAG: types.NewByteMetadataProperty(number(b.alwaysName)),
		types.EntityMetadataProperties_INTERACTIVE_TAG:     types.NewStringMetadataProperty(b.button),
		types.EntityMetadataProperties_LEAD_HOLDER_EID:     types.NewLongMetadataProperty(-1),
		types.EntityMetadataProperties_OWNER_EID:           types.NewLongMetadataProperty(-1),
		types.EntityMetadataProperties_TARGET_EID:          types.NewLongMetadataProperty(0),
		types.EntityMetadataProperties_COLOR:               types.NewByteMetadataProperty(0),
		types.EntityMetadataProperties_AIR:                 types.NewShortMetadataProperty(fullAir),
		types.EntityMetadataProperties_MAX_AIR:             types.NewShortMetadataProperty(fullAir),
	}
}

func number(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (b *body) flags() (f int64) {
	set := func(flag int64, on bool) { f |= number(on) << flag }
	set(types.EntityMetadataFlags_AFFECTED_BY_GRAVITY, b.gravity > 0)
	set(types.EntityMetadataFlags_HAS_COLLISION, true)
	set(types.EntityMetadataFlags_BREATHING, true)
	set(types.EntityMetadataFlags_CAN_SHOW_NAMETAG, b.name != "")
	set(types.EntityMetadataFlags_ALWAYS_SHOW_NAMETAG, b.alwaysName)
	set(types.EntityMetadataFlags_NO_AI, b.still)
	set(types.EntityMetadataFlags_ONFIRE, b.fire > 0)
	set(types.EntityMetadataFlags_INVISIBLE, b.invisible)
	return f
}

func (b *body) shown(v Vec3) Vec3 { return Vec3{X: v.X, Y: v.Y + b.up, Z: v.Z} }

func (b *body) addPackets(proto int64) []packet.Packet {
	m := b.motion
	return []packet.Packet{packet.AddActorPacket_Create(b.id, b.id, b.kind, b.shown(b.pos), &m, b.pitch, b.yaw, b.yaw, b.yaw, nil, b.self.metadata(proto),
		types.NewPropertySyncData(nil, nil), nil, nil)}
}

func (b *body) sendMove(to []*Player, yaw, pitch float64, flags int64) {
	b.w.s.send(to, b.movement(yaw, pitch, flags))
}

func (b *body) movement(yaw, pitch float64, flags int64) packet.Packet {
	if b.onGround {
		flags |= packet.MoveActorAbsolutePacket_FLAG_GROUND
	}
	return packet.MoveActorAbsolutePacket_Create(b.id, b.shown(b.pos), pitch, yaw, yaw, flags)
}

// broadcast sends what has changed in this tick.
func (b *body) broadcast() {
	if b.removed {
		return
	}
	direct := b.personal || b.w.s.oneByOne()
	t := &b.trail
	turned := math.Abs(b.yaw-b.sentYaw) > 1 || math.Abs(b.pitch-b.sentPitch) > 1
	if to := b.pos; turned || dist2(to, b.sentAt) > 1e-4 || b.sentAt != to && b.motion == (Vec3{}) {
		b.sentAt, b.sentYaw, b.sentPitch = to, b.yaw, b.pitch
		if t.id, t.at = b.id, b.w.now; direct {
			b.sendMove(b.col.watching(), b.yaw, b.pitch, 0)
		} else {
			t.place = b.movement(b.yaw, b.pitch, 0)
			b.w.leaveTrail(t, b.col)
		}
	}
	if dist2(b.motion, b.sent) > 0.0025 || b.sent != b.motion && b.motion == (Vec3{}) {
		b.sent = b.motion
		if pk := packet.SetActorMotionPacket_Create(b.id, b.motion, 0); direct {
			b.w.s.send(b.col.watching(), pk)
		} else {
			t.id, t.push, t.pushed = b.id, pk, b.w.now
			b.w.leaveTrail(t, b.col)
		}
	}
	if b.dirty {
		b.dirty = false
		to := b.col.watching()
		b.w.s.sendFor(to, func(proto int64) []packet.Packet {
			return []packet.Packet{packet.SetActorDataPacket_Create(b.id, b.self.metadata(proto), types.NewPropertySyncData(nil, nil), 0)}
		})
		for _, p := range to {
			if v, ok := p.views[b.id]; ok {
				p.Send(b.tagPacket(v))
			}
		}
	}
}

func (w *World) tickEntities() {
	falling := make([]*FallingBlock, 0, 8)
	for id, e := range w.entities {
		if f, ok := e.(*FallingBlock); ok {
			falling = append(falling, f)
			continue
		}
		if w.entities[id] == e && !e.Removed() {
			w.tickEntity(e)
		}
	}
	w.tickFallingBlocks(falling)
}

// tickEntity is protect without making a text for each entity.
func (w *World) tickEntity(e Entity) {
	c, at := w.clock, 0
	if c != nil {
		at = c.begin("entities", e.Kind())
	}
	defer func() {
		if r := recover(); r != nil {
			w.s.Log.Error("tick of "+e.Kind()+" crashed", "panic", r, "stack", stack())
		}
		c.end(at)
	}()
	e.tick()
}

func (w *World) tickFallingBlocks(blocks []*FallingBlock) {
	// Land the lower block first so it supports the next one in the same tick.
	slices.SortFunc(blocks, func(a, b *FallingBlock) int {
		return cmp.Compare(a.pos.Y, b.pos.Y)
	})
	for _, f := range blocks {
		if w.entities[f.ID()] == f && !f.Removed() {
			w.tickEntity(f)
		}
	}
}

// watching returns the players in the game who have the chunk. The list must not be changed. It's kept, because every entity in
// the chunk needs it in every tick.
func (c *column) watching() []*Player {
	if c.listed != len(c.viewers) || c.listed == 0 {
		c.online = make([]*Player, 0, len(c.viewers))
		for p := range c.viewers {
			if p.Online() {
				c.online = append(c.online, p)
			}
		}
		c.listed = len(c.viewers)
	}
	return c.online
}

// relist makes watching look again. It's needed when a viewer comes, goes or joins the game.
func (c *column) relist() { c.listed, c.online = 0, nil }

func (p *Player) relist(w *World) {
	for pos := range p.known {
		if c := w.chunks[pos]; c != nil {
			c.relist()
		}
	}
}

// changeColumn keeps track of the chunk it is in.
func (b *body) changeColumn() {
	c := b.w.chunks[blockAt(b.pos).Chunk()]
	if c == b.col || c == nil {
		return
	}
	old := b.col
	b.changed()
	delete(old.entities, b.id)
	c.entities[b.id] = b.self
	b.col = c
	b.changed()
	if b.goods {
		old.join(c)
	}
	var come []*Player
	for _, p := range c.watching() {
		if _, ok := old.viewers[p]; !ok {
			come = append(come, p)
		}
	}
	b.w.show(b.self, come)
	for _, p := range old.watching() {
		if _, ok := c.viewers[p]; !ok {
			p.Send(packet.RemoveActorPacket_Create(b.id))
		}
	}
}

// ---- movement

type box struct{ min, max Vec3 }

func boxAt(v Vec3, width, height float64) box {
	h := width / 2
	return box{Vec3{X: v.X - h, Y: v.Y, Z: v.Z - h}, Vec3{X: v.X + h, Y: v.Y + height, Z: v.Z + h}}
}

func (b *body) box() box { return boxAt(b.pos, b.width*b.scale, b.height*b.scale) }

func (p *Player) box() box { return boxAt(p.loc.Pos, 0.6, p.height()) }

func (a box) grow(x, y, z float64) box {
	return box{Vec3{X: a.min.X - x, Y: a.min.Y - y, Z: a.min.Z - z}, Vec3{X: a.max.X + x, Y: a.max.Y + y, Z: a.max.Z + z}}
}

func (a box) touches(b box) bool {
	return overlap(a.min.X, a.max.X, b.min.X, b.max.X) && overlap(a.min.Y, a.max.Y, b.min.Y, b.max.Y) && overlap(a.min.Z, a.max.Z, b.min.Z, b.max.Z)
}

// sweep is all the space that a box goes through.
func (a box) sweep(way Vec3) box {
	return box{Vec3{X: a.min.X + math.Min(0, way.X), Y: a.min.Y + math.Min(0, way.Y), Z: a.min.Z + math.Min(0, way.Z)},
		Vec3{X: a.max.X + math.Max(0, way.X), Y: a.max.Y + math.Max(0, way.Y), Z: a.max.Z + math.Max(0, way.Z)}}
}

// obstacles returns the blocks that touch a box. ok is false if a chunk there isn't loaded.
func (w *World) obstacles(b box) (out []box, ok bool) {
	lo, hi := blockAt(b.min), blockAt(b.max)
	for x := lo.X; x <= hi.X; x++ {
		for z := lo.Z; z <= hi.Z; z++ {
			c := w.chunks[world.BlockPos{X: x, Z: z}.Chunk()]
			if c == nil {
				return nil, false
			}
			for y := max(lo.Y, world.MinY); y <= min(hi.Y, world.MaxY-1); y++ {
				if id := c.Block(uint8(x&15), y, uint8(z&15), 0); id != block.Air() {
					if h := id.Height(); h > 0 {
						fx, fy, fz := float64(x), float64(y), float64(z)
						out = append(out, box{Vec3{X: fx, Y: fy, Z: fz}, Vec3{X: fx + 1, Y: fy + h, Z: fz + 1}})
					}
				}
			}
		}
	}
	return out, true
}

// clip shortens a way along one axis so that it ends at a wall. The other two axes tell whether the wall is in the way.
func clip(way, min, max, wallMin, wallMax float64, inTheWay bool) float64 {
	const e = 1e-7
	switch {
	case !inTheWay:
	case way > 0 && max <= wallMin+e:
		return math.Min(way, math.Max(0, wallMin-max))
	case way < 0 && min >= wallMax-e:
		return math.Max(way, math.Min(0, wallMax-min))
	}
	return way
}

func overlap(aMin, aMax, bMin, bMax float64) bool { return aMin < bMax-1e-7 && aMax > bMin+1e-7 }

func (b *body) slowDown() {
	if b.gravityFirst {
		b.motion.Y = (b.motion.Y - b.gravity) * (1 - b.drag)
	} else {
		b.motion.Y = b.motion.Y*(1-b.drag) - b.gravity
	}
	b.motion.X *= 1 - b.drag
	b.motion.Z *= 1 - b.drag
}

// move is one tick of flying and falling. It returns whether it has moved.
func (b *body) move() bool {
	if b.onGround && b.motion == (Vec3{}) && b.rest == b.col.Version && b.w.now%8 != b.id%8 {
		return false // nothing has changed under it. A block in the next chunk is noticed by looking now and then
	}
	b.slowDown()
	a, way := b.box(), b.motion
	walls, ok := b.w.obstacles(a.sweep(way))
	if !ok { // the land there isn't loaded: wait
		b.motion = Vec3{}
		return false
	}
	for _, o := range walls {
		way.Y = clip(way.Y, a.min.Y, a.max.Y, o.min.Y, o.max.Y, overlap(a.min.X, a.max.X, o.min.X, o.max.X) && overlap(a.min.Z, a.max.Z, o.min.Z, o.max.Z))
	}
	a.min.Y, a.max.Y = a.min.Y+way.Y, a.max.Y+way.Y
	for _, o := range walls {
		way.X = clip(way.X, a.min.X, a.max.X, o.min.X, o.max.X, overlap(a.min.Y, a.max.Y, o.min.Y, o.max.Y) && overlap(a.min.Z, a.max.Z, o.min.Z, o.max.Z))
	}
	a.min.X, a.max.X = a.min.X+way.X, a.max.X+way.X
	for _, o := range walls {
		way.Z = clip(way.Z, a.min.Z, a.max.Z, o.min.Z, o.max.Z, overlap(a.min.Y, a.max.Y, o.min.Y, o.max.Y) && overlap(a.min.X, a.max.X, o.min.X, o.max.X))
	}
	b.onGround = way.Y != b.motion.Y && b.motion.Y < 0
	if way.X != b.motion.X {
		b.motion.X = 0
	}
	if way.Y != b.motion.Y {
		b.motion.Y = 0
	}
	if way.Z != b.motion.Z {
		b.motion.Z = 0
	}
	if b.onGround {
		b.motion.X *= 0.6
		b.motion.Z *= 0.6
	}
	for _, m := range []*float64{&b.motion.X, &b.motion.Z} {
		if math.Abs(*m) < 0.001 {
			*m = 0
		}
	}
	b.rest = b.col.Version
	if way == (Vec3{}) {
		return false
	}
	b.pos = Vec3{X: b.pos.X + way.X, Y: b.pos.Y + way.Y, Z: b.pos.Z + way.Z}
	b.changed()
	return true
}

// fly is move with everything that belongs to it. It returns false if the entity fell out of the world.
func (b *body) fly() (moved, ok bool) {
	if !b.heavy {
		b.drift()
	}
	if moved = b.move(); moved {
		if b.pos.Y < world.MinY-16 {
			b.Remove()
			return true, false
		}
		b.changeColumn()
		b.w.press(b.box())
	}
	return moved, true
}

// ---- rays

// ray returns where a line enters a box: how far along the line, from 0 to 1, and through which side.
func (a box) ray(from, way Vec3) (at float64, side block.Face, ok bool) {
	first, last := math.Inf(-1), math.Inf(1)
	for _, x := range [3]struct {
		from, way, lo, hi float64
		low, high         block.Face
	}{{from.X, way.X, a.min.X, a.max.X, block.West, block.East}, {from.Y, way.Y, a.min.Y, a.max.Y, block.Down, block.Up},
		{from.Z, way.Z, a.min.Z, a.max.Z, block.North, block.South}} {
		if x.way == 0 {
			if x.from < x.lo || x.from > x.hi {
				return 0, 0, false
			}
			continue
		}
		in, out, f := (x.lo-x.from)/x.way, (x.hi-x.from)/x.way, x.low
		if in > out {
			in, out, f = out, in, x.high
		}
		if in > first {
			first, side = in, f
		}
		last = math.Min(last, out)
	}
	if first > last || last < 0 || first > 1 {
		return 0, 0, false
	}
	return math.Max(0, first), side, true
}

// along is a point on a line.
func along(from, way Vec3, t float64) Vec3 {
	return Vec3{X: from.X + way.X*t, Y: from.Y + way.Y*t, Z: from.Z + way.Z*t}
}

// blockBox is what of a block stops things that fly.
func blockBox(p world.BlockPos, id block.ID) (box, bool) {
	lo, hi, ok := id.Box()
	if !ok {
		if n := id.Name(); len(n) < 5 || n[len(n)-5:] != "_door" || id.Height() > 0 {
			return box{}, false
		}
		lo, hi = [3]float64{}, [3]float64{1, 1, 1}
		f, _ := id.Facing()
		axis := 0
		if (f == block.North || f == block.South) != id.Open() {
			axis = 2
		}
		lo[axis], hi[axis] = 0.4, 0.6
	}
	x, y, z := float64(p.X), float64(p.Y), float64(p.Z)
	return box{Vec3{X: x + lo[0], Y: y + lo[1], Z: z + lo[2]}, Vec3{X: x + hi[0], Y: y + hi[1], Z: z + hi[2]}}, true
}

// BlockHit is a block that a line meets.
type BlockHit struct {
	Pos  world.BlockPos
	ID   block.ID
	Face block.Face
	At   Vec3
	t    float64
}

// RayBlock finds the first block on a straight way that one can't go through. Land that isn't loaded ends the way without a hit.
func (w *World) RayBlock(from, to Vec3) (BlockHit, bool) {
	w.mine()
	if !finite(from.X, from.Y, from.Z, to.X, to.Y, to.Z) {
		return BlockHit{}, false
	}
	way := Vec3{X: to.X - from.X, Y: to.Y - from.Y, Z: to.Z - from.Z}
	at := blockAt(from)
	// How far it is along the way to the next border on each axis, and from border to border.
	next := func(from, way float64) (first, each float64, step int32) {
		switch {
		case way > 0:
			return (math.Floor(from) + 1 - from) / way, 1 / way, 1
		case way < 0:
			return (from - math.Floor(from)) / -way, 1 / -way, -1
		}
		return math.Inf(1), math.Inf(1), 0
	}
	tx, ex, sx := next(from.X, way.X)
	ty, ey, sy := next(from.Y, way.Y)
	tz, ez, sz := next(from.Z, way.Z)
	for range 1000 {
		id := w.loaded(at)
		if id == block.Missing {
			return BlockHit{}, false
		}
		if id != block.Air() {
			if b, ok := blockBox(at, id); ok {
				if t, f, ok := b.ray(from, way); ok {
					return BlockHit{Pos: at, ID: id, Face: f, At: along(from, way, t), t: t}, true
				}
			}
		}
		switch t := math.Min(tx, math.Min(ty, tz)); {
		case t > 1:
			return BlockHit{}, false
		case t == tx:
			at.X, tx = at.X+sx, tx+ex
		case t == ty:
			at.Y, ty = at.Y+sy, ty+ey
		default:
			at.Z, tz = at.Z+sz, tz+ez
		}
	}
	return BlockHit{}, false
}

// ---- saving

// loaders make entities out of what is saved. They return nil if something is wrong with it.
//
// It is filled by init because the functions need it themselves.
var loaders map[string]func(w *World, t *nbt.Compound, at Location) Entity

func init() {
	loaders = map[string]func(*World, *nbt.Compound, Location) Entity{"Item": loadItem, "minecraft:item": loadItem, "XPOrb": loadOrb, "minecraft:xp_orb": loadOrb,
		"Arrow": loadArrow, "minecraft:arrow": loadArrow, "Trident": loadTrident, "minecraft:trident": loadTrident, "Human": loadNPC, "Painting": loadPainting, "minecraft:painting": loadPainting, "EnderCrystal": loadCrystal, "minecraft:ender_crystal": loadCrystal, "FallingSand": loadFalling, "minecraft:falling_block": loadFalling,
		"PrimedTnt": loadTNT, "PrimedTNT": loadTNT, "minecraft:tnt": loadTNT, "CoreLight:Text": loadText, "CoreLight:Mob": loadMob}
	for name, kind := range classicMobs {
		loaders[name], loaders["minecraft:"+kind] = loadMob, loadMob
	}
	loaders["PocketGo:Text"], loaders["PocketGo:Mob"] = loadText, loadMob // see legacy_pocketgo.go
}

// takeEntities makes the saved entities of a chunk real. Those that this server doesn't know stay in the file as they are.
func (w *World) takeEntities(c *column) {
	c.Entities = slices.DeleteFunc(c.Entities, func(t *nbt.Compound) (taken bool) {
		id := t.GetString("identifier")
		if id == "" {
			id = t.GetString("id")
		}
		load := loaders[id]
		at, ok := savedPlace(t)
		if load == nil || !ok || w.chunks[blockAt(at.Pos).Chunk()] != c {
			return false
		}
		w.s.protect("loading "+id, func() {
			e := load(w, t, at)
			if e == nil {
				return
			}
			b := e.get()
			b.tag = t
			if b.name == "" {
				b.name = t.GetString("CustomName")
			}
			b.alwaysName = b.alwaysName || t.GetByte("CustomNameVisible") != 0
			b.fire = max(0, int(t.GetShort("Fire")))
			if s := t.GetFloat("Scale", 1); s > 0 && finite(s) {
				b.scale = s
			}
			w.put(e)
			taken = true
		})
		return taken
	})
}

func savedPlace(t *nbt.Compound) (at Location, ok bool) {
	at.Pos, ok = vecTag(t, "Pos")
	if l := t.GetListTag("Rotation"); l != nil && len(l.Values) == 2 {
		yaw, a := l.Values[0].(nbt.Float)
		pitch, b := l.Values[1].(nbt.Float)
		if a && b && finite(float64(yaw), float64(pitch)) {
			at.Yaw, at.Pitch = float64(yaw), float64(pitch)
		}
	}
	return at, ok
}

func vecTag(t *nbt.Compound, name string) (v Vec3, ok bool) {
	l := t.GetListTag(name)
	if l == nil || len(l.Values) != 3 {
		return v, false
	}
	for i, to := range []*float64{&v.X, &v.Y, &v.Z} {
		switch n := l.Values[i].(type) {
		case nbt.Float:
			*to = float64(n)
		case nbt.Double:
			*to = float64(n)
		}
	}
	return v, finite(v.X, v.Y, v.Z)
}

func vecList(v Vec3) *nbt.List { return nbt.NewList(nbt.Double(v.X), nbt.Double(v.Y), nbt.Double(v.Z)) }

// save is the part of the saved data that all entities have.
func (b *body) save() *nbt.Compound {
	if b.saveAs == "" {
		return nil
	}
	t := b.tag.Clone()
	if t == nil {
		t = nbt.NewCompound()
	}
	if b.tag == nil || b.name != "" || t.Has("CustomName") {
		t.SetString("CustomName", b.name).SetByte("CustomNameVisible", number(b.alwaysName))
	}
	return t.SetString("identifier", b.saveAs).SetTag("Pos", vecList(b.pos)).SetTag("Motion", vecList(b.motion)).
		SetTag("Rotation", nbt.NewList(nbt.Float(b.yaw), nbt.Float(b.pitch))).SetShort("Fire", int64(b.fire)).SetByte("OnGround", number(b.onGround)).
		SetFloat("Scale", b.scale)
}
