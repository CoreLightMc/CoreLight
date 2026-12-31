package pluginhost

import (
	"sync"
	"time"

	"corelight/block"
	"corelight/server"
	"corelight/world"
)

// Plugins never have players, worlds and other things of the server themselves, only numbers that stand for them. Here is what
// belongs to the numbers. All of them are checked, because a plugin can send any number.

// table holds players or worlds. They stay for some minutes after they are gone, so that a plugin can still ask for a player's name.
type table[T interface {
	comparable
	server.Place
}] struct {
	gone func(T) bool

	mu     sync.RWMutex
	byID   map[int64]*held[T]
	ids    map[T]int64 // only for worlds, which have no number of their own
	last   int64
	looked time.Time
}

type held[T any] struct {
	v    T
	left time.Time // when it was gone
}

const (
	keepGone  = 5 * time.Minute
	lookAgain = 30 * time.Second
)

func (t *table[T]) get(id int64) (v T, ok bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	h := t.byID[id]
	if h == nil {
		return v, false
	}
	return h.v, true
}

// add makes a number stand for something. An id of 0 stands for a new number.
func (t *table[T]) add(id int64, v T) int64 {
	t.mu.RLock()
	if id == 0 {
		id = t.ids[v]
	}
	h := t.byID[id]
	t.mu.RUnlock()
	if h != nil && h.v == v {
		return id
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.byID == nil {
		t.byID, t.ids = map[int64]*held[T]{}, map[T]int64{}
	}
	if id == 0 {
		if id = t.ids[v]; id == 0 {
			t.last++
			id = t.last
			t.ids[v] = id
		}
	}
	t.byID[id] = &held[T]{v: v}
	if now := time.Now(); now.Sub(t.looked) > lookAgain {
		t.looked = now
		for id, h := range t.byID {
			switch {
			case !t.gone(h.v):
			case h.left.IsZero():
				h.left = now
			case now.Sub(h.left) > keepGone:
				delete(t.byID, id)
				delete(t.ids, h.v)
			}
		}
	}
	return id
}

func (c *call) writePlayer(p *server.Player) {
	if p == nil {
		c.w.int(0)
		return
	}
	c.w.int(int(c.l.p.host.players.add(p.ID(), p)))
}

func (c *call) readPlayer(optional bool) *server.Player {
	id := c.r.int()
	if c.failed() || id == 0 && optional {
		return nil
	}
	p, ok := c.l.p.host.players.get(int64(id))
	if !ok {
		if id == 0 {
			c.failf("there is no player")
		} else {
			c.failf("the player has left")
		}
	}
	return p
}

func (c *call) readPlayerHere() *server.Player {
	p := c.readPlayer(false)
	if p != nil && !c.at.Holds(p) {
		c.failf("%s is somewhere else, so this isn't possible here; use Player.run", p.Name())
	}
	return p
}

func (c *call) writeWorld(w *server.World) {
	if w == nil {
		c.w.int(0)
		return
	}
	c.w.int(int(c.l.p.host.worlds.add(0, w)))
}

func (c *call) readWorld(optional bool) *server.World {
	id := c.r.int()
	if c.failed() || id == 0 && optional {
		return nil
	}
	w, ok := c.l.p.host.worlds.get(int64(id))
	switch {
	case !ok && id == 0:
		c.failf("there is no world")
	case !ok || w.Closed():
		c.failf("the world is closed")
	}
	return w
}

func (c *call) readWorldHere() *server.World {
	w := c.readWorld(false)
	if w != nil && !c.failed() && !c.at.Holds(w) {
		c.failf("this isn't the loop of the world %s, so this isn't possible here; use World.run", w.Name())
	}
	return w
}

// writeEntity gives the plugin the entity's own number. Until the plugin has returned, the entity is found by it even if it isn't
// in the world yet or not any more.
func (c *call) writeEntity(e server.Entity) {
	if e == nil {
		c.w.int(0)
		return
	}
	if c.l.seen == nil {
		c.l.seen = map[int64]seenEntity{}
	}
	c.l.seen[e.ID()] = seenEntity{e, c.at}
	c.w.int(int(e.ID()))
}

func (c *call) readEntity() server.Entity {
	id := int64(c.r.int())
	if c.failed() {
		return nil
	}
	if s, ok := c.l.seen[id]; ok && s.at == c.at {
		return s.e
	}
	if w := c.at.World(); w != nil {
		if e := w.Entity(id); e != nil {
			return e
		}
	}
	c.failf("there is no such entity here; it may be gone, or in another world")
	return nil
}

func spotOfEntity(e server.Entity) server.Spot {
	if w := e.Location().World; w != nil {
		return server.SpotOf(w)
	}
	return server.CurrentSpot()
}

func (c *call) writeInventory(inv *server.Inventory) {
	if inv == nil {
		c.w.int(0)
		return
	}
	l := c.l
	for n := len(l.bags) - 1; n >= max(0, len(l.bags)-8); n-- {
		if l.bags[n].inv == inv && l.bags[n].at == c.at {
			c.w.int(int(l.bagBase) + n + 1)
			return
		}
	}
	l.bags = append(l.bags, seenInventory{inv, c.at})
	c.w.int(int(l.bagBase) + len(l.bags))
}

func (c *call) readInventory() *server.Inventory {
	n := int64(c.r.int()) - c.l.bagBase - 1
	if c.failed() {
		return nil
	}
	if n < 0 || n >= int64(len(c.l.bags)) || c.l.bags[n].at != c.at {
		c.failf("an inventory is only good until the function that got it returns; ask for it again")
		return nil
	}
	return c.l.bags[n].inv
}

// Blocks

// For plugins the numbers begin with 1, because 0 stands for none.
func (c *call) writeBlock(b block.ID) { c.w.int(int(b) + 1) }

func (c *call) writeBlockOrNone(b *block.ID) {
	if b == nil {
		c.w.int(0)
	} else {
		c.writeBlock(*b)
	}
}

func (c *call) readBlockOrNone() *block.ID {
	was := c.r.b
	if c.r.int() == 0 {
		return nil
	}
	c.r.b = was
	b := c.readBlock()
	return &b
}

func (c *call) readBlock() block.ID {
	n := c.r.int() - 1
	if n < 0 || n >= block.Count() {
		c.failf("%d isn't a block; such numbers can't be saved", n)
		return 0
	}
	return block.ID(n)
}

// Menus and tasks

type menu struct {
	*server.ChestMenu
	id int64
}

func (c *call) writeMenu(m *menu) { c.w.int(int(m.id)) }

func (c *call) readMenu() *menu {
	m := c.l.menus[int64(c.r.int())]
	switch {
	case c.failed():
		return nil
	case m == nil:
		c.failf("there is no such menu; was it deleted?")
		return nil
	}
	if v := m.Viewers(); len(v) > 0 && !c.at.Holds(v[0]) {
		c.failf("someone in another world looks into the menu")
	}
	return m
}

type task struct {
	id   int64
	task *server.Task
}

func (c *call) writeTask(t *task) { c.w.int(int(t.id)) }

// readTask never fails: a task that has run is forgotten, but plugins may cancel it all the same.
func (c *call) readTask() *task {
	id := int64(c.r.int())
	c.l.mu.Lock()
	defer c.l.mu.Unlock()
	return &task{id, c.l.tasks[id].Value()}
}

// Places

func (c *call) writeVec3(v server.Vec3) {
	c.w.float(v.X)
	c.w.float(v.Y)
	c.w.float(v.Z)
}

func (c *call) readVec3() server.Vec3 {
	return server.Vec3{X: c.r.float(), Y: c.r.float(), Z: c.r.float()}
}

func (c *call) writeBlockPos(p world.BlockPos) {
	c.w.int(int(p.X))
	c.w.int(int(p.Y))
	c.w.int(int(p.Z))
}

func (c *call) readBlockPos() world.BlockPos {
	x, y, z := c.r.int(), c.r.int(), c.r.int()
	const most = 1 << 30
	if x < -most || x > most || y < -most || y > most || z < -most || z > most {
		c.failf("the block %d %d %d is too far away", x, y, z)
		return world.BlockPos{}
	}
	return world.BlockPos{X: int32(x), Y: int32(y), Z: int32(z)}
}

func (c *call) writeLocation(l server.Location) {
	c.writeWorld(l.World)
	c.writeVec3(l.Pos)
	c.w.float(float64(l.Yaw))
	c.w.float(float64(l.Pitch))
}

func (c *call) readLocation() (l server.Location) {
	l.World = c.readWorld(false)
	l.Pos = c.readVec3()
	setFloat(&l.Yaw, c.r.float())
	setFloat(&l.Pitch, c.r.float())
	return l
}

func setFloat[T ~float32 | ~float64](to *T, v float64) { *to = T(v) }
