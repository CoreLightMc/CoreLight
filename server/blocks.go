package server

import (
	"slices"
	"strings"

	"apex/block"
	"apex/item"
	"apex/nbt"
	"apex/protocol"
	"apex/world"
)

func side(p world.BlockPos, f block.Face) world.BlockPos {
	x, y, z := f.Offset()
	return p.Add(x, y, z)
}

func middle(p world.BlockPos) Vec3 {
	return Vec3{X: float64(p.X) + 0.5, Y: float64(p.Y) + 0.5, Z: float64(p.Z) + 0.5}
}

// loaded returns the block at a position, or block.Missing if its chunk isn't loaded.
func (w *World) loaded(p world.BlockPos) block.ID {
	if p.Y < world.MinY || p.Y >= world.MaxY {
		return block.Air()
	}
	c := w.chunks[p.Chunk()]
	if c == nil {
		return block.Missing
	}
	return c.Block(uint8(p.X&15), p.Y, uint8(p.Z&15), 0)
}

func (w *World) near(p world.BlockPos) block.Near {
	return func(x, y, z int32) block.ID { return w.loaded(p.Add(x, y, z)) }
}

// change turns a block into another state of the same block. Its data, such as the contents of a barrel, stays.
func (w *World) change(p world.BlockPos, id block.ID) {
	if p.Y < world.MinY || p.Y >= world.MaxY {
		return
	}
	c := w.column(p.Chunk())
	c.SetBlock(uint8(p.X&15), p.Y, uint8(p.Z&15), 0, id)
	for v := range c.viewers {
		v.sendBlock(p, id)
	}
}

// join fits a fence, a stair, ... to its neighbours.
func (w *World) join(p world.BlockPos) {
	if id := w.loaded(p); id != block.Missing && id.Joins() {
		if n := id.Join(w.near(p)); n != id {
			w.change(p, n)
		}
	}
}

// Update lets the blocks around a changed one react: fences join, torches without a wall fall off, sand falls down.
func (w *World) Update(changed ...world.BlockPos) {
	queue := slices.Clone(changed)
	const most = 10000 // blocks that react to one change
	for n := 0; len(queue) > 0 && n < most; n++ {
		at := queue[0]
		queue = queue[1:]
		for f := block.Down - 1; f <= block.East; f++ {
			p := at
			if f >= block.Down {
				p = side(at, f)
			}
			id := w.loaded(p)
			if id == block.Missing || id == block.Air() || id.Liquid() {
				continue
			}
			if !id.Stays(w.near(p)) {
				drops := append(w.drops(p, id, item.Stack{}), w.contents(p, id)...)
				w.particles(p, id)
				w.SetBlock(p, w.left(p))
				w.spill(p, drops)
				queue = append(queue, p)
				continue
			}
			if falls(id) {
				if to, ok := w.landing(p); ok {
					w.SetBlock(p, w.left(p))
					if below := w.loaded(side(to, block.Down)); below.Height() < 1 && below.Height() > 0 {
						w.spill(to, item.Drops(id, item.Stack{}))
					} else {
						w.SetBlock(to, id)
					}
					queue = append(queue, p, to)
					continue
				}
			}
			w.join(p)
		}
	}
}

func falls(id block.ID) bool {
	n := strings.TrimPrefix(id.Name(), "minecraft:")
	return n == "sand" || n == "red_sand" || n == "gravel" || n == "dragon_egg" || strings.HasSuffix(n, "anvil") || strings.HasSuffix(n, "concrete_powder")
}

// landing is where a falling block comes to rest.
func (w *World) landing(p world.BlockPos) (to world.BlockPos, ok bool) {
	for to = p; to.Y > world.MinY; to.Y-- {
		if id := w.loaded(side(to, block.Down)); id == block.Missing || !id.Replaceable() {
			return to, to != p
		}
	}
	return to, to != p
}

// left is what stays when a block is removed: the water it stood in, or air.
func (w *World) left(p world.BlockPos) block.ID {
	if p.Y >= world.MinY && p.Y < world.MaxY {
		if l := w.column(p.Chunk()).Block(uint8(p.X&15), p.Y, uint8(p.Z&15), 1); l.Water() {
			return l
		}
	}
	return block.Air()
}

func (w *World) spill(p world.BlockPos, items []item.Stack) {
	for _, s := range items {
		for !s.Empty() {
			n := min(s.Count, s.MaxCount())
			w.DropItem(middle(p), s.WithCount(n), nil)
			s.Count -= n
		}
	}
}

// ---- what everyone nearby sees and hears

// watching are the players who can see a place.
func (w *World) watching(p world.BlockPos) []*Player {
	if c := w.chunks[p.Chunk()]; c != nil {
		return c.watching()
	}
	return nil
}

func (w *World) particles(p world.BlockPos, id block.ID) {
	at := middle(p)
	w.s.sendFor(w.watching(p), func(proto int64) []protocol.Packet {
		return []protocol.Packet{protocol.LevelEventPacket_Create(protocol.LevelEvent_PARTICLE_DESTROY, int64(block.ForProtocol(int32(proto)).Network(id)), &at)}
	})
}

// Sound plays a sound of the game (one of protocol.LevelSoundEvent_...) at a block.
func (w *World) Sound(p world.BlockPos, sound string) {
	at := middle(p)
	w.s.send(w.watching(p), protocol.LevelSoundEventPacket_NonActorSound(sound, at, false, -1))
}

