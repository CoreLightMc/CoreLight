package server

import (
	"slices"

	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// Items go from players to chests, to the ground and back. If only one side is saved and then the process is killed, they are
// there twice, or gone. So it's noted which players and chunks have exchanged something since they were saved. When one of them is
// saved, so are the others, in the same moment.
//
// All of them are in the same world: who leaves a world is saved before.

// keepsData tells whether what the player has is saved at all.
func (p *Player) keepsData() bool {
	return p.data != nil && p.s.Conf.SavePlayerData && p.joined.Load() && !p.Simulated()
}

// exchange notes that items went between the player and something in the chunk.
func (p *Player) exchange(c *column) {
	if c == nil || !p.keepsData() || p.loc.World.ReadOnly() {
		return
	}
	if _, ok := p.exchanged[c]; ok {
		return
	}
	if p.exchanged == nil {
		p.exchanged = map[*column]struct{}{}
	}
	if c.by == nil {
		c.by = map[*Player]struct{}{}
	}
	p.exchanged[c], c.by[p] = struct{}{}, struct{}{}
}

// join notes that an item went from one chunk to another.
func (c *column) join(o *column) {
	if c == o || c == nil || o == nil {
		return
	}
	if c.with == nil {
		c.with = map[*column]struct{}{}
	}
	if o.with == nil {
		o.with = map[*column]struct{}{}
	}
	c.with[o], o.with[c] = struct{}{}, struct{}{}
}

// joinPlayer is join for two players, when a plugin has given something of one to the other.
func (p *Player) joinPlayer(o *Player) {
	if p == o || !p.keepsData() || !o.keepsData() {
		return
	}
	if p.with == nil {
		p.with = map[*Player]struct{}{}
	}
	if o.with == nil {
		o.with = map[*Player]struct{}{}
	}
	p.with[o], o.with[p] = struct{}{}, struct{}{}
}

// move is a slot of a player or a chunk that has got more or less of an item. Plugins move items by taking them here and putting them
// there. So if one loses something in the same tick in which another gets the same, it's taken for an exchange. Sometimes it's none,
// and then they are saved together without need.
type move struct {
	p    *Player // or nil
	c    *column // or nil
	name string
	more bool
}

// noteMove notes the change of a slot. Only the last thousands of one tick matter.
func (w *World) noteMove(p *Player, c *column, before, after item.Stack) {
	if w == nil || len(w.moves) >= 4096 || w.ReadOnly() || p != nil && !p.keepsData() || before.Equal(after) {
		return
	}
	if before.SameType(after) {
		w.moves = append(w.moves, move{p, c, after.Name, after.Count > before.Count})
		return
	}
	if !before.Empty() {
		w.moves = append(w.moves, move{p, c, before.Name, false})
	}
	if !after.Empty() {
		w.moves = append(w.moves, move{p, c, after.Name, true})
	}
}

// settleMoves finds the exchanges since the last time.
func (w *World) settleMoves() {
	if len(w.moves) == 0 {
		return
	}
	first, mixed := w.moves[0], false
	for _, m := range w.moves[1:] {
		mixed = mixed || m.p != first.p || m.c != first.c
	}
	if mixed {
		w.pairMoves()
	}
	clear(w.moves)
	w.moves = w.moves[:0]
}

func (w *World) pairMoves() {
	type side struct {
		p *Player
		c *column
	}
	type sides struct{ less, more []side }
	byName := map[string]*sides{}
	for _, m := range w.moves {
		s := byName[m.name]
		if s == nil {
			s = &sides{}
			byName[m.name] = s
		}
		list := &s.less
		if m.more {
			list = &s.more
		}
		if who := (side{m.p, m.c}); !slices.Contains(*list, who) {
			*list = append(*list, who)
		}
	}
	for _, s := range byName {
		for _, a := range s.less {
			for _, b := range s.more {
				switch {
				case a.p != nil && b.p != nil:
					a.p.joinPlayer(b.p)
				case a.p != nil:
					a.p.exchange(b.c)
				case b.p != nil:
					b.p.exchange(a.c)
				default:
					a.c.join(b.c)
				}
			}
		}
	}
}

// trades is called before the player uses something in these chunks, and the result after it. If this has changed what the player has,
// they are saved together.
func (p *Player) trades(at ...world.ChunkPos) (done func()) {
	w, before := p.loc.World, p.itemChanges
	return func() {
		if p.itemChanges == before || p.loc.World != w {
			return
		}
		for _, pos := range at {
			if c := w.chunks[pos]; c != nil && c.Changed() {
				p.exchange(c)
			}
		}
	}
}

// save saves the player, and what has exchanged items with them.
func (p *Player) save() {
	w := p.home.Load()
	if w != nil {
		w.settleMoves()
	}
	if w != nil && len(p.exchanged)+len(p.with) > 0 {
		w.saveTogether([]*Player{p}, nil)
		return
	}
	p.store()
}

// saveColumn saves a chunk, and what has exchanged items with it.
func (w *World) saveColumn(c *column) {
	w.settleMoves()
	if len(c.by)+len(c.with) > 0 {
		w.saveTogether(nil, []*column{c})
		return
	}
	w.saveChunk(c.at, c)
}

// saveTogether saves players and chunks with everything that they have exchanged items with, directly or through others. Nothing else
// happens in the world meanwhile.
func (w *World) saveTogether(players []*Player, columns []*column) {
	for i, j := 0, 0; i < len(players) || j < len(columns); {
		if i < len(players) {
			p := players[i]
			i++
			for c := range p.exchanged {
				delete(c.by, p)
				if w.chunks[c.at] == c && !slices.Contains(columns, c) {
					columns = append(columns, c)
				}
			}
			clear(p.exchanged)
			for o := range p.with {
				delete(o.with, p)
				if !slices.Contains(players, o) {
					players = append(players, o)
				}
			}
			clear(p.with)
			continue
		}
		c := columns[j]
		j++
		for p := range c.by {
			delete(p.exchanged, c)
			if !slices.Contains(players, p) {
				players = append(players, p)
			}
		}
		clear(c.by)
		for o := range c.with {
			delete(o.with, c)
			if w.chunks[o.at] == o && !slices.Contains(columns, o) {
				columns = append(columns, o)
			}
		}
		clear(c.with)
	}
	columns = slices.DeleteFunc(columns, func(c *column) bool { return !c.Changed() || c.damaged })
	if w.ReadOnly() || len(columns) == 0 && len(players) < 2 {
		for _, p := range players {
			w.s.protect("saving a player", p.store)
		}
		return
	}
	w.writeTogether(players, columns)
}

// setHands saves what the player is moving around at the moment: on the cursor, in the crafting grid and on a table. Normally this goes
// back into the inventory before the player leaves. It's saved with the items that had no room, which are given back at the next time.
func (d *playerData) setHands(p *Player) {
	if d.lost == nil {
		if d.lost = d.tag.GetListTag(lostItems); d.lost == nil {
			d.lost = nbt.NewList()
		}
	}
	l := nbt.NewList(slices.Clone(d.lost.Values)...)
	for _, inv := range p.hands() {
		for _, s := range inv.slots {
			if !s.Empty() {
				l.Append(s.Save(-1))
			}
		}
	}
	d.tag.Remove(lostItems)
	if l.Len() > 0 {
		d.tag.SetTag(lostItems, l)
	}
}

// hands are the places for what the player moves around.
func (p *Player) hands() []*Inventory {
	own := []*Inventory{p.cursor, p.grid}
	if t := p.view.table; t != nil {
		own = append(own, t.Inventory)
	}
	return own
}

// countChanges notes every change of what the player has.
func (p *Player) countChanges(inventories ...*Inventory) {
	for _, inv := range inventories {
		inv.OnChange(func(slot int, before item.Stack) {
			if !before.Equal(inv.Item(slot)) {
				p.itemChanges++
				p.home.Load().noteMove(p, nil, before, inv.Item(slot))
			}
		})
	}
}
