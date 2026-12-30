package server

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"corelight/block"
	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/types"
)

type checker struct {
	*testing.T
	w *World
}

func (c checker) is(p world.BlockPos, name string) {
	c.Helper()
	if n := strings.TrimPrefix(c.w.Block(p).Name(), "minecraft:"); n != name {
		c.Errorf("%v is %s, not %s", p, n, name)
	}
}

// in runs a test in an empty field.
func in(t *testing.T, proto int64, f func(c *client, w *World, k checker)) {
	t.Helper()
	s, c := setup(t, proto)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := field(c.p)
		f(c, w, checker{t, w})
	})
}

var onTop = Vec3{X: 0.5, Y: 1, Z: 0.5}

func TestWater(t *testing.T) {
	in(t, 766, func(c *client, w *World, k checker) {
		p := c.p
		p.SetHeldItem(item.Must("water_bucket", 1))
		c.click(pos(8, 63, 10), block.Up, onTop)
		k.is(pos(8, 64, 10), "flowing_water")
		if p.HeldItem().Name != "minecraft:bucket" {
			t.Error("the hand holds", p.HeldItem())
		}
		w.ticks(60)
		for d := int32(1); d <= 5; d++ {
			if id := w.Block(pos(8-d, 64, 10)); !id.Water() || id.Int("liquid_depth") != int(d) {
				t.Errorf("%d away is %v", d, id.Data())
			}
		}
		// A second source beside with one between makes a new source there.
		p.SetHeldItem(item.Must("water_bucket", 1))
		c.click(pos(10, 63, 10), block.Up, onTop)
		w.ticks(40)
		if id := w.Block(pos(9, 64, 10)); !id.Water() || !id.Source() {
			t.Error("no new source:", id.Data())
		}
		// Taking all away dries everything.
		for _, x := range []int32{8, 10, 9, 8, 10} {
			p.SetHeldItem(item.Must("bucket", 1))
			c.click(pos(x, 64, 10), block.Up, onTop)
		}
		w.ticks(400)
		for x := int32(0); x < 16; x++ {
			for z := int32(0); z < 16; z++ {
				if id := w.Block(pos(x, 64, z)); id.Liquid() {
					t.Fatalf("%d %d is still %v", x, z, id.Data())
				}
			}
		}
	})
}

func TestLavaMeetsWater(t *testing.T) {
	in(t, 748, func(c *client, w *World, k checker) {
		w.SetBlock(pos(3, 64, 3), block.Of("lava"))
		w.SetBlock(pos(4, 64, 3), block.Of("water"))
		w.Update(pos(3, 64, 3), pos(4, 64, 3))
		k.is(pos(3, 64, 3), "obsidian")
		w.SetBlock(pos(3, 64, 8), block.Of("lava").Flowing(3, false))
		w.SetBlock(pos(4, 64, 8), block.Of("water"))
		w.Update(pos(3, 64, 8), pos(4, 64, 8))
		k.is(pos(3, 64, 8), "cobblestone")
		w.SetBlock(pos(12, 64, 12), block.Of("water"))
		w.SetBlock(pos(12, 64, 13), block.Of("red_concrete_powder"))
		w.Update(pos(12, 64, 13))
		k.is(pos(12, 64, 13), "red_concrete")
		// It washes plants away, and items swim.
		w.SetBlock(pos(12, 64, 11), block.Of("poppy"))
		w.Update(pos(12, 64, 12))
		w.ticks(30)
		if g := ground(w); g["minecraft:poppy"] != 1 || !w.Block(pos(12, 64, 11)).Water() {
			t.Error("the flower stood the water", g)
		}
	})
}

