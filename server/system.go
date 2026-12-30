package server

import (
	"time"

	"corelight/block"
	"corelight/world"
)

// A system is a part of the game that a world runs besides its core. Growing plants are one; the thinking of mobs and natural
// spawning would be others. The core doesn't know what they do. It gives them three things:
//
//   - A turn in the world's loop, where they may use everything in the world. All systems together get what is left of the first
//     half of a tick. When that is over they stop, and go on from there in the next tick. So a world with too much of this has
//     plants that grow later or mobs that think later, but its ticks stay in time.
//   - Word of every entity that comes into the world, also from the disk, so that they can keep a list of those they care for.
//   - Areas, which are pictures of blocks for long calculations outside the loop.
//
// A system keeps its own data. A world without systems does nothing for them.
type system struct {
	name  string
	every int64 // ticks from one turn to the next
	turn  func(*turn)
	came  func(Entity) // may be nil

	next int64
	cut  int64 // how often there was no time left
}

// turn is the time that a system has in a tick.
type turn struct {
	w     *World
	until time.Time
	n     int
	over  bool
}

const (
	systemsUntil = tickTime / 2     // since the tick began
	systemsLeast = time.Millisecond // but at least so long for each, or else they would stand still in a busy world
)

// more tells whether there's time for another piece. Pieces should be small: nobody can interrupt them.
func (t *turn) more() bool {
	if t.n++; t.n%8 == 0 && !t.over { // looking at the clock takes time as well
		t.over = !time.Now().Before(t.until)
	}
	return !t.over
}

// addSystem starts a system. It gets to know all entities that are there already.
func (w *World) addSystem(s *system) {
	w.mine()
	s.every = max(1, s.every)
	s.next = w.now + 1
	w.systems = append(w.systems, s)
	if s.came != nil {
		for _, e := range w.entities {
			s.came(e)
		}
	}
}

func (w *World) removeSystem(s *system) {
	w.mine()
	for i, o := range w.systems {
		if o == s {
			w.systems = append(w.systems[:i:i], w.systems[i+1:]...) // it may be the turn of one of them
			return
		}
	}
}

func (w *World) tickSystems(begun time.Time) {
	list := w.systems
	for i := range list {
		s := list[(int64(i)+w.now)%int64(len(list))] // so that nobody is always the last
		if w.now < s.next {
			continue
		}
		s.next = w.now + s.every
		t := turn{w: w, until: begun.Add(systemsUntil)}
		if least := time.Now().Add(systemsLeast); t.until.Before(least) {
			t.until = least
		}
		at := w.clock.begin("systems", s.name)
		w.s.protect(s.name, func() { s.turn(&t) })
		w.clock.end(at)
		if t.over {
			s.cut++
		}
	}
}

func (w *World) tellSystems(e Entity) {
	for _, s := range w.systems {
		if s.came != nil {
			w.s.protect(s.name, func() { s.came(e) })
		}
	}
}

// Area is a picture of the blocks in a part of a world. It never changes, so unlike the world it can be used from everywhere, for
// example to look for a way in Compute. When the result comes back, the world may have changed.
type Area struct {
	from, to world.ChunkPos
	chunks   []*world.Chunk // nil where nothing is loaded
}

// mostArea is how many chunks an Area can have on each side.
const mostArea = 33

// Area takes a picture of all chunks between two points, over the whole height. It's nil if they are more than 512 blocks apart.
// Nothing is loaded for it: unknown chunks are full of block.Missing. As long as nothing changes, all pictures of a chunk share
// their memory, so it's fine to take many.
func (w *World) Area(a, b world.BlockPos) *Area {
	w.mine()
	p, q := a.Chunk(), b.Chunk()
	from, to := world.ChunkPos{X: min(p.X, q.X), Z: min(p.Z, q.Z)}, world.ChunkPos{X: max(p.X, q.X), Z: max(p.Z, q.Z)}
	if int64(to.X)-int64(from.X) >= mostArea || int64(to.Z)-int64(from.Z) >= mostArea {
		return nil
	}
	out := &Area{from: from, to: to}
	for x := from.X; x <= to.X; x++ {
		for z := from.Z; z <= to.Z; z++ {
			c := w.chunks[world.ChunkPos{X: x, Z: z}]
			if c == nil {
				out.chunks = append(out.chunks, nil)
				continue
			}
			if c.picture == nil || c.picture.Version != c.Version {
				c.picture = c.Blocks()
			}
			out.chunks = append(out.chunks, c.picture)
		}
	}
	return out
}

// Block returns the block at a position, or block.Missing outside the area.
func (a *Area) Block(p world.BlockPos) block.ID {
	c := p.Chunk()
	if c.X < a.from.X || c.X > a.to.X || c.Z < a.from.Z || c.Z > a.to.Z {
		return block.Missing
	}
	if p.Y < world.MinY || p.Y >= world.MaxY {
		return block.Air()
	}
	chunk := a.chunks[int(c.X-a.from.X)*int(a.to.Z-a.from.Z+1)+int(c.Z-a.from.Z)]
	if chunk == nil {
		return block.Missing
	}
	return chunk.Block(uint8(p.X&15), p.Y, uint8(p.Z&15), 0)
}
