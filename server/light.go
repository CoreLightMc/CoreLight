package server

import (
	"math"

	"corelight/block"
	"corelight/world"
)

// Light isn't stored anywhere. When something wants to know it, the way back to the nearest lamp and to the sky is searched.
// That's rare: a few plants per tick look, and most of them see the sky.

const unknownHeight = math.MinInt16

// SetBlock keeps what the column knows about its sky up to date.
func (c *column) SetBlock(x uint8, y int32, z uint8, layer int, id block.ID) {
	if c.sky != nil {
		c.sky[int(x&15)<<4|int(z&15)] = unknownHeight
	}
	c.Chunk.SetBlock(x, y, z, layer, id)
}

// skyAt is the height above which nothing stops the sun.
func (c *column) skyAt(x, z uint8) int32 {
	if c.sky == nil {
		c.sky = new([256]int16)
		for i := range c.sky {
			c.sky[i] = unknownHeight
		}
	}
	h := &c.sky[int(x&15)<<4|int(z&15)]
	if *h != unknownHeight {
		return int32(*h)
	}
	y := c.Highest(x, z)
	for y >= world.MinY && !c.Block(x, y, z, 0).Shades() {
		y--
	}
	*h = int16(y)
	return y
}

// lightSearch goes backwards from a block: what comes from a lamp n steps away has lost n of its light, more in water.
type lightSearch struct {
	seen  [31 * 31 * 31]uint32
	round uint32
	queue [16][]world.BlockPos
}

// lightAt returns the light from blocks, or from the sky at noon, or the brighter one of both. It stops looking when it has found enough.
func (w *World) lightAt(p world.BlockPos, blocks, sky bool, enough int) int {
	if p.Y >= world.MaxY {
		if sky {
			return 15
		}
		return 0
	}
	if p.Y < world.MinY {
		return 0
	}
	if w.lights == nil {
		w.lights = &lightSearch{}
	}
	s := w.lights
	if s.round++; s.round == 0 {
		clear(s.seen[:])
		s.round = 1
	}
	for i := range s.queue {
		s.queue[i] = s.queue[i][:0]
	}
	s.queue[0] = append(s.queue[0], p)
	best := 0
	var c *column
	var cp world.ChunkPos
	for lost := 0; lost < 15-best && best < enough; lost++ {
		for i := 0; i < len(s.queue[lost]); i++ {
			at := s.queue[lost][i]
			mark := &s.seen[((at.X-p.X+15)*31+(at.Y-p.Y+15))*31+at.Z-p.Z+15]
			if *mark == s.round {
				continue
			}
			*mark = s.round
			if c == nil || cp != at.Chunk() {
				if cp = at.Chunk(); w.chunks[cp] == nil {
					c = nil
					continue
				}
				c = w.chunks[cp]
			}
			x, z := uint8(at.X&15), uint8(at.Z&15)
			if sky && at.Y > c.skyAt(x, z) {
				best = max(best, 15-lost)
				if best >= enough {
					return best
				}
			}
			id := c.Block(x, at.Y, z, 0)
			if blocks {
				if best = max(best, id.Light()-lost); best >= enough {
					return best
				}
			}
			next := lost + max(1, id.LightFilter())
			if next >= 15-best {
				continue
			}
			for f := block.Down; f <= block.East; f++ {
				if to := side(at, f); to.Y >= world.MinY && to.Y < world.MaxY {
					s.queue[next] = append(s.queue[next], to)
				}
			}
		}
	}
	return best
}

// BlockLight is the light that lamps, torches, lava, ... give a block, from 0 to 15.
func (w *World) BlockLight(p world.BlockPos) int { return w.lightAt(p, true, false, 15) }

// SkyLight is the light of the sky at a block, now.
func (w *World) SkyLight(p world.BlockPos) int {
	return max(0, w.lightAt(p, false, true, 15)-w.dark())
}

// Light is how bright it is at a block now, from 0 to 15.
func (w *World) Light(p world.BlockPos) int { return max(w.BlockLight(p), w.SkyLight(p)) }

// bright tells whether it's now at least as light as that.
func (w *World) bright(p world.BlockPos, level int) bool {
	d := w.dark()
	return level+d <= 15 && w.lightAt(p, false, true, level+d) >= level+d || w.lightAt(p, true, false, level) >= level
}

// brightByDay tells whether it's at least as light as that when the sun shines.
func (w *World) brightByDay(p world.BlockPos, level int) bool {
	return w.lightAt(p, true, true, level) >= level
}

// sun is where the sun stands: 0 at noon, 0.5 at midnight.
func (w *World) sun() float64 {
	t := float64((w.time%dayTicks+dayTicks)%dayTicks) / dayTicks
	if t < 0.25 {
		t += 0.75
	} else {
		t -= 0.25
	}
	return t + ((1-(math.Cos(t*math.Pi)+1)/2)-t)/3
}

const dayTicks = 24000

// dark is how much of the sky's light the night takes.
func (w *World) dark() int {
	return int(math.Max(0, math.Min(1, -(math.Cos(w.sun()*2*math.Pi)*2-0.5))) * 11)
}