func TestLight(t *testing.T) {
	in(t, 766, func(c *client, w *World, k checker) {
		w.SetTime(6000)
		if l := w.Light(pos(5, 64, 5)); l != 15 {
			t.Error("at noon it's", l)
		}
		w.SetTime(18000)
		if l := w.Light(pos(5, 64, 5)); l != 4 {
			t.Error("at midnight it's", l)
		}
		w.SetBlock(pos(5, 64, 5), block.Of("torch"))
		if a, b := w.BlockLight(pos(5, 64, 5)), w.BlockLight(pos(8, 64, 5)); a != 14 || b != 11 {
			t.Error("the torch gives", a, b)
		}
		for x := int32(0); x < 16; x++ {
			for z := int32(0); z < 16; z++ {
				w.SetBlock(pos(x, 70, z), block.Of("stone"))
			}
		}
		w.SetTime(6000)
		if l := w.SkyLight(pos(8, 69, 8)); l > 8 {
			t.Error("under the roof it's", l)
		}
	})
}

func until(times int, f func() bool) bool {
	for range times {
		if f() {
			return true
		}
	}
	return false
}

func TestPlants(t *testing.T) {
	in(t, 766, func(c *client, w *World, k checker) {
		p := c.p
		w.SetTime(6000)
		farm := pos(5, 63, 4)
		w.SetBlock(farm, block.Of("farmland"))
		w.SetBlock(pos(4, 63, 5), block.Of("water"))
		w.RandomTick(farm)
		if n := w.Block(farm).Int("moisturized_amount"); n != 7 {
			t.Error("the farmland is wet by", n)
		}
		up := side(farm, block.Up)
		w.SetBlock(up, block.Of("wheat").Grown(0))
		if !until(5000, func() bool { w.RandomTick(up); return w.Block(up).Age() == 7 }) {
			t.Error("the wheat grew only to", w.Block(up).Age())
		}
		// Bone meal, which is only used up if it helps.
		w.SetBlock(up, block.Of("wheat").Grown(0))
		p.SetHeldItem(item.Must("bone_meal", 10))
		for range 4 {
			p.lastClick = click{}
			c.click(up, block.Up, onTop)
		}
		if n := w.Block(up).Age(); n != 7 || p.HeldItem().Count > 8 || p.HeldItem().Count < 6 {
			t.Error("after bone meal it's", n, p.HeldItem())
		}
		// Melons.
		w.SetBlock(up, block.Of("melon_stem").Grown(7))
		if !until(20000, func() bool { w.RandomTick(up); return w.Block(up).Int("facing_direction") > 1 }) {
			t.Error("no melon grew")
		} else {
			at := side(up, block.Face(w.Block(up).Int("facing_direction")))
			k.is(at, "melon_block")
			w.SetBlock(at, block.Air())
			w.Update(at)
			if w.Block(up).Int("facing_direction") != 0 {
				t.Error("the stem still looks for its melon")
			}
		}
		// Without water the farmland dries out, and what grew on it falls off.
		dry := pos(11, 63, 11)
		w.SetBlock(dry, block.Of("farmland").WithInt("moisturized_amount", 1))
		w.SetBlock(side(dry, block.Up), block.Of("carrots").Grown(7))
		w.RandomTick(dry)
		k.is(side(dry, block.Up), "carrots")
		k.is(dry, "farmland")
		w.RandomTick(dry)
		k.is(dry, "dirt")
		k.is(side(dry, block.Up), "air")
		// Sugar cane and cactus.
		w.SetBlock(pos(4, 63, 5), block.Of("water"))
		w.SetBlock(pos(3, 64, 5), block.Of("reeds").Grown(0))
		until(16, func() bool { w.RandomTick(pos(3, 64, 5)); return false })
		k.is(pos(3, 65, 5), "reeds")
		k.is(pos(3, 66, 5), "reeds")
		k.is(pos(3, 67, 5), "air")
		w.SetBlock(pos(4, 63, 5), block.Of("dirt"))
		w.RandomTick(pos(3, 64, 5))
		k.is(pos(3, 64, 5), "air")
		// Verify stem growth and the three-block height limit without depending on
		// the random flower chance at age 9.
		w.SetBlock(pos(10, 63, 3), block.Of("sand"))
		w.SetBlock(pos(10, 64, 3), block.Of("cactus").Grown(0))
		w.RandomTick(pos(10, 64, 3))
		if n := w.Block(pos(10, 64, 3)).Age(); n != 1 {
			t.Errorf("cactus age after a random tick = %d, want 1", n)
		}
		for y := int32(64); y < 67; y++ {
			at := pos(10, y, 3)
			w.SetBlock(at, block.Of("cactus").Grown(15))
			w.RandomTick(at)
		}
		k.is(pos(10, 65, 3), "cactus")
		k.is(pos(10, 66, 3), "cactus")
		k.is(pos(10, 67, 3), "air")

		// Flowering at age 9 is a valid alternative to stem growth. Force only
		// the random outcome, then check the flower, age reset and obstruction.
		top := pos(10, 66, 3)
		w.SetBlock(top, block.Of("cactus").Grown(9))
		rolled := false
		w.cactus(top, w.Block(top), func(one, of int) bool {
			rolled = true
			if one != 25 || of != 100 {
				t.Errorf("three-block cactus flower chance = %d/%d, want 25/100", one, of)
			}
			return true
		})
		if !rolled {
			t.Error("the cactus never considered flowering")
		}
		k.is(pos(10, 67, 3), "cactus_flower")
		if n := w.Block(top).Age(); n != 0 {
			t.Errorf("flowering cactus age = %d, want 0", n)
		}
		w.SetBlock(top, block.Of("cactus").Grown(15))
		w.RandomTick(top)
		k.is(pos(10, 67, 3), "cactus_flower")
		k.is(pos(10, 68, 3), "air")
		// The original flaky test can also flower at height one.
		w.SetBlock(pos(10, 67, 3), block.Air())
		w.SetBlock(pos(10, 66, 3), block.Air())
		w.SetBlock(pos(10, 65, 3), block.Air())
		cactusBase := pos(10, 64, 3)
		w.SetBlock(cactusBase, block.Of("cactus").Grown(9))
		rolled = false
		w.cactus(cactusBase, w.Block(cactusBase), func(one, of int) bool {
			rolled = true
			if one != 10 || of != 100 {
				t.Errorf("one-block cactus flower chance = %d/%d, want 10/100", one, of)
			}
			return true
		})
		if !rolled {
			t.Error("the one-block cactus never considered flowering")
		}
		k.is(pos(10, 65, 3), "cactus_flower")
		if n := w.Block(cactusBase).Age(); n != 0 {
			t.Errorf("one-block flowering cactus age = %d, want 0", n)
		}
		// Bamboo.
		w.SetBlock(pos(12, 64, 3), block.Of("bamboo_sapling"))
		p.SetHeldItem(item.Must("bone_meal", 64))
		for range 6 {
			p.lastClick = click{}
			c.click(pos(12, 64, 3), block.Up, onTop)
		}
		k.is(pos(12, 64, 3), "bamboo")
		k.is(pos(12, 68, 3), "bamboo")
		if w.Block(pos(12, 64, 3)).Text("bamboo_stalk_thickness") != "thick" {
			t.Error("the bamboo is thin")
		}
		// Grass dies in the dark and spreads in the light.
		w.SetBlock(pos(7, 64, 5), block.Of("stone"))
		w.RandomTick(pos(7, 63, 5))
		k.is(pos(7, 63, 5), "dirt")
		w.SetBlock(pos(7, 64, 5), block.Air())
		if !until(500, func() bool {
			w.RandomTick(pos(8, 63, 5))
			return w.Block(pos(7, 63, 5)).Name() == "minecraft:grass_block"
		}) {
			t.Error("the grass doesn't spread")
		}
	})
}

