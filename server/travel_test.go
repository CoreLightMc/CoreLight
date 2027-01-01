package server

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/packet"
)

// Players go to other worlds, leave and come back with things in their hands and a chest open, all at the same time. After a restart
// everything must be there once.
func TestTravellingWithThings(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir)
	ws := worlds(t, s, 3)
	players, each, long := 8, 500, 3*time.Second
	if os.Getenv("CORELIGHT_CHAOS") != "" {
		long = 60 * time.Second
	}
	chests := make([]world.BlockPos, len(ws))
	for i, w := range ws {
		w.Wait(func() {
			at := blockAt(w.SpawnLocation().Pos)
			chests[i] = pos(at.X+1, at.Y, at.Z)
			w.SetBlock(chests[i], block.Of("chest"))
			w.SetBlock(side(chests[i], block.Up), block.Air())
		})
	}
	diamond := item.Must("diamond", 1)
	come := func(name string) (p *Player) {
		s.defaultWorld.Wait(func() { // at once, or the player would pick something up before having their own things
			p = wanderer(t, s, name)
			p.data.loadItems(p)
		})
		return p
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	did := map[string]int{}
	until := time.Now().Add(long)
	for i := range players {
		name := fmt.Sprint("Player", i)
		p := wanderer(t, s, name)
		p.Do(func() { p.inv.Add(diamond.WithCount(each)) })
		wg.Go(func() {
			r := rand.New(rand.NewPCG(uint64(i), uint64(time.Now().UnixNano())))
			note := func(what string) { mu.Lock(); did[what]++; mu.Unlock() }
			for time.Now().Before(until) {
				op, n, to := r.IntN(12), 1+r.IntN(40), r.IntN(len(ws))
				slot, other := r.IntN(27), r.IntN(36)
				done := make(chan struct{})
				if !p.Do(func() {
					defer close(done)
					w := p.World()
					// move takes things from one place to another, as far as there is room.
					move := func(from *Inventory, a int, into *Inventory, b int) {
						s, o := from.Item(a), into.Item(b)
						if m := min(n, s.Count, 64-o.Count); m > 0 {
							from.SetItem(a, s.WithCount(s.Count-m))
							into.SetItem(b, diamond.WithCount(o.Count+m))
							note("moved")
						}
					}
					if p.view.closing { // the client would answer
						p.handle(packet.ContainerClosePacket_Create(p.view.window, 0, false))
					}
					if p.inv.Count(diamond) == 0 { // pick something up
						for d := range w.items() {
							if left := p.inv.Add(d.stack); left == nil {
								d.Remove()
								note("picked up")
								break
							}
							t.Error("no room")
						}
					}
					switch op {
					case 0, 1:
						move(p.inv, other, p.cursor, 0)
					case 2:
						move(p.inv, other, p.grid, r.IntN(4))
					case 3, 4, 5:
						k := slices.Index(ws, w)
						if p.view.box == nil {
							p.openBlock(chests[k], w.Block(chests[k]))
						}
						if b := p.view.box; b != nil {
							note("chest")
							if op == 3 {
								move(p.inv, other, b.parts[0].Inventory, slot)
							} else {
								move(b.parts[0].Inventory, slot, p.inv, other)
							}
							p.exchange(b.parts[0].col)
						}
					case 6:
						if s := p.inv.Item(other); !s.Empty() {
							p.inv.SetItem(other, item.Stack{})
							w.DropItem(p.loc.Pos, s, nil)
							note("dropped")
						}
					case 7:
						p.view.close()
					case 8, 9:
						p.Teleport(ws[to].SpawnLocation())
						note("went")
					case 10:
						if r.IntN(20) > 0 {
							break
						}
						p.safeTicks, p.hurtTicks, p.mode = 0, 0, Survival
						if p.Damage(1000, ByMagic); p.dead {
							note("died")
							p.Respawn()
						}
					}
				}) {
					t.Error("gone")
					return
				}
				<-done
				if op == 11 && r.IntN(4) == 0 {
					old := p
					if r.IntN(2) == 0 { // while on the way
						old.Do(func() { old.Teleport(ws[to].SpawnLocation()) })
					}
					old.Do(func() { old.leave("test") })
					<-old.hasLeft
					p = come(name)
					note("came back")
				}
				if r.IntN(3) == 0 {
					time.Sleep(time.Duration(r.IntN(3000)) * time.Microsecond)
				}
			}
		})
	}
	wg.Wait()
	t.Log(did)
	stop(t, s)
	s = start(t, dir)
	defer stop(t, s)
	now := tally{"diamond": 0}
	where := map[string]int{}
	add := func(what string, f func()) { n := now["diamond"]; f(); where[what] += now["diamond"] - n }
	// The worlds come first: whoever is there picks things up.
	for _, name := range []string{ws[0].Name(), ws[1].Name(), ws[2].Name()} {
		w := s.World(name)
		if w == nil {
			var err error
			if w, err = s.LoadWorld(name); err != nil {
				t.Fatal(err)
			}
		}
		w.Wait(func() {
			c := blockAt(w.SpawnLocation().Pos).Chunk()
			for x := int32(-2); x <= 2; x++ {
				for z := int32(-2); z <= 2; z++ {
					col := w.column(world.ChunkPos{X: c.X + x, Z: c.Z + z})
					add("chests", func() {
						for at := range col.Tiles {
							now.tag(w.Tile(at))
						}
					})
				}
			}
			add("ground", func() {
				for d := range w.items() {
					now.item(d.stack)
				}
			})
		})
	}
	for i := range players {
		s.defaultWorld.Wait(func() {
			p := come(fmt.Sprint("Player", i))
			add("players", func() {
				for _, inv := range []*Inventory{p.inv, p.armor, p.offHand, p.enderChest, p.cursor, p.grid} {
					for _, s := range inv.Items() {
						now.item(s)
					}
				}
				now.tag(p.data.lost)
			})
		})
	}
	t.Log(where)
	if now["diamond"] != players*each {
		t.Errorf("%d of %d diamonds", now["diamond"], players*each)
	}
}
