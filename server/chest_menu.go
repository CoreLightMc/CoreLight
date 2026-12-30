package server

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// ChestMenu is a window that looks like a chest but isn't in the world: a shop, a list of kits, someone's inventory.
//
// Nothing in it can be moved, unless OnClick allows it. Several players can look into the same menu if they are in the same
// world; then they also see each other's changes. It may only be used in the loop of that world.
type ChestMenu struct {
	Title string
	// OnClick is called when a player tries to take something out of a slot or to put something in. Without c.Allow() it doesn't
	// happen. Slots with a button don't come here.
	OnClick func(c *Click)
	// OnClose is called when a player no longer looks into the menu, whoever closed it.
	OnClose func(p *Player)

	*Inventory
	buttons map[int]func(*Click)

	mu      sync.Mutex
	viewers map[*Player]*World
}

// Click is what a player wants to do with a slot of a menu.
type Click struct {
	Player *Player
	Menu   *ChestMenu
	Slot   int
	Item   item.Stack // what is in the slot
	New    item.Stack // what would be in it afterwards
	allow  bool
}

// Allow lets the items move.
func (c *Click) Allow() { c.allow = true }

type menuKind struct {
	block, tile string
	window      int64
}

var menuKinds = map[int]menuKind{
	5:  {"hopper", "Hopper", types.WindowTypes_HOPPER},
	9:  {"dropper", "Dropper", types.WindowTypes_DROPPER},
	27: {"chest", "Chest", types.WindowTypes_CONTAINER},
	54: {"chest", "Chest", types.WindowTypes_CONTAINER},
}

// NewChestMenu makes an empty menu. The size is 27 (a chest), 54 (a big chest), 9 (a dropper, 3 by 3) or 5 (a hopper).
func NewChestMenu(title string, size int) *ChestMenu {
	if _, ok := menuKinds[size]; !ok {
		panic(fmt.Sprintf("a chest menu can have 5, 9, 27 or 54 slots, not %d", size))
	}
	return &ChestMenu{Title: title, Inventory: NewInventory(size), buttons: map[int]func(*Click){}, viewers: map[*Player]*World{}}
}

// Button puts an item in a slot that calls f when it's clicked. A nil f takes the button away again and leaves the item.
func (m *ChestMenu) Button(slot int, s item.Stack, f func(c *Click)) {
	if f == nil {
		delete(m.buttons, slot)
	} else {
		m.buttons[slot] = f
	}
	m.SetItem(slot, s)
}

// Reset takes out all items and buttons, to fill the menu with another page.
func (m *ChestMenu) Reset() {
	clear(m.buttons)
	m.Clear()
}

// Viewers returns who looks into the menu.
func (m *ChestMenu) Viewers() []*Player {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.SortedFunc(maps.Keys(m.viewers), func(a, b *Player) int { return int(a.id - b.id) })
}

func (m *ChestMenu) enter(p *Player) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, w := range m.viewers {
		if w != p.loc.World {
			return false
		}
	}
	m.viewers[p] = p.loc.World
	return true
}

func (m *ChestMenu) exit(p *Player) {
	m.mu.Lock()
	delete(m.viewers, p)
	m.mu.Unlock()
}

// openMenu is a menu on a player's screen.
type openMenu struct {
	*ChestMenu
	w     *World
	at    []world.BlockPos // the blocks that only this player sees
	view  *trackedInventory
	tries int
}

// OpenMenu shows a menu, in place of the window that is open now. It returns false if that isn't possible: the player is dead or
// still loading, or somebody in another world looks into the menu.
func (p *Player) OpenMenu(m *ChestMenu) bool {
	p.mine()
	if !p.joined.Load() || p.dead || p.left || p.arriving != nil || p.menuPlace(m.Size() == 54) == nil {
		return false
	}
	p.view.close() // it may be the same menu
	if !m.enter(p) {
		return false
	}
	v, opened := p.view, false
	v.open(func() {
		opened = true
		if p.dead || p.left || !m.enter(p) {
			m.left(p)
			return
		}
		o := &openMenu{ChestMenu: m, w: p.loc.World, at: p.menuPlace(m.Size() == 54)}
		if o.at == nil {
			m.left(p)
			return
		}
		v.menu = o
		k := menuKinds[m.Size()]
		for i, pos := range o.at {
			t := nbt.NewCompound().SetString("id", k.tile).SetInt("x", int64(pos.X)).SetInt("y", int64(pos.Y)).SetInt("z", int64(pos.Z)).SetString("CustomName", m.Title)
			if len(o.at) == 2 {
				t.SetInt("pairx", int64(o.at[1-i].X)).SetInt("pairz", int64(o.at[1-i].Z))
			}
			p.sendBlock(pos, block.Of(k.block))
			p.Send(packet.BlockActorDataPacket_Create(netPos(pos), types.NewCacheableNbt(t)))
		}
		v.showMenu(o)
	})
	if !opened { // it waits for the last window to close
		v.waiting = m
	}
	return true
}

