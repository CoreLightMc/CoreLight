package server

import (
	"math"
	"slices"
	"testing"
	"time"

	"corelight/block"
	"corelight/world"
)

// A system that never has enough must not slow the ticks down, nor keep others from their turn.
func TestSystemsShareTheTick(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := s.defaultWorld
	greedy := func(turn *turn) {
		for turn.more() {
		}
	}
	a, b := 0, 0
	first, second, crash := &system{name: "first", turn: func(t *turn) { a++; greedy(t) }}, &system{name: "second", turn: func(t *turn) { b++; greedy(t) }}, &system{name: "crash", turn: func(*turn) { panic("on purpose") }}
	slow := &system{name: "slow", every: 10}
	n := 0
	slow.turn = func(*turn) { n++ }
	w.Wait(func() {
		for _, x := range []*system{first, second, crash, slow} {
			w.addSystem(x)
		}
	})
	time.Sleep(5500 * time.Millisecond)
	st := w.Stats()
	w.Wait(func() {
		if st.TPS < 19 || a < 80 || b < 80 || n < 8 || n > 12 {
			t.Errorf("%.1f TPS, %d and %d turns, %d of the slow one", st.TPS, a, b, n)
		}
		if first.cut < 80 {
			t.Errorf("stopped %d times", first.cut)
		}
		w.removeSystem(second)
		b = 0
	})
	if st.Tick > 35*time.Millisecond {
		t.Errorf("a tick takes %v", st.Tick)
	}
	time.Sleep(200 * time.Millisecond)
	w.Wait(func() {
		if b != 0 || len(w.systems) != 4 {
			t.Errorf("%d turns after the end, %d systems", b, len(w.systems))
		}
	})
}

func TestArea(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := s.defaultWorld
	at := func(x, y, z int32) world.BlockPos { return world.BlockPos{X: x, Y: y, Z: z} }
	stone := block.Of("stone")
	w.Wait(func() {
		for x := int32(-2); x <= 1; x++ {
			w.column(world.ChunkPos{X: x, Z: -1})
		}
		w.SetBlock(at(-20, 70, -3), stone)
		a := w.Area(at(17, 0, -3), at(-20, 0, -5))
		if a.Block(at(-20, 70, -3)) != stone || a.Block(at(-20, 71, -3)) != block.Air() || a.Block(at(0, 1000, -3)) != block.Air() {
			t.Error("wrong blocks")
		}
		if a.Block(at(-20, 70, 3)) != block.Missing || a.Block(at(40, 70, -3)) != block.Missing || w.Area(at(4000, 0, 0), at(4000, 0, 0)).Block(at(4000, 0, 0)) != block.Missing {
			t.Error("unknown places aren't missing")
		}
		b := w.Area(at(-20, 0, -3), at(-20, 0, -3))
		if a.chunks[0] != b.chunks[0] {
			t.Error("the same picture was taken twice")
		}
		done := make(chan bool)
		go func() { // someone may look at it all the time
			for range 100000 {
				if a.Block(at(-20, 70, -3)) != stone {
					done <- false
					return
				}
			}
			done <- true
		}()
		for y := int32(60); y < 90; y++ {
			w.SetBlock(at(-20, y, -3), block.Air())
		}
		if !<-done || a.Block(at(-20, 70, -3)) != stone {
			t.Error("a picture has changed")
		}
		if w.Area(at(-20, 0, -3), at(-20, 0, -3)).Block(at(-20, 70, -3)) != block.Air() {
			t.Error("an old picture for a new world")
		}
		if w.Area(at(0, 0, 0), at(1000, 0, 0)) != nil {
			t.Error("too large")
		}
	})
}

// walkers shows that mobs could think without any change in the core: it takes care of zombies, looks for ways outside the world's
// loop, and moves them by their speed like everything else that moves.
type walkers struct {
	system
	w      *World
	goal   world.BlockPos
	mobs   []*walker
	looked int
}

type walker struct {
	mob       *Mob
	way       []world.BlockPos
	searching bool
}

func (s *walkers) meet(e Entity) {
	if m, ok := e.(*Mob); ok && m.Kind() == "minecraft:zombie" {
		s.mobs = append(s.mobs, &walker{mob: m})
	}
}