func TestTrees(t *testing.T) {
	in(t, 766, func(c *client, w *World, k checker) {
		p := c.p
		for y := int32(72); y < 100; y++ {
			for x := int32(0); x < 16; x++ {
				for z := int32(0); z < 16; z++ {
					w.SetBlock(pos(x, y, z), block.Air())
				}
			}
		}
		base := pos(8, 64, 12)
		for _, kind := range []string{"oak", "birch", "spruce", "jungle", "acacia", "azalea", "crimson_fungus"} {
			name, log := kind+"_sapling", kind+"_log"
			w.SetBlock(pos(8, 63, 12), block.Of("grass_block"))
			switch kind {
			case "azalea":
				name, log = kind, "oak_log"
			case "crimson_fungus":
				name, log = kind, "crimson_stem"
				w.SetBlock(pos(8, 63, 12), block.Of("crimson_nylium"))
			}
			w.SetBlock(base, block.Of(name))
			p.SetHeldItem(item.Must("bone_meal", 5))
			p.lastClick = click{}
			c.click(base, block.Up, onTop)
			k.is(base, log)
			leaves := 0
			for x := int32(-10); x < 26; x++ {
				for y := int32(64); y < 100; y++ {
					for z := int32(0); z < 30; z++ {
						if at := pos(x, y, z); w.loaded(at) != block.Missing && w.loaded(at) != block.Air() {
							if w.loaded(at).Leaves() || w.loaded(at).Name() == "minecraft:nether_wart_block" {
								leaves++
							}
							w.SetBlock(at, block.Air())
						}
					}
				}
			}
			if leaves < 10 || p.HeldItem().Count != 4 {
				t.Errorf("%s has %d leaves; %v left", kind, leaves, p.HeldItem())
			}
		}
		// Leaves without a tree fall apart, those of players don't.
		w.SetBlock(pos(3, 66, 3), block.Of("oak_leaves").WithBit("persistent_bit", false).WithBit("update_bit", true))
		w.SetBlock(pos(3, 66, 8), block.Of("oak_leaves").WithBit("persistent_bit", true).WithBit("update_bit", true))
		w.SetBlock(pos(3, 66, 12), block.Of("oak_leaves").WithBit("persistent_bit", false).WithBit("update_bit", true))
		w.SetBlock(pos(4, 66, 12), block.Of("oak_log"))
		for _, z := range []int32{3, 8, 12} {
			w.RandomTick(pos(3, 66, z))
		}
		k.is(pos(3, 66, 3), "air")
		k.is(pos(3, 66, 8), "oak_leaves")
		k.is(pos(3, 66, 12), "oak_leaves")
	})
}