// showMenu opens the window once the client has the blocks.
func (v *inventoryView) showMenu(o *openMenu) {
	o.tries++
	v.p.whenSeen(func() {
		if v.menu != o || o.view != nil {
			return
		}
		v.nextWindow(menuKinds[o.Size()].window)
		o.view = v.track(o.Inventory, v.window)
		v.p.Send(packet.ContainerOpenPacket_BlockInv(v.window, v.windowType, netPos(o.at[0])))
		v.syncThese([]*trackedInventory{o.view})
	})
}

// retryMenu tries again if the client couldn't show the menu, which happens while it's busy with something else.
func (v *inventoryView) retryMenu() bool {
	o := v.menu
	if o == nil || o.view == nil || o.tries >= 3 {
		return false
	}
	v.untrack(o.view)
	o.view = nil
	v.showMenu(o)
	return true
}

func (v *inventoryView) forgetMenu() {
	if m := v.dropMenu(); m != nil {
		m.left(v.p)
	}
}

// dropMenu is forgetMenu without telling the plugin.
func (v *inventoryView) dropMenu() *ChestMenu {
	if m := v.waiting; m != nil {
		v.waiting = nil
		m.exit(v.p)
		return m
	}
	o := v.menu
	if o == nil {
		return nil
	}
	v.menu = nil
	if o.view != nil {
		v.untrack(o.view)
	}
	for _, pos := range o.at { // the real ones
		if id := o.w.loaded(pos); id != block.Missing {
			v.p.sendBlock(pos, id)
			if t := o.w.Tile(pos); t != nil {
				v.p.Send(packet.BlockActorDataPacket_Create(netPos(pos), types.NewCacheableNbt(publicTile(t, v.p.Protocol()))))
			}
		}
	}
	o.exit(v.p)
	return o.ChestMenu
}

func (m *ChestMenu) left(p *Player) {
	m.exit(p)
	if m.OnClose != nil {
		p.s.callback("closing a chest menu", m.OnClose, func() {
			p.s.protect("closing a menu", func() { m.OnClose(p) })
		})
	}
}

// menuPlace finds room for the blocks of a menu near the player, where they aren't seen: behind them if possible.
func (p *Player) menuPlace(double bool) []world.BlockPos {
	w := p.loc.World
	free := func(b world.BlockPos) bool {
		if _, ok := p.known[b.Chunk()]; !ok || b.Y < world.MinY || b.Y >= world.MaxY {
			return false
		}
		c := w.chunks[b.Chunk()]
		return c != nil && c.Tiles[b] == nil
	}
	base := blockAt(p.loc.Pos)
	base.Y = max(world.MinY, min(world.MaxY-1, base.Y))
	for _, turn := range []float64{180, 135, 225, 90, 270, 45, 315, 0} {
		a := (p.loc.Yaw + turn) * math.Pi / 180
		dx, dz := int32(math.Round(-3*math.Sin(a))), int32(math.Round(3*math.Cos(a)))
		for _, dy := range []int32{2, 3, 1, 0, -1, -2, -3} {
			at := []world.BlockPos{{X: base.X + dx, Y: base.Y + dy, Z: base.Z + dz}}
			if double { // the second one is always away from the player
				o := at[0]
				if dx < 0 {
					at[0].X--
				} else {
					o.X++
				}
				at = append(at, o)
			}
			if !slices.ContainsFunc(at, func(b world.BlockPos) bool { return !free(b) }) {
				return at
			}
		}
	}
	return nil
}

// clicks asks the menu whether the changes may happen.
func (v *inventoryView) clicks(changes []SlotChange) bool {
	o := v.menu
	if o == nil || o.view == nil {
		return true
	}
	ok := true
	for _, ch := range changes {
		if ch.Inventory != o.Inventory {
			continue
		}
		c := &Click{Player: v.p, Menu: o.ChestMenu, Slot: ch.Slot, Item: ch.Before, New: ch.After}
		f := o.buttons[ch.Slot]
		if f == nil {
			f = o.OnClick
		}
		if f != nil {
			v.p.s.callback("click in a chest menu", f, func() {
				v.p.s.protect("a click in a menu", func() { f(c) })
			})
		}
		ok = ok && c.allow
	}
	return ok
}

// ---- waiting for the client

type seenWait struct {
	f    func()
	tick int64
}

// whenSeen runs f when the client has dealt with everything that was sent until now, or after two seconds if it doesn't say so.
func (p *Player) whenSeen(f func()) {
	p.waits = append(p.waits, seenWait{f, p.now})
	p.Send(packet.NetworkStackLatencyPacket_Request(p.now * 1000))
}

func (p *Player) clientHasSeen() {
	if len(p.waits) > 0 {
		f := p.waits[0].f
		p.waits = p.waits[1:]
		f()
	}
}

func (p *Player) checkWaits() {
	for len(p.waits) > 0 && p.now-p.waits[0].tick > 2*TicksPerSecond {
		p.clientHasSeen()
	}
}
