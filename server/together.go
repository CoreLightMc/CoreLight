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
	if w := p.home.Load(); w != nil && len(p.exchanged) > 0 {
		w.saveTogether([]*Player{p}, nil)
		return
	}
	p.store()
}

// saveColumn saves a chunk, and what has exchanged items with it.
func (w *World) saveColumn(c *column) {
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
	for _, p := range players {
		w.s.protect("saving a player", p.store)
	}
	for _, c := range columns {
		if c.Changed() && !c.damaged && !w.ReadOnly() {
			w.saveChunk(c.at, c)
		}
	}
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
			}
		})
	}
}
