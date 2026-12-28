// Package ruby shows custom items and blocks: an ore, the gem it leaves, a sword, a crown to wear, an apple and a lamp
// that is switched on by a click. The pictures are built into the program; the server makes a resource pack of them.
package ruby

import (
	"embed"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/server"
)

//go:embed images/*.png
var images embed.FS

func image(name string) block.Texture {
	b, err := images.ReadFile("images/" + name + ".png")
	if err != nil {
		panic(err)
	}
	return block.Image(b)
}

// Items and blocks are registered in variables of the package: once the server has started it's too late.
var (
	Ruby = item.Register(item.Custom{Name: "example:ruby", Title: "Ruby", Texture: image("ruby")})

	Sword = item.Register(item.Custom{Name: "example:ruby_sword", Title: "Ruby Sword", Texture: image("ruby_sword"), Group: "itemGroup.name.sword",
		Tool: block.Sword, Level: block.DiamondLevel, Damage: 10, Durability: 2000, Repair: "example:ruby"})

	Pickaxe = item.Register(item.Custom{Name: "example:ruby_pickaxe", Title: "Ruby Pickaxe", Texture: image("ruby_pickaxe"), Group: "itemGroup.name.pickaxe",
		Tool: block.Pickaxe, Level: block.DiamondLevel, Speed: 14, Damage: 6, Durability: 2000, Repair: "example:ruby"})

	Crown = item.Register(item.Custom{Name: "example:ruby_crown", Title: "Ruby Crown", Texture: image("ruby_crown"), Durability: 500,
		Armor: &item.Armor{Slot: 0, Points: 4, Worn: read("crown_worn")}})

	Apple = item.Register(item.Custom{Name: "example:ruby_apple", Title: "Ruby Apple", Texture: image("ruby_apple"), Glint: true, Cooldown: 100,
		Food: &item.Food{Hunger: 6, Saturation: 8, Always: true, Gives: []effect.Effect{{Type: effect.Regeneration, Duration: 200, Amplifier: 1}}}})

	Ore = block.Register(block.Custom{Name: "example:ruby_ore", Title: "Ruby Ore", Texture: image("ruby_ore"), Sound: "stone", Category: "nature", Group: "itemGroup.name.ore",
		Hardness: 3, Tool: block.Pickaxe, Level: block.IronLevel, Drops: []block.Drop{{Item: "example:ruby", Min: 1, Max: 2}}})

	Lamp = block.Register(block.Custom{Name: "example:ruby_lamp", Title: "Ruby Lamp", Texture: image("ruby_lamp"), Sound: "glass", Hardness: 0.3,
		Textures: map[string]block.Texture{"north": image("ruby_lamp_front")}, Turns: true,
		Looks: []block.Look{{Texture: image("ruby_lamp_on"), Textures: map[string]block.Texture{"north": image("ruby_lamp_on")}, Light: 15}}})
)

func read(name string) []byte { return image(name).Image }

func init() {
	server.Register(server.Plugin{Name: "Ruby", Version: "1.0.0", Enable: enable})
}

func enable(ctx *server.Context) error {
	gem, stick := item.Any("example:ruby"), item.Any("stick")
	none := item.Ingredient{}
	err := ctx.Server.AddRecipe(
		&item.Recipe{Station: "crafting_table", Width: 1, Input: []item.Ingredient{gem, gem, stick}, Output: []item.Stack{Sword}},
		&item.Recipe{Station: "crafting_table", Width: 3, Input: []item.Ingredient{gem, gem, gem, none, stick, none, none, stick, none}, Output: []item.Stack{Pickaxe}},
		&item.Recipe{Station: "furnace", Input: []item.Ingredient{item.Any("example:ruby_ore")}, Output: []item.Stack{Ruby}},
	)
	if err != nil {
		return err
	}
	// A click on the lamp switches it on and off.
	server.On(ctx, server.Normal, func(e *server.PlayerInteractEvent) {
		if e.Left || !e.Block.Is(Lamp) || e.Player.Sneaking() {
			return
		}
		e.Cancel()
		e.World.SetBlock(e.Pos, e.Block.WithLook(1-e.Block.Look()))
		e.World.PlaySound(e.Player.Location().Pos, "random.click", 1, 1)
	})
	return nil
}
