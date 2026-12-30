package server

import (
	"math/rand/v2"
	"slices"
	"strings"

	"corelight/block"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/types"
)

// Many blocks do something by themselves. Water flows some ticks after a change; that is scheduled. Plants grow and ice melts at random
// moments: in every tick some places near the players are picked, and the block there may do something.

// mostDue is how many scheduled blocks a world handles in a tick. The rest waits for the next one.
const mostDue = 5000

type schedule struct {
	when map[world.BlockPos]int64
	due  map[int64][]world.BlockPos
	now  []world.BlockPos
}

// Schedule lets a block do its next step after some ticks, if it has something to do: water flows on, fire spreads, a pressure plate comes up.
// Of several times for one block the first counts.
func (w *World) Schedule(p world.BlockPos, ticks int64) {
	s := &w.plan
	at := w.now + max(1, ticks)
	if old, ok := s.when[p]; ok && old <= at {
		return
	}
	if s.when == nil {
		s.when, s.due = map[world.BlockPos]int64{}, map[int64][]world.BlockPos{}
	}
	s.when[p] = at
	s.due[at] = append(s.due[at], p)
}

func (w *World) tickScheduled() {
	s := &w.plan
	if list := s.due[w.now]; list != nil {
		s.now = append(s.now, list...)
		delete(s.due, w.now)
	}
	n := min(len(s.now), mostDue)
	if n == 0 {
		return
	}
	todo := slices.Clone(s.now[:n])
	s.now = append(s.now[:0], s.now[n:]...)
	for _, p := range todo {
		if at, ok := s.when[p]; !ok || at > w.now {
			continue // it had its turn already
		}
		delete(s.when, p)
		c := w.chunks[p.Chunk()]
		if c == nil {
			continue
		}
		if len(c.viewers) == 0 { // nobody sees it: wait until someone comes, or until the chunk is unloaded
			w.Schedule(p, 20)
			continue
		}
		w.s.protect("scheduled tick of a block", func() { w.step(p, w.loaded(p)) })
	}
}

// step is what a block does after the time it has asked for.
func (w *World) step(p world.BlockPos, id block.ID) {
	switch {
	case id.Liquid():
		w.flow(p, id)
	case id.Name() == "minecraft:frosted_ice":
		w.frostedIce(p, id)
	case id.Coral():
		w.coral(p, id)
	case id.Name() == "minecraft:fire":
		w.fire(p, id)
	case id.Name() == "minecraft:composter":
		if id.Int("composter_fill_level") == 7 {
			w.change(p, id.WithInt("composter_fill_level", 8))
			w.Sound(p, types.LevelSoundEvent_BLOCK_COMPOSTER_READY)
		}
	case id.Name() == "minecraft:beacon":
		w.beacon(p, id)
	case id.Plate():
		w.plate(p, id)
	case id.Name() == "minecraft:campfire" || id.Name() == "minecraft:soul_campfire":
		w.cook(p, id)
	case strings.HasPrefix(id.Name(), "minecraft:daylight_detector"):
		w.daylight(p, id)
	}
}

// ---- random ticks

// ticking finds the chunks near players in which things grow.
func (w *World) ticking() []*column {
	r := int32(w.s.Conf.Ticking.Radius)
	seen := map[*column]struct{}{}
	var out []*column
	for _, p := range w.players {
		if !p.joined.Load() {
			continue
		}
		at := blockAt(p.loc.Pos).Chunk()
		for x := at.X - r; x <= at.X+r; x++ {
			for z := at.Z - r; z <= at.Z+r; z++ {
				c := w.chunks[world.ChunkPos{X: x, Z: z}]
				if c == nil || (x-at.X)*(x-at.X)+(z-at.Z)*(z-at.Z) > r*r {
					continue
				}
				if _, ok := seen[c]; !ok && !c.damaged {
					seen[c] = struct{}{}
					out = append(out, c)
				}
			}
		}
	}
	return out
}