func TestPotsAndFrames(t *testing.T) {
	for _, proto := range []int64{589, 748, 766, 2259} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) {
			in(t, proto, func(c *client, w *World, k checker) {
				p := c.p
				p.mode = Survival
				use := func(at world.BlockPos, s item.Stack) {
					p.lastClick = click{}
					p.SetHeldItem(s)
					c.click(at, block.Up, onTop)
				}
				place := func(at world.BlockPos, name string) {
					use(side(at, block.Down), item.Must(name, 1))
					if w.Tile(at) == nil {
						t.Errorf("%s has no data", name)
					}
				}
				pot := pos(6, 64, 10)
				place(pot, "flower_pot")
				use(pot, item.Must("poppy", 2))
				if n := potPlant(w.Tile(pot)).Name(); n != "minecraft:poppy" || p.HeldItem().Count != 1 {
					t.Error("in the pot is", n, p.HeldItem())
				}
				shown := publicTile(w.Tile(pot), proto).GetCompoundTag("PlantBlock").GetString("name")
				if want := map[bool]string{true: "minecraft:red_flower", false: "minecraft:poppy"}[proto < 662]; shown != want {
					t.Errorf("the client sees %q, not %q", shown, want)
				}
				use(pot, item.Stack{})
				if n := potPlant(w.Tile(pot)); n != block.Air() || p.inv.Count(item.Must("poppy", 1)) != 1 {
					t.Error("the flower didn't come out")
				}

				w.SetBlock(pos(9, 64, 11), block.Of("stone"))
				frame := pos(9, 64, 10)
				p.lastClick = click{}
				p.SetHeldItem(item.Must("frame", 1))
				c.click(pos(9, 64, 11), block.North, Vec3{X: 0.5, Y: 0.5})
				k.is(frame, "frame")
				use(frame, item.Must("diamond_sword", 1))
				use(frame, item.Stack{})
				tile := w.Tile(frame)
				if s, _, err := item.Load(tile.GetCompoundTag("Item")); err != nil || s.Name != "minecraft:diamond_sword" || tile.GetFloat("ItemRotation") != 45 {
					t.Error("the frame has", s, err, tile.GetFloat("ItemRotation"))
				}
				if n := publicTile(tile, proto).GetCompoundTag("Item").GetString("Name"); n != "minecraft:diamond_sword" {
					t.Error("the client sees", n)
				}
				c.act(types.PlayerAction_START_BREAK, frame)
				k.is(frame, "frame")
				if g := ground(w); g["minecraft:diamond_sword"] != 1 {
					t.Error("dropped", g)
				}
				sweep(w)
				c.dig(frame, 20)
				k.is(frame, "air")
				sweep(w)

				box := pos(5, 64, 6)
				place(box, "jukebox")
				use(box, item.Must("music_disc_cat", 1))
				if !p.HeldItem().Empty() || w.Tile(box).GetCompoundTag("RecordItem").Len() == 0 {
					t.Error("the disc isn't in the jukebox")
				}
				use(box, item.Stack{})
				if g := ground(w); g["minecraft:music_disc_cat"] != 1 {
					t.Error("dropped", g)
				}
				sweep(w)

				cake := pos(7, 64, 6)
				use(side(cake, block.Down), item.Must("cake", 1))
				p.SetHunger(5)
				for range 7 {
					use(cake, item.Stack{})
				}
				k.is(cake, "air")
				if p.Hunger() != 19 {
					t.Error("after a cake the hunger is", p.Hunger())
				}

				fire := pos(9, 64, 6)
				place(fire, "campfire")
				use(fire, item.Must("beef", 2))
				if p.HeldItem().Count != 1 {
					t.Error("the beef isn't on the fire")
				}
				w.ticks(620)
				if g := ground(w); g["minecraft:cooked_beef"]+p.inv.Count(item.Must("cooked_beef", 1)) != 1 { // it may hop to the player
					t.Error("cooked", g)
				}
				sweep(w)
				use(fire, item.Must("iron_shovel", 1))
				if !w.Block(fire).Bit("extinguished") {
					t.Error("the fire is still on")
				}
				use(fire, item.Must("flint_and_steel", 1))
				if w.Block(fire).Bit("extinguished") || p.HeldItem().Damage() != 1 {
					t.Error("the fire doesn't go on")
				}

				bowl := pos(11, 64, 6)
				place(bowl, "cauldron")
				use(bowl, item.Must("water_bucket", 1))
				if w.Block(bowl).Int("fill_level") != 6 || p.HeldItem().Name != "minecraft:bucket" {
					t.Error("the cauldron has", w.Block(bowl).Data(), p.HeldItem())
				}
				use(bowl, item.Must("glass_bottle", 1))
				if w.Block(bowl).Int("fill_level") != 4 || p.HeldItem().Name != "minecraft:potion" {
					t.Error("the cauldron has", w.Block(bowl).Data(), p.HeldItem())
				}
			})
		})
	}
}

