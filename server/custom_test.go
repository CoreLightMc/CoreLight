package server

import (
	"archive/zip"
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/world"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

func picture(c color.Color) []byte {
	m := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for i := range 256 {
		m.Set(i%16, i/16, c)
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	return b.Bytes()
}

var red = picture(color.RGBA{200, 0, 30, 255})

// Every test of this package runs with these in the game.
var (
	stoneBefore = block.Of("stone") // the lists were used before: they must be made anew

	testOre = block.Register(block.Custom{Name: "test:ruby_ore", Texture: block.Image(red), Hardness: 3, Tool: block.Pickaxe, Level: block.IronLevel,
		Drops: []block.Drop{{Item: "test:ruby", Min: 2, Max: 2}}, Sound: "stone", Group: "itemGroup.name.ore", Category: "nature"})
	testLamp = block.Register(block.Custom{Name: "test:lamp", Title: "Magic Lamp", Texture: block.Named("glowstone"), Textures: map[string]block.Texture{"north": block.Image(red)},
		Box: &block.Box{From: [3]float64{4, 0, 0}, To: [3]float64{12, 8, 4}}, Turns: true, Hardness: 0.5,
		Looks: []block.Look{{Light: 15, Texture: block.Named("sea_lantern")}, {Light: -1}}})
	testStairs = block.Register(block.Custom{Name: "test:odd_stairs", Texture: block.Named("stone"), Hardness: 1}) // its name must not make it stairs
	testMist   = block.Register(block.Custom{Name: "zz:mist", Texture: block.Named("web"), Render: block.Cutout, WalkThrough: true, NotInMenu: true})

	testRuby  = item.Register(item.Custom{Name: "test:ruby", Texture: block.Image(red), Fuel: 100})
	testSword = item.Register(item.Custom{Name: "test:ruby_sword", Title: "Ruby Sword", Texture: block.Image(red), Tool: block.Sword, Level: block.DiamondLevel, Damage: 12,
		Durability: 100, Group: "itemGroup.name.sword", Repair: "test:ruby"})
	testPick = item.Register(item.Custom{Name: "test:ruby_pickaxe", Texture: block.Image(red), Tool: block.Pickaxe, Level: block.DiamondLevel, Speed: 20, Durability: 3})
	testHelm = item.Register(item.Custom{Name: "test:crown", Texture: block.Image(red), Armor: &item.Armor{Slot: 0, Points: 5, Worn: red}})
	testCake = item.Register(item.Custom{Name: "test:snack", Texture: block.Image(red), Cooldown: 40,
		Food: &item.Food{Hunger: 3, Saturation: 2, Always: true, Gives: []effect.Effect{{Type: effect.Speed, Duration: 100}}}})
	testWand = item.Register(item.Custom{Name: "test:wand", Texture: block.Named("stick"), Cooldown: 20, Max: 1})
)

func hashOf(name string) uint64 { h := fnv.New64(); h.Write([]byte(name)); return h.Sum64() }

func TestCustomNumbers(t *testing.T) {
	if stoneBefore != block.Of("stone") {
		t.Error("the numbers of the game's blocks moved")
	}
	for _, proto := range protocol.ACCEPTED_PROTOCOL {
		p, v := block.ForProtocol(int32(proto)), item.ForProtocol(int32(proto))
		seen := map[uint32]bool{}
		for _, b := range block.Customs() {
			for i, id := range b.States {
				n := p.Network(id)
				back, ok := p.Server(n)
				if !ok || back != id || seen[n] {
					t.Fatalf("%d: %s is %d, which is %s", proto, id, n, back)
				}
				if i > 0 && n != p.Network(b.States[i-1])+1 {
					t.Errorf("%d: the states of %s aren't together", proto, b.Name)
				}
				seen[n] = true
				if s, ok := p.State(id); !ok || s.Name != b.Name {
					t.Errorf("%d: %s is called %s", proto, id, s)
				}
			}
			// The blocks before and after it, by the names that this version has for them.
			for _, d := range []int{-1, len(b.States)} {
				n := int(p.Network(b.States[0])) + d
				if o, ok := p.Server(uint32(n)); ok && n >= 0 {
					if s, ok := p.State(o); ok && p.Network(o) == uint32(n) && (hashOf(s.Name) < hashOf(b.Name)) != (d < 0) {
						t.Errorf("%d: %s is on the wrong side of %s", proto, s.Name, b.Name)
					}
				}
			}
		}
		for _, s := range []item.Stack{testRuby, testSword, item.OfBlock(testOre, 1), item.OfBlock(testLamp, 1), item.Must("stone", 1), item.Must("oak_stairs", 1)} {
			n, ok := v.ToNetwork(s)
			back, err := v.FromNetwork(n)
			if back.Count = 1; !ok || err != nil || !back.Equal(s) {
				t.Errorf("%d: %v became %v, %v", proto, s, back, err)
			}
		}
	}
}

func TestCustomPackets(t *testing.T) {
	for _, proto := range protocol.ACCEPTED_PROTOCOL {
		props := blockProperties(proto)
		if len(props)-len(gameBlockProperties(proto)) != 4 {
			t.Errorf("%d: %d blocks described", proto, len(props))
		}
		found := 0
		for _, e := range itemTable(proto) {
			if strings.HasPrefix(e.StringId, "test:") || strings.HasPrefix(e.StringId, "zz:") {
				found++
				c := e.ComponentNbt.GetRoot().(*nbt.Compound)
				if e.StringId == "test:ruby_sword" && (!e.ComponentBased || c.GetCompoundTag("components").GetCompoundTag("item_properties").GetInt("damage") != 11) {
					t.Errorf("%d: the sword is %v", proto, c)
				}
			}
		}
		if found != 10 {
			t.Errorf("%d: %d items in the list", proto, found)
		}
		menu := creativeFor(proto).packet.(*packet.CreativeContentPacket)
		ours := 0
		for _, e := range menu.Items {
			if s := item.Creative()[e.EntryId-1].Item; s.Vanilla() == "" {
				ours++
			}
		}
		if ours != 9 {
			t.Errorf("%d: %d in the creative menu", proto, ours)
		}
	}
	for i, e := range item.Creative() {
		if e.Item.Name == "test:ruby_sword" && (e.Group == nil || e.Group.Name != "itemGroup.name.sword" || item.Creative()[i-1].Group != e.Group) {
			t.Errorf("the sword is in the group %v", e.Group)
		}
	}
}

func TestCustomPack(t *testing.T) {
	a, err := customPack()
	b, _ := customPack()
	if err != nil || !bytes.Equal(a, b) {
		t.Fatal("the pack isn't the same each time", err)
	}
	z, err := zip.NewReader(bytes.NewReader(a), int64(len(a)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	for _, want := range []string{"manifest.json", "blocks.json", "texts/en_US.lang", "textures/terrain_texture.json", "textures/item_texture.json",
		"textures/blocks/corelight_test_ruby_ore.png", "textures/blocks/corelight_test_lamp_north.png", "textures/items/corelight_test_ruby.png",
		"textures/models/armor/corelight_test_crown.png", "attachables/corelight_test_crown.json"} {
		if !slices.Contains(names, want) {
			t.Errorf("%s isn't in the pack: %v", want, names)
		}
	}
	dir := t.TempDir()
	s := start(t, dir)
	defer stop(t, s)
	if n := len(s.packs.list); n != 1 || s.packs.list[0].version != "1.0.0" {
		t.Errorf("%d packs", n)
	}
	if _, err := os.Stat(filepath.Join(dir, customPackFile)); err != nil {
		t.Error(err)
	}
}

func TestCustomsInGame(t *testing.T) {
	for _, proto := range []int64{589, 748, 766, 2259} {
		t.Run(fmt.Sprint(proto), func(t *testing.T) { testCustoms(t, proto) })
	}
}

func testCustoms(t *testing.T, proto int64) {
	s, c := setup(t, proto)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		p := c.p
		w := field(p)
		top := Vec3{X: 0.5, Y: 1, Z: 0.5}
		p.mode = Survival
		p.SetHeldItem(item.OfBlock(testLamp, 2))
		c.click(pos(8, 63, 10), block.Up, top) // the player looks south, so the front shows to the north
		lamp := w.Block(pos(8, 64, 10))
		if f, ok := lamp.Facing(); lamp.Name() != "test:lamp" || !ok || f != block.North || p.HeldItem().Count != 1 {
			t.Errorf("placed %s, %d left", lamp, p.HeldItem().Count)
		}
		if low, high, ok := lamp.Box(); !ok || low != [3]float64{0.25, 0, 0} || high != [3]float64{0.75, 0.5, 0.25} {
			t.Errorf("the box is %v %v", low, high)
		}
		if low, high, _ := lamp.WithFacing(block.West).Box(); low != [3]float64{0, 0, 0.25} || high != [3]float64{0.25, 0.5, 0.75} {
			t.Errorf("turned to the west the box is %v %v", low, high)
		}
		if low, high, _ := lamp.WithFacing(block.South).Box(); low != [3]float64{0.25, 0, 0.75} || high != [3]float64{0.75, 0.5, 1} {
			t.Errorf("turned to the south the box is %v %v", low, high)
		}
		lit := lamp.WithLook(1)
		if lamp.Light() != 0 || lit.Light() != 15 || lit.Look() != 1 || lamp.WithLook(9) != lamp || !lamp.Transparent() || lamp.LightFilter() != 0 {
			t.Errorf("light %d and %d", lamp.Light(), lit.Light())
		}
		if testOre.LightFilter() != 15 || testOre.Height() != 1 || !testOre.Solid() || testMist.Solid() || testMist.Height() != 0 || testStairs.Transparent() {
			t.Error("shapes are wrong")
		}
		w.set(pos(8, 64, 10), block.Air())

		// The ore needs an iron pickaxe.
		w.set(pos(9, 64, 9), testOre)
		p.SetHeldItem(item.Must("stone_pickaxe", 1))
		c.dig(pos(9, 64, 9), 600)
		if g := ground(w); w.Block(pos(9, 64, 9)) != block.Air() || len(g) != 0 {
			t.Errorf("a stone pickaxe got %v", g)
		}
		w.set(pos(9, 64, 9), testOre)
		p.SetHeldItem(testPick)
		c.act(types.PlayerAction_START_BREAK, pos(9, 64, 9))
		for range 12 { // the client says nothing more: the server ends it
			p.tickBreaking()
		}
		if g := ground(w); w.Block(pos(9, 64, 9)) != block.Air() || g["test:ruby"] != 2 || p.HeldItem().Damage() != 1 {
			t.Errorf("the ruby pickaxe got %v, damage %d", g, p.HeldItem().Damage())
		}
		sweep(w)
		p.SetHeldItem(testPick.WithDamage(2))
		if s := p.HeldItem().WearByBreaking(testOre); !s.Empty() {
			t.Errorf("the pickaxe should be broken: %v", s)
		}

		if testSword.AttackDamage() != 12 || testSword.MaxCount() != 1 || !testSword.CanHave(item.Sharpness) || testSword.CanHave(item.Efficiency) || testRuby.FuelTime() != 100 {
			t.Error("the sword isn't a sword")
		}
		p.SetHeldItem(testHelm)
		p.useHeld()
		if p.armor.Item(0).Name != "test:crown" || !p.HeldItem().Empty() || p.armor.Item(0).ArmorPoints() != 5 {
			t.Errorf("wearing %v", p.armor.Item(0))
		}
		p.SetHeldItem(testCake.WithCount(2))
		p.food = 10
		p.useHeld()
		p.now += 40
		p.useHeld()
		if p.food != 13 || p.HeldItem().Count != 1 || p.effects[effect.Speed].Duration == 0 || p.Cooldown("test:snack") != 40 {
			t.Errorf("food %v, left %v, cooldown %d", p.food, p.HeldItem(), p.Cooldown("test:snack"))
		}
		used := 0
		On(&Context{Server: s}, Normal, func(e *PlayerItemUseEvent) { used++ })
		p.SetHeldItem(testWand)
		p.useHeld()
		p.useHeld()
		if used != 1 {
			t.Errorf("the wand was used %d times", used)
		}

		// From the creative menu.
		p.mode = Creative
		i := slices.IndexFunc(item.Creative(), func(e item.CreativeEntry) bool { return e.Item.Name == "test:ruby_sword" })
		p.inv.SetItem(3, item.Stack{})
		if !c.ask(&types.CreativeCreateStackRequestAction{CreativeItemId: int64(i + 1)}, c.made(1, 3)) || p.inv.Item(3).Name != "test:ruby_sword" {
			t.Errorf("creative gave %v", p.inv.Item(3))
		}
	})
}

// Custom blocks and items must be there after a restart, and blocks of a plugin that is gone must not get lost.
func TestCustomsAreSaved(t *testing.T) {
	dir := t.TempDir()
	gone := block.Keep(block.StateData{Name: "old:thing", States: map[string]nbt.Tag{"old:side": nbt.Int(3)}})
	if gone.Name() != "old:thing" || gone.Data().States["old:side"] != nbt.Int(3) || block.ForProtocol(766).Network(gone) != block.ForProtocol(766).Network(block.Unknown()) {
		t.Errorf("an unknown block is %s", gone)
	}
	lamp := testLamp.WithFacing(block.East).WithLook(2)
	chest, stand := pos(1, 10, 1), pos(3, 10, 3)
	s := start(t, dir)
	s.defaultWorld.Wait(func() {
		w := s.DefaultWorld()
		w.SetBlock(pos(0, 10, 0), testOre)
		w.SetBlock(pos(0, 11, 0), lamp)
		w.SetBlock(pos(0, 12, 0), gone)
		w.SetBlock(chest, block.Of("chest"))
		w.Container(chest).SetItem(4, testSword.WithDamage(7))
		w.SetBlock(stand, testStairs)
	})
	stop(t, s)
	s = start(t, dir)
	defer stop(t, s)
	s.defaultWorld.Wait(func() {
		w := s.DefaultWorld()
		for at, want := range map[world.BlockPos]block.ID{pos(0, 10, 0): testOre, pos(0, 11, 0): lamp, pos(0, 12, 0): gone, stand: testStairs} {
			if got := w.Block(at); got != want {
				t.Errorf("%v is %s, not %s", at, got, want)
			}
		}
		if i := w.Container(chest).Item(4); !i.Equal(testSword.WithDamage(7)) {
			t.Errorf("the chest has %v", i)
		}
	})
}

func TestCustomMistakes(t *testing.T) {
	stop(t, start(t, t.TempDir()))
	for _, f := range []func(){func() { block.Register(block.Custom{Name: "test:late", Texture: block.Named("stone")}) },
		func() { item.Register(item.Custom{Name: "test:late", Texture: block.Named("stick")}) }} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("something was registered too late")
				}
			}()
			f()
		}()
	}
	for name, ok := range map[string]bool{"a:b": true, "ruby": false, "A:b": false, "minecraft:x": false, "a:b c": false, "a:b/c": true, "": false} {
		if (block.CheckName(name) == nil) != ok {
			t.Errorf("the name %q", name)
		}
	}
}