// grows is the system of what happens at random moments. In a busy world the chunks wait for their next chance a little longer.
func (w *World) grows(t *turn) {
	n := w.s.Conf.Ticking.Blocks
	if n <= 0 || w.s.Conf.Ticking.Radius <= 0 || w.NothingGrows {
		return
	}
	if w.now%10 == 0 || w.nowTicking == nil {
		w.nowTicking = w.ticking()
	}
	for range w.nowTicking {
		if !t.more() {
			return
		}
		w.growing++
		c := w.nowTicking[w.growing%len(w.nowTicking)]
		if w.chunks[c.at] != c {
			continue
		}
		for i, sub := range c.Subs {
			if len(sub.Layers) == 0 {
				continue
			}
			_, _, palette := sub.Layers[0].Data()
			if !slices.ContainsFunc(palette, func(v uint32) bool { return w.s.ticks(block.ID(v)) }) {
				continue
			}
			for range n {
				r := rand.Uint32()
				x, y, z := uint8(r&15), uint8(r>>4&15), uint8(r>>8&15)
				if id := block.ID(sub.Layers[0].At(x, y, z)); w.s.ticks(id) {
					p := world.BlockPos{X: c.at.X*16 + int32(x), Y: int32(i)*16 + int32(y) + world.MinY, Z: c.at.Z*16 + int32(z)}
					w.s.protect("random tick of "+id.Name(), func() { w.RandomTick(p) })
				}
			}
		}
	}
}

// ticks tells whether the block may do something at random moments; corelight.yml can turn it off for some.
func (s *Server) ticks(id block.ID) bool {
	if !id.Ticks() {
		return false
	}
	if len(s.Conf.Ticking.Not) == 0 {
		return true
	}
	return !slices.Contains(s.Conf.Ticking.Not, id.Name()) && !slices.Contains(s.Conf.Ticking.Not, id.Name()[len("minecraft:"):])
}

// ---- changes that plugins can prevent

// BlockChange is part of the events of blocks that change by themselves.
type BlockChange struct {
	Cancellable
	World *World
	Pos   world.BlockPos
	Old   block.ID
	New   block.ID // plugins may change it
}

func (w *World) becomes(p world.BlockPos, id block.ID) BlockChange {
	return BlockChange{World: w, Pos: p, Old: w.loaded(p), New: id}
}

// apply carries out a change after its event.
func (c *BlockChange) apply() bool {
	if c.Cancelled() || c.World.loaded(c.Pos) != c.Old || c.Old == block.Missing {
		return false
	}
	c.World.SetBlock(c.Pos, c.New)
	c.World.Update(c.Pos)
	return true
}

// grow changes a block because it's growing. by is the player who has helped it, or nil.
func (w *World) grow(p world.BlockPos, id block.ID, by *Player) bool {
	if p.Y < world.MinY || p.Y >= world.MaxY {
		return false
	}
	e := Call(w.s, &BlockGrowEvent{BlockChange: w.becomes(p, id), Player: by})
	return e.apply()
}

func (w *World) spread(p world.BlockPos, id block.ID, from world.BlockPos) bool {
	if p.Y < world.MinY || p.Y >= world.MaxY {
		return false
	}
	e := Call(w.s, &BlockSpreadEvent{BlockChange: w.becomes(p, id), Source: from})
	return e.apply()
}

func (w *World) form(p world.BlockPos, id block.ID, cause world.BlockPos) bool {
	e := Call(w.s, &BlockFormEvent{BlockChange: w.becomes(p, id), Source: cause})
	return e.apply()
}

func (w *World) melt(p world.BlockPos, id block.ID) bool {
	e := Call(w.s, &BlockMeltEvent{BlockChange: w.becomes(p, id)})
	return e.apply()
}

// Break removes a block as if it had broken by itself: what was in it falls out.
func (w *World) Break(p world.BlockPos) {
	id := w.loaded(p)
	if id == block.Missing || id == block.Air() {
		return
	}
	w.fallApart(p, id)
	w.Update(p)
}