func TestTNT(t *testing.T) {
	in(t, 766, func(c *client, w *World, k checker) {
		p := c.p
		p.mode = Survival
		at := pos(8, 64, 13)
		w.SetBlock(at, block.Of("tnt"))
		w.SetBlock(pos(9, 64, 13), block.Of("tnt"))
		w.SetBlock(pos(8, 64, 14), block.Of("obsidian"))
		w.SetBlock(pos(7, 64, 13), block.Of("chest"))
		p.SetHeldItem(item.Must("flint_and_steel", 1))
		c.click(at, block.Up, onTop)
		k.is(at, "air")
		if l := each[*TNT](w); len(l) != 1 || p.HeldItem().Damage() != 1 {
			t.Error("lit", len(l), p.HeldItem())
		}
		health := p.Health()
		w.ticks(81)
		if l := each[*TNT](w); len(l) != 1 {
			t.Error("the TNT beside isn't lit:", len(l))
		}
		w.ticks(40)
		if len(each[*TNT](w)) != 0 {
			t.Error("still burning")
		}
		k.is(pos(8, 64, 14), "obsidian")
		k.is(pos(8, 63, 13), "air")
		if p.Health() >= health {
			t.Error("the player isn't hurt")
		}
		sweep(w)

		ctx := &Context{Server: c.p.s}
		On(ctx, Normal, func(e *ExplodeEvent) { e.Blocks = nil })
		before := w.Block(pos(2, 63, 2))
		w.Explode(Vec3{X: 2.5, Y: 64, Z: 2.5}, 4, true)
		if w.Block(pos(2, 63, 2)) != before {
			t.Error("a plugin can't save the blocks")
		}
	})
}