// PlaySound plays a sound of the game or a resource pack by its name, such as "random.levelup", for everyone near.
func (w *World) PlaySound(at Vec3, name string, volume, pitch float64) {
	w.s.send(w.watching(blockAt(at)), protocol.PlaySoundPacket_Create(name, at.X, at.Y, at.Z, volume, pitch, 0, false, nil, nil, nil, nil))
}

// Particle shows a particle of the game or a resource pack by its name, such as "minecraft:heart_particle", to everyone near.
func (w *World) Particle(at Vec3, name string) {
	w.s.send(w.watching(blockAt(at)), protocol.SpawnParticleEffectPacket_Create(0, -1, at, name, nil))
}

func (w *World) blockSound(p world.BlockPos, sound string, id block.ID) {
	at := middle(p)
	w.s.sendFor(w.watching(p), func(proto int64) []protocol.Packet {
		return []protocol.Packet{protocol.LevelSoundEventPacket_NonActorSound(sound, at, false, int64(block.ForProtocol(int32(proto)).Network(id)))}
	})
}

// ---- the data of chests, signs, heads, ...

// Tile returns a copy of the data that belongs to a block, or nil.
func (w *World) Tile(p world.BlockPos) *nbt.Compound {
	c := w.column(p.Chunk())
	if b := c.boxes[p]; b != nil {
		b.store()
	}
	if t := c.Tiles[p]; t != nil {
		return t.Clone()
	}
	return nil
}

// SetTile gives a block data. Items in it are replaced as well.
func (w *World) SetTile(p world.BlockPos, t *nbt.Compound) {
	c := w.column(p.Chunk())
	w.closeBox(c, p)
	if t == nil {
		t = nbt.NewCompound()
	}
	w.putTile(p, t.Clone())
}

func (w *World) putTile(p world.BlockPos, t *nbt.Compound) {
	c := w.column(p.Chunk())
	t.SetInt("x", int64(p.X)).SetInt("y", int64(p.Y)).SetInt("z", int64(p.Z))
	c.Tiles[p] = t
	c.OtherChanged = true
	c.Version++
	public := t.Clone()
	public.Remove(hiddenTileTags...)
	for v := range c.viewers {
		v.Send(protocol.BlockActorDataPacket_Create(netPos(p), protocol.NewCacheableNbt(public)))
	}
}

// ---- things that happen later

type laterWork struct {
	at  int64
	run func()
}

// later does something in this world after some ticks.
func (w *World) later(ticks int64, f func()) {
	w.work = append(w.work, laterWork{w.now + ticks, f})
}

func (w *World) runLater() {
	due := w.work
	w.work = nil
	for _, l := range due {
		if l.at > w.now {
			w.work = append(w.work, l)
		} else {
			l.run()
		}
	}
}

// ---- maps from before the game saved how fences and stairs are joined

func joinsAnywhere(l *world.Paletted) bool {
	_, _, palette := l.Data()
	return slices.ContainsFunc(palette, func(v uint32) bool { return block.ID(v).Joins() })
}

// joinInside joins the blocks of a chunk that was just read, without counting it as changed.
func joinInside(c *world.Chunk) {
	b, v := c.BlocksChanged, c.Version
	defer func() { c.BlocksChanged, c.Version = b, v }()
	for i, s := range c.Subs {
		if len(s.Layers) == 0 || !joinsAnywhere(s.Layers[0]) {
			continue
		}
		base := world.MinY + int32(i)*16
		for n := int32(0); n < 4096; n++ {
			x, y, z := n&15, base+n>>8, n>>4&15
			id := c.Block(uint8(x), y, uint8(z), 0)
			if !id.Joins() {
				continue
			}
			near := func(dx, dy, dz int32) block.ID {
				if x+dx < 0 || x+dx > 15 || z+dz < 0 || z+dz > 15 {
					return block.Missing
				}
				return c.Block(uint8(x+dx), y+dy, uint8(z+dz), 0)
			}
			if j := id.Join(near); j != id {
				c.SetBlock(uint8(x), y, uint8(z), 0, j)
			}
		}
	}
}

// joinBorders does the same between a new chunk and its neighbours.
func (w *World) joinBorders(pos world.ChunkPos) {
	for f := block.North; f <= block.East; f++ {
		dx, _, dz := f.Offset()
		other := world.ChunkPos{X: pos.X + dx, Z: pos.Z + dz}
		if w.chunks[other] != nil {
			w.joinBorder(pos, f)
			w.joinBorder(other, f.Opposite())
		}
	}
}

func (w *World) joinBorder(pos world.ChunkPos, f block.Face) {
	c := w.chunks[pos]
	b, v := c.BlocksChanged, c.Version
	changed := false
	for i, s := range c.Subs {
		if len(s.Layers) == 0 || !joinsAnywhere(s.Layers[0]) {
			continue
		}
		for n := int32(0); n < 256; n++ {
			x, z := n&15, n&15
			switch f {
			case block.North:
				z = 0
			case block.South:
				z = 15
			case block.West:
				x = 0
			case block.East:
				x = 15
			}
			y := world.MinY + int32(i)*16 + n>>4
			id := c.Block(uint8(x), y, uint8(z), 0)
			if !id.Joins() {
				continue
			}
			p := world.BlockPos{X: pos.X*16 + x, Y: y, Z: pos.Z*16 + z}
			if j := id.Join(w.near(p)); j != id {
				c.SetBlock(uint8(x), y, uint8(z), 0, j)
				changed = true
				for v := range c.viewers {
					if v.Protocol() >= protocol.PROTOCOL_1_26_50 { // older ones see no difference
						v.sendBlock(p, j)
					}
				}
			}
		}
	}
	if c.BlocksChanged = b; !changed {
		c.Version = v
	}
}
