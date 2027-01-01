package server

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/types"
)

// onDisk starts a second server with a copy of the files as they are now, as if the first one had been killed, and counts the
// diamonds of some players, and those in chests and on the ground of the main world.
func onDisk(t *testing.T, s *Server, chests []world.BlockPos, players ...string) (all int, where string) {
	t.Helper()
	s.defaultWorld.disk.Wait()
	s.files.Finish(5 * time.Second)
	dir := t.TempDir()
	err := filepath.WalkDir(s.Path, func(path string, d os.DirEntry, err error) error {
		rel, _ := filepath.Rel(s.Path, path)
		switch {
		case err != nil || d.Name() == "LOCK": // a killed process doesn't hold it
			return err
		case d.IsDir():
			return os.MkdirAll(filepath.Join(dir, rel), 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return diamonds(t, dir, chests, players...)
}

func diamonds(t *testing.T, dir string, chests []world.BlockPos, players ...string) (all int, where string) {
	t.Helper()
	o := start(t, dir)
	defer stop(t, o)
	diamond := item.Must("diamond", 1)
	var b strings.Builder
	for _, name := range players {
		p := wanderer(t, o, name)
		d, err := o.files.load(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		p.loc.World.Wait(func() {
			d.loadItems(p)
			n = p.inv.Count(diamond) + p.enderChest.Count(diamond)
		})
		all += n
		fmt.Fprintf(&b, "%s %d, ", name, n)
	}
	w := o.defaultWorld
	w.Wait(func() {
		for _, at := range chests {
			n := 0
			if c := w.Container(at); c != nil {
				n = c.Count(diamond)
			}
			all += n
			fmt.Fprintf(&b, "chest %d, ", n)
		}
		n := 0
		for x := int32(-3); x <= 3; x++ {
			for z := int32(-3); z <= 3; z++ {
				w.column(world.ChunkPos{X: x, Z: z})
			}
		}
		for _, e := range w.entities {
			if d, ok := e.(*DroppedItem); ok && d.stack.SameType(diamond) {
				n += d.stack.Count
			}
		}
		all += n
		fmt.Fprintf(&b, "ground %d", n)
	})
	return all, b.String()
}

// square is a floor with chests around the corner of four chunks, and players with 64 diamonds each.
func square(t *testing.T, s *Server, names ...string) (players []*Player, chests []world.BlockPos) {
	t.Helper()
	w := s.defaultWorld
	for i, name := range names {
		p := wanderer(t, s, name)
		players = append(players, p)
		w.Wait(func() {
			p.loc = Location{World: w, Pos: Vec3{X: 1.5 - float64(i%2)*3, Y: 100, Z: 1.5 - float64(i/2%2)*3}, Yaw: float64(90 * i)}
			p.inv.SetItem(0, item.Must("diamond", 64))
		})
	}
	w.Wait(func() {
		for x := int32(-20); x < 20; x++ {
			for z := int32(-20); z < 20; z++ {
				for y := int32(100); y < 104; y++ {
					w.SetBlock(world.BlockPos{X: x, Y: y, Z: z}, block.Air())
				}
				w.SetBlock(world.BlockPos{X: x, Y: 99, Z: z}, block.Of("stone"))
			}
		}
		for _, at := range []world.BlockPos{{X: 4, Y: 100, Z: 4}, {X: -5, Y: 100, Z: 4}, {X: -5, Y: 100, Z: -5}} {
			w.SetBlock(at, block.Of("chest"))
			chests = append(chests, at)
		}
		w.saveAll()
	})
	return players, chests
}

// put swaps two slots between the player and a chest, as with the mouse.
func put(t *testing.T, p *Player, slot int, chest world.BlockPos, to int) {
	t.Helper()
	w := p.loc.World
	p.openBlock(chest, w.Block(chest))
	if p.view.box == nil {
		t.Error("the chest didn't open") // not Fatal: this is the world's loop
		return
	}
	tr := &transaction{p: p}
	tr.change(p.inv, slot)
	tr.change(w.Container(chest), to)
	a, b := &tr.changes[0], &tr.changes[1]
	a.After, b.After = b.Before, a.Before
	if err := tr.run(0); err != nil {
		t.Error(err)
	}
	p.view.forgetBox()
	p.view.windowOpen, p.view.closing = false, false // the client has confirmed it
}

func drop(t *testing.T, p *Player, slot, n int) {
	t.Helper()
	tr := &transaction{p: p}
	c := tr.change(p.inv, slot)
	n = min(n, c.Before.Count)
	if n == 0 {
		return
	}
	c.After = c.Before.WithCount(c.Before.Count - n)
	tr.dropped = append(tr.dropped, c.Before.WithCount(n))
	if err := tr.run(0); err != nil {
		t.Error(err)
	}
}

// Whenever something is saved and the process is killed then, no item is there twice and none is gone.
func TestKilled(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := s.defaultWorld
	names := []string{"Anna", "Bert", "Carl"}
	players, chests := square(t, s, names...)
	check := func(what string) {
		t.Helper()
		if n, where := onDisk(t, s, chests, names...); n != 64*len(names) {
			t.Errorf("%s: %d diamonds instead of %d: %s", what, n, 64*len(names), where)
		}
	}
	check("at the beginning")
	a, b := players[0], players[1]
	w.Wait(func() { put(t, a, 0, chests[0], 3); a.save() })
	check("into a chest, and then the player is saved")
	w.Wait(func() { put(t, b, 5, chests[0], 3); b.save() })
	check("out of it")
	w.Wait(func() { drop(t, b, 5, 40); w.saveColumn(w.column(blockAt(b.loc.Pos).Chunk())) })
	check("dropped, and then the chunk is saved")
	w.Wait(func() {
		tr := &transaction{p: b}
		slot := b.inv.First(item.Must("diamond", 1))
		tr.change(b.inv, slot)
		tr.change(b.cursor, 0)
		tr.changes[0].After, tr.changes[1].After = item.Stack{}, b.inv.Item(slot)
		if err := tr.run(0); err != nil {
			t.Error(err)
		}
		w.saveAll()
	})
	check("on the cursor, and then everything is saved")
	w.Wait(func() { b.emptyHands() })

	// Now anything, in any order. The world goes on meanwhile: items fly, lie together and are picked up.
	seed, rounds := uint64(1), 4
	if n, err := strconv.ParseUint(os.Getenv("KILLED"), 10, 64); err == nil { // for a longer look at it
		seed, rounds = n, 12
	}
	r := rand.New(rand.NewPCG(seed, 2))
	for round := range rounds {
		for range 6 {
			w.Wait(func() {
				p := players[r.IntN(len(players))]
				switch slot := p.inv.First(item.Must("diamond", 1)); {
				case slot < 0 || r.IntN(3) == 0:
					put(t, p, 9+r.IntN(20), chests[r.IntN(len(chests))], r.IntN(4))
				case r.IntN(2) == 0:
					put(t, p, slot, chests[r.IntN(len(chests))], r.IntN(4))
				default:
					p.loc.Yaw = r.Float64() * 360
					drop(t, p, slot, 1+r.IntN(40))
				}
			})
			time.Sleep(time.Duration(r.IntN(12)) * 50 * time.Millisecond)
			if r.IntN(3) == 0 { // the minutes of the autosave
				w.Wait(w.saveAll)
			}
		}
		p := players[r.IntN(len(players))]
		w.Wait(func() {
			if round%2 == 0 {
				p.save()
			} else {
				w.saveColumn(w.column(chests[r.IntN(len(chests))].Chunk()))
			}
		})
		check(fmt.Sprint("round ", round))
	}
}

// The same for blocks that are placed, and for players who go to another world with what they have taken.
func TestKilledElsewhere(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := s.defaultWorld
	other := worlds(t, s, 2)[1]
	players, chests := square(t, s, "Anna")
	p := players[0]
	w.Wait(func() { put(t, p, 0, chests[0], 0); w.saveAll(); put(t, p, 7, chests[0], 0) })
	p.Do(func() { p.Teleport(other.SpawnLocation()) })
	for begin := time.Now(); !p.in(other); time.Sleep(time.Millisecond) {
		if time.Since(begin) > 5*time.Second {
			t.Fatal("the player didn't arrive")
		}
	}
	if n, where := onDisk(t, s, chests, "Anna"); n != 64 {
		t.Errorf("after going to another world: %d diamonds instead of 64: %s", n, where)
	}
	p.Do(func() { p.Teleport(Location{World: w, Pos: Vec3{X: 1.5, Y: 100, Z: 1.5}}) })
	for !p.in(w) {
		time.Sleep(time.Millisecond)
	}
	at := world.BlockPos{X: 3, Y: 100, Z: 1}
	w.Wait(func() {
		p.known[at.Chunk()], p.arriving = struct{}{}, nil // the client has confirmed it
		p.inv.SetItem(0, item.Must("diamond_block", 1))
		w.saveAll()
		p.clickBlock(&types.UseItemTransactionData{BlockPosition: netPos(world.BlockPos{X: 3, Y: 99, Z: 1}), Face: 1})
		if w.Block(at).Name() != "minecraft:diamond_block" || !p.inv.Item(0).Empty() {
			t.Error("the block wasn't placed")
		}
		if len(p.exchanged) != 1 {
			t.Error("placing a block isn't noted")
		}
		p.save()
		if c := w.chunks[at.Chunk()]; c.Changed() || len(p.exchanged)+len(c.by) > 0 {
			t.Error("the chunk wasn't saved with the player")
		}
	})
}
