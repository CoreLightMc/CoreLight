package server

import (
	"corelight/network"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
)

// What moves is seen by many. If every movement went to every player who sees it as a packet of its own, a world with 500 players
// next to each other would send 250,000 packets in every tick. So movements are collected per chunk, and at the end of the tick
// everyone gets one batch with those of all the chunks around them. A chunk's movements are encoded and compressed once for all.
//
// What is far away can be seen moving less often: the client fills the steps in between. Nothing gets lost that way, because who
// stops is still sent with the next step.

// ---- who sees whom

func (p *Player) see(o *Player) {
	if _, ok := p.seen[o]; !ok {
		p.seen[o] = struct{}{}
		o.watchers = append(o.watchers, p)
	}
}

func (p *Player) unsee(o *Player) {
	if _, ok := p.seen[o]; !ok {
		return
	}
	delete(p.seen, o)
	for i, q := range o.watchers {
		if q == p {
			last := len(o.watchers) - 1
			o.watchers[i], o.watchers[last] = o.watchers[last], nil
			o.watchers = o.watchers[:last]
			return
		}
	}
}

func (p *Player) unseeAll() {
	for o := range p.seen {
		p.unsee(o)
	}
}

// ---- who is near

// playersNear calls f for the players whose place is at most so far away on each axis, and maybe for some more, until f returns
// false. Things that lie around ask for this in every tick, so it doesn't look at everyone.
func (w *World) playersNear(at Vec3, far float64, f func(*Player) bool) {
	if len(w.players) <= 8 {
		for _, p := range w.players {
			if !f(p) {
				return
			}
		}
		return
	}
	if w.places == nil {
		w.places = make(map[world.ChunkPos][]*Player, len(w.players))
		for _, p := range w.players {
			c := p.loc.Block().Chunk()
			w.places[c] = append(w.places[c], p)
		}
	}
	places := w.places // f may move someone, and then there will be another one
	lo, hi := blockAt(Vec3{X: at.X - far, Z: at.Z - far}).Chunk(), blockAt(Vec3{X: at.X + far, Z: at.Z + far}).Chunk()
	for x := lo.X; x <= hi.X; x++ {
		for z := lo.Z; z <= hi.Z; z++ {
			for _, p := range places[world.ChunkPos{X: x, Z: z}] {
				if !f(p) {
					return
				}
			}
		}
	}
}

// setPlace changes where the player is.
func (p *Player) setPlace(to Location) {
	if w := p.home.Load(); w != nil {
		w.places = nil
	}
	p.loc = to
}

// ---- movements

// trail is the last movement of something, for those who haven't got it yet.
type trail struct {
	owner  *Player // or nil
	id     int64
	col    *column // where it's listed
	at     int64   // the tick
	place  packet.Packet
	push   packet.Packet // its speed, for entities
	pushed int64
	round  int64 // so that it isn't sent twice
}

const slowest = 4 // ticks between two steps of what is farthest away

func (w *World) leaveTrail(t *trail, c *column) {
	if t.col == c {
		return
	}
	t.col = c
	c.trails = append(c.trails, t)
	if !c.busy {
		c.busy = true
		w.busy = append(w.busy, c)
	}
}

// stepsApart is how many ticks are between the steps that a player sees in a chunk. crowded is how much is going on around the player.
func stepsApart(dx, dz int32, crowded int) int64 {
	far := max(dx, -dx, dz, -dz)
	switch full := int32(3 >> crowded); { // 3 chunks, 1 or 0
	case far <= full:
		return 1
	case far <= 2*full+1:
		return 2
	}
	return slowest
}

const mostCrowded = 2

// sendTrails gives everyone the movements around them.
func (w *World) sendTrails() {
	keep := w.busy[:0]
	for _, c := range w.busy {
		live := c.trails[:0]
		for _, t := range c.trails {
			switch {
			case t.col != c || t.round == w.now:
			case w.now-max(t.at, t.pushed) >= slowest:
				t.col = nil
			default:
				t.round = w.now
				live = append(live, t)
			}
		}
		clear(c.trails[len(live):])
		if c.trails = live; len(live) == 0 {
			c.busy, c.trails = false, nil
			continue
		}
		keep = append(keep, c)
		w.sendTrailsOf(c)
	}
	clear(w.busy[len(keep):])
	w.busy = keep
	limit := w.s.Conf.MovesPerTick
	for _, p := range w.players {
		if len(p.frame) > 0 {
			p.conn.SendMany(p.frame, p.id)
			p.frame = make([]*network.Shared, 0, len(p.frame)+4)
		}
		p.behind = false
		// The number goes up and down with the ticks in which the far ones are sent, so look at some of them together.
		if w.now%(2*slowest) == 0 {
			switch most := limit * 2 * slowest; {
			case p.steps > most && p.crowded < mostCrowded:
				p.crowded, p.behind = p.crowded+1, true
			case p.steps < most/3 && p.crowded > 0:
				p.crowded, p.behind = p.crowded-1, true
			}
			p.steps = 0
		}
	}
}

func (w *World) sendTrailsOf(c *column) {
	to := c.watching()
	if len(to) == 0 {
		return
	}
	var made [slowest + 1][]*network.Shared // by the number of ticks they are about
	var done [slowest + 1]bool
	var count [slowest + 1]int
	at := c.at
	for _, p := range to {
		every := stepsApart(at.X-p.center.X, at.Z-p.center.Z, p.crowded)
		if p.behind { // the pace has changed, so something may be missing
			every = slowest
		} else if (w.now+int64(at.X+at.Z)&(slowest-1))%every != 0 {
			continue
		}
		if !done[every] {
			done[every] = true
			made[every], count[every] = w.share(c.trails, w.now-every)
		}
		if n := count[every]; n > 1 || n == 1 && !(len(c.trails) == 1 && c.trails[0].owner == p) {
			if len(p.hidden) > 0 {
				w.sendVisible(p, c.trails, w.now-every)
				continue
			}
			p.frame = append(p.frame, made[every]...)
			p.steps += n
		}
	}
}

// share makes packets out of the movements after a tick.
func (w *World) share(l []*trail, after int64) (out []*network.Shared, n int) {
	const most = 400 // packets
	of, pks := make([]int64, 0, len(l)), make([]packet.Packet, 0, len(l))
	cut := func() {
		if len(pks) > 0 {
			out = append(out, network.ShareAbout(of, pks))
			of, pks = nil, nil
		}
	}
	for _, t := range l {
		if t.at > after && t.place != nil {
			of, pks, n = append(of, t.id), append(pks, t.place), n+1
		}
		if t.pushed > after && t.push != nil {
			of, pks, n = append(of, t.id), append(pks, t.push), n+1
		}
		if len(pks) >= most {
			cut()
		}
	}
	cut()
	return out, n
}

// sendVisible is for players who don't see everyone.
func (w *World) sendVisible(p *Player, l []*trail, after int64) {
	var pks []packet.Packet
	for _, t := range l {
		if _, hidden := p.hidden[t.id]; hidden || t.owner == p {
			continue
		}
		if t.at > after && t.place != nil {
			pks = append(pks, t.place)
		}
		if t.pushed > after && t.push != nil {
			pks = append(pks, t.push)
		}
	}
	p.Send(pks...)
	p.steps += len(pks)
}

// oneByOne tells whether plugins want to look at every packet.
func (s *Server) oneByOne() bool { return hasHandlers[PacketSendEvent](s) }