func TestFire(t *testing.T) {
	in(t, 766, func(c *client, w *World, k checker) {
		p := c.p
		p.SetHeldItem(item.Must("flint_and_steel", 1))
		c.click(pos(4, 63, 4), block.Up, onTop)
		k.is(pos(4, 64, 4), "fire")
		if !until(100, func() bool { w.ticks(40); return w.Block(pos(4, 64, 4)) == block.Air() }) {
			t.Error("the fire doesn't go out on grass")
		}
		w.SetBlock(pos(10, 63, 4), block.Of("netherrack"))
		w.setFire(pos(10, 64, 4))
		w.ticks(4000)
		k.is(pos(10, 64, 4), "fire")
		w.SetBlock(pos(12, 63, 12), block.Of("soul_sand"))
		w.setFire(pos(12, 64, 12))
		k.is(pos(12, 64, 12), "soul_fire")

		wood := []world.BlockPos{}
		for x := int32(8); x < 13; x++ {
			for y := int32(64); y < 67; y++ {
				w.SetBlock(pos(x, y, 6), block.Of("oak_planks"))
				wood = append(wood, pos(x, y, 6))
			}
		}
		w.setFire(pos(10, 64, 5))
		w.ticks(12000)
		left := 0
		for _, q := range wood {
			if w.Block(q).Name() == "minecraft:oak_planks" {
				left++
			}
		}
		if left > 10 {
			t.Error("the fire left", left, "planks")
		}
	})
}

func TestFallingBlocks(t *testing.T) {
	in(t, 766, func(c *client, w *World, k checker) {
		p := c.p
		p.mode = Survival
		drop := func(at world.BlockPos, name string) {
			w.SetBlock(at, block.Of(name))
			w.Update(at)
			w.ticks(40)
		}
		drop(pos(3, 70, 3), "gravel")
		k.is(pos(3, 64, 3), "gravel")
		w.SetBlock(pos(5, 64, 3), block.Of("torch"))
		drop(pos(5, 70, 3), "sand")
		if g := ground(w); g["minecraft:sand"] != 1 {
			t.Error("the sand should break on a torch:", g)
		}
		w.SetBlock(pos(5, 64, 8), block.Of("water"))
		drop(pos(5, 70, 8), "white_concrete_powder")
		if g := w.Block(pos(5, 64, 8)).Name(); g != "minecraft:white_concrete" {
			t.Error("the powder became", g)
		}
		health := p.Health()
		drop(pos(8, 71, 8), "anvil")
		if p.Health() >= health {
			t.Error("the anvil didn't hurt")
		}
		f := w.newFalling(Vec3{X: 1, Y: 80, Z: 1}, block.Of("red_sand"))
		saved := f.save()
		if g, ok := loadFalling(w, saved, Location{Pos: f.pos}).(*FallingBlock); !ok || g.id != f.id {
			t.Error("saved wrong")
		}
	})
}