func (s *walkers) think(t *turn) {
	s.mobs = slices.DeleteFunc(s.mobs, func(m *walker) bool { return m.mob.Removed() })
	for _, m := range s.mobs {
		if !t.more() {
			return
		}
		here := blockAt(m.mob.pos)
		if m.way == nil {
			if !m.searching && here != s.goal {
				m.searching = true
				s.looked++
				area, w := s.w.Area(here.Add(-16, 0, -16), here.Add(16, 0, 16)), s.w
				w.s.calculations.add(later, func() {
					way := findWay(area, here, s.goal)
					w.Do(func() { m.searching, m.way = false, way })
				})
			}
			continue
		}
		for len(m.way) > 0 && math.Hypot(m.mob.pos.X-float64(m.way[0].X)-0.5, m.mob.pos.Z-float64(m.way[0].Z)-0.5) < 0.3 {
			m.way = m.way[1:]
		}
		if len(m.way) == 0 {
			continue
		}
		if s.w.Block(m.way[0]) != block.Air() { // the world has changed since
			m.way = nil
			continue
		}
		x, z := float64(m.way[0].X)+0.5-m.mob.pos.X, float64(m.way[0].Z)+0.5-m.mob.pos.Z
		d := math.Hypot(x, z)
		m.mob.SetMotion(Vec3{X: x / d * 0.2, Y: m.mob.Motion().Y, Z: z / d * 0.2})
	}
}

func findWay(a *Area, from, to world.BlockPos) []world.BlockPos {
	before := map[world.BlockPos]world.BlockPos{from: from}
	for list := []world.BlockPos{from}; len(list) > 0; list = list[1:] {
		if list[0] == to {
			var out []world.BlockPos
			for p := to; p != from; p = before[p] {
				out = append(out, p)
			}
			slices.Reverse(out)
			return out
		}
		for _, d := range [][2]int32{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			p := list[0].Add(d[0], 0, d[1])
			if _, ok := before[p]; !ok && a.Block(p) == block.Air() && a.Block(p.Add(0, 1, 0)) == block.Air() {
				before[p] = list[0]
				list = append(list, p)
			}
		}
	}
	return nil
}

func TestMobsCouldThink(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := s.defaultWorld
	var old, young *Mob
	sys := &walkers{w: w}
	w.Wait(func() {
		w.column(world.ChunkPos{})
		ground := w.SafeSpawn().Block()
		y := ground.Y
		sys.goal = world.BlockPos{X: 12, Y: y, Z: 8}
		for z := int32(3); z <= 13; z++ { // a wall in the way
			for h := range int32(3) {
				w.SetBlock(world.BlockPos{X: 8, Y: y + h, Z: z}, block.Of("stone"))
			}
		}
		at := func(x, z float64) Location { return Location{World: w, Pos: Vec3{X: x, Y: float64(y), Z: z}} }
		old = w.SpawnMob("zombie", at(3.5, 8.5))
		sys.system = system{name: "walkers", every: 2, turn: sys.think, came: sys.meet}
		w.addSystem(&sys.system)
		young = w.SpawnMob("zombie", at(4.5, 6.5))
		w.SpawnMob("cow", at(4.5, 4.5))
		if len(sys.mobs) != 2 {
			t.Fatalf("knows %d", len(sys.mobs))
		}
	})
	time.Sleep(time.Second)
	w.Wait(func() { // close the shorter way
		y := sys.goal.Y
		for z := int32(0); z <= 3; z++ {
			for h := range int32(3) {
				w.SetBlock(world.BlockPos{X: 8, Y: y + h, Z: z}, block.Of("stone"))
			}
		}
	})
	eventually(t, "they don't get there", func() (ok bool) {
		w.Wait(func() { ok = blockAt(old.pos) == sys.goal && blockAt(young.pos) == sys.goal })
		return ok
	})
	w.Wait(func() {
		if sys.looked < 3 {
			t.Errorf("looked for a way %d times, though one was closed", sys.looked)
		}
		old.Remove()
	})
	eventually(t, "remembers someone who is gone", func() (ok bool) {
		w.Wait(func() { ok = len(sys.mobs) == 1 })
		return ok
	})
}
