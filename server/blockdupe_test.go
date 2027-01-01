package server

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"corelight/block"
	"corelight/item"
	"corelight/world"
)

// A block that is placed and removed again, in whatever way, gives back what it was made of at most once.
func TestBlocksComeBackOnce(t *testing.T) {
	s, c := setup(t, 2259)
	defer stop(t, s)
	checkLoops.Store(false) // it makes this ten times slower
	defer checkLoops.Store(true)
	s.defaultWorld.Wait(func() {
		p := c.p
		w := field(p)
		silk := item.Must("diamond_pickaxe", 1).WithEnchantment(item.SilkTouch, 1)
		ways := map[string]func(at world.BlockPos){
			"hand":      func(at world.BlockPos) { p.SetHeldItem(item.Stack{}); p.breakBlock(at) },
			"silk":      func(at world.BlockPos) { p.SetHeldItem(silk); p.breakBlock(at) },
			"shears":    func(at world.BlockPos) { p.SetHeldItem(item.Must("shears", 1)); p.breakBlock(at) },
			"top":       func(at world.BlockPos) { p.SetHeldItem(silk); p.breakBlock(side(at, block.Up)) },
			"ground":    func(at world.BlockPos) { w.SetBlock(side(at, block.Down), block.Air()); w.Update(side(at, block.Down)) },
			"explosion": func(at world.BlockPos) { w.Explode(middle(at), 3, true) },
			"water": func(at world.BlockPos) {
				w.SetBlock(side(at, block.West), block.Of("flowing_water"))
				w.Update(side(at, block.West))
			},
			"bucket": func(at world.BlockPos) {
				p.SetHeldItem(item.Must("water_bucket", 1))
				c.click(at, block.Up, Vec3{X: 0.5, Y: 1, Z: 0.5})
			},
		}
		clicks := []int{1, 4}
		if os.Getenv("CORELIGHT_CHAOS") == "" { // all of it takes half a minute
			clicks = []int{4}
			for _, how := range []string{"hand", "shears", "top", "water", "bucket"} {
				delete(ways, how)
			}
		}
		seen, placed := map[string]bool{}, 0
		for _, e := range item.Creative() {
			it := e.Item
			key := fmt.Sprint(it.Name, it.Meta)
			if _, ok := it.Places(); !ok || seen[key] || it.NBT.Len() > 0 {
				continue
			}
			seen[key] = true
			for _, floor := range []string{"stone", "grass_block", "farmland", "soul_sand", "sand"} {
				done := false
				for how, remove := range ways {
					for _, clicks := range clicks {
						sweep(w)
						for x := int32(5); x < 12; x++ {
							for z := int32(8); z < 15; z++ {
								for y := int32(63); y < 70; y++ {
									w.set(pos(x, y, z), block.Air())
								}
								w.set(pos(x, 63, z), block.Of(floor))
								w.set(pos(x, 62, z), block.Of("stone"))
							}
						}
						at := pos(8, 64, 11)
						p.inv.Clear()
						p.loc.Pos = Vec3{X: 8.5, Y: 64, Z: 8.5}
						p.SetHeldItem(it.WithCount(min(16, it.MaxCount())))
						had := p.HeldItem().Count
						c.click(pos(8, 63, 11), block.Up, Vec3{X: 0.5, Y: 1, Z: 0.5})
						for range clicks - 1 {
							c.click(at, block.Up, Vec3{X: 0.5, Y: 0.6, Z: 0.5})
						}
						used := had - p.HeldItem().Count
						if used == 0 || w.Block(at) == block.Air() {
							continue
						}
						done = true
						p.inv.Clear()
						remove(at)
						for range 25 {
							w.now++
							w.tickEntities()
							w.tickScheduled()
						}
						back := 0
						for d := range w.items() {
							if d.stack.Name == it.Name {
								back += d.stack.Count
							}
						}
						for _, s := range p.inv.Items() {
							if s.Name == it.Name {
								back += s.Count
							}
						}
						for x := int32(5); x < 12; x++ { // what is still there
							for z := int32(8); z < 15; z++ {
								for y := int32(64); y < 70; y++ {
									if id := w.Block(pos(x, y, z)); id != block.Air() && back > 0 && strings.Contains(item.PickBlock(id, 1).Name, it.Name) {
										if f, two := id.OtherHalf(); !two || f == block.Up {
											back++
										}
									}
								}
							}
						}
						if back > used && it.Name != "minecraft:pumpkin_seeds" && it.Name != "minecraft:melon_seeds" { // stems give up to three
							t.Errorf("%s on %s, %d clicks, %s: %d became %d", it.Name, floor, clicks, how, used, back)
						}
					}
				}
				if done {
					placed++
					break
				}
			}
		}
		t.Log(placed, "of", len(seen), "kinds were placed")
	})
}