func TestPlates(t *testing.T) {
	in(t, 748, func(c *client, w *World, k checker) {
		at := pos(4, 64, 4)
		w.SetBlock(at, block.Of("wooden_pressure_plate"))
		w.DropItem(Vec3{X: 4.5, Y: 64.8, Z: 4.5}, item.Must("stone", 1), &Vec3{})
		w.ticks(20)
		if w.Block(at).Int("redstone_signal") != 15 {
			t.Error("the plate doesn't feel the item")
		}
		sweep(w)
		w.ticks(30)
		if w.Block(at).Int("redstone_signal") != 0 {
			t.Error("the plate stays down")
		}
		w.SetTime(6000)
		w.SetBlock(at, block.Of("daylight_detector"))
		w.daylight(at, w.Block(at))
		if n := w.Block(at).Int("redstone_signal"); n != 15 {
			t.Error("at noon the sensor says", n)
		}
	})
}

func TestItemsBurn(t *testing.T) {
	in(t, 748, func(c *client, w *World, k checker) {
		w.SetBlock(pos(4, 64, 4), block.Of("lava"))
		w.DropItem(Vec3{X: 4.5, Y: 64.8, Z: 4.5}, item.Must("stone", 1), &Vec3{})
		w.DropItem(Vec3{X: 4.5, Y: 64.8, Z: 4.5}, item.Must("netherite_ingot", 1), &Vec3{})
		w.ticks(40)
		if g := ground(w); g["minecraft:stone"] != 0 || g["minecraft:netherite_ingot"] != 1 {
			t.Error("left", g)
		}
	})
}

func TestLand(t *testing.T) {
	for _, kind := range []string{"normal", "nether"} {
		g, err := newGenerator(kind, "", 12345)
		if err != nil {
			t.Fatal(err)
		}
		other, _ := newGenerator(kind, "", 12345)
		seen := map[string]int{}
		for x := range int32(8) {
			for z := range int32(8) {
				c := g.chunk(world.ChunkPos{X: x/2*40 + x%2, Z: z/2*40 + z%2})
				for bx := range uint8(16) {
					for bz := range uint8(16) {
						for y := int32(-1); y < 128; y++ {
							seen[strings.TrimPrefix(c.Block(bx, y, bz, 0).Name(), "minecraft:")]++
						}
					}
				}
			}
		}
		// Whatever the order, the same land comes out.
		order := rand.Perm(49)
		for _, i := range order {
			at := world.ChunkPos{X: int32(i%7) - 3, Z: int32(i/7) - 3}
			a, b := g.chunk(at), other.chunk(at)
			for bx := range uint8(16) {
				for bz := range uint8(16) {
					for y := int32(0); y < 128; y++ {
						if a.Block(bx, y, bz, 0) != b.Block(bx, y, bz, 0) {
							t.Fatalf("%s %v differs", kind, at)
						}
					}
				}
			}
		}
		want := []string{"bedrock", "stone", "water", "grass_block", "dirt", "sand", "gravel", "coal_ore", "diamond_ore", "oak_log", "oak_leaves", "short_grass"}
		if kind == "nether" {
			want = []string{"bedrock", "netherrack", "lava", "quartz_ore"}
		}
		for _, n := range want {
			if seen[n] == 0 {
				t.Errorf("%s has no %s: %v", kind, n, seen)
			}
		}
		t.Log(kind, g.spawn(), seen)
	}
}

func BenchmarkLand(b *testing.B) {
	g, _ := newGenerator("normal", "", 1)
	for i := range b.N {
		g.chunk(world.ChunkPos{X: int32(i % 100), Z: int32(i / 100)})
	}
}

// By itself nothing grows or dries out in a world, unless it's turned on for it.
func TestGrowthIsPerWorld(t *testing.T) {
	in(t, 766, func(c *client, w *World, k checker) {
		run := func() {
			for range 600 {
				w.now++
				w.grows(&turn{w: w, until: time.Now().Add(time.Hour)})
			}
		}
		w.SetBlock(pos(11, 63, 11), block.Of("farmland").WithInt("moisturized_amount", 0))
		w.s.Conf.Ticking.Blocks = 100
		run()
		k.is(pos(11, 63, 11), "farmland")
		w.NothingGrows = false
		run()
		if n := w.Block(pos(11, 63, 11)).Name(); n == "minecraft:farmland" {
			t.Error("the farmland is still there")
		}
	})
}
