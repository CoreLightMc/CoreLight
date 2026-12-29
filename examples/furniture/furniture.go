// Package furniture shows custom blocks with models of their own: a chair whose cushion changes its colour, a table and a
// lamp, and also a coloured window, a trampoline and a present. The models are Blockbench files (Bedrock geometry).
package furniture

import (
	"embed"
	"errors"

	"corelight/block"
	"corelight/item"
	"corelight/server"
)

//go:embed images/*.png models/*.json
var files embed.FS

func read(name string) []byte {
	b, err := files.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return b
}

func image(name string) block.Texture { return block.Image(read("images/" + name + ".png")) }

func box(x1, y1, z1, x2, y2, z2 float64) *block.Box {
	return &block.Box{From: [3]float64{x1, y1, z1}, To: [3]float64{x2, y2, z2}}
}

// "cushion" and "shade" are materials that the models name; everything else in them has the block's Texture.
var (
	Chair = block.Register(block.Custom{Name: "furniture:chair", Title: "Chair", Texture: image("wood"),
		Textures: map[string]block.Texture{"cushion": image("cushion_red")}, Model: read("models/chair.geo.json"),
		Box: box(2, 0, 2, 14, 9, 14), Turns: true, Hardness: 1, Tool: block.Axe, Burns: true, Sound: "wood",
		Looks: []block.Look{
			{Textures: map[string]block.Texture{"cushion": image("cushion_blue")}},
			{Textures: map[string]block.Texture{"cushion": image("cushion_green")}},
		}})

	Table = block.Register(block.Custom{Name: "furniture:table", Title: "Table", Texture: image("wood"),
		Model: read("models/table.geo.json"), Hardness: 1, Tool: block.Axe, Burns: true, Sound: "wood"})

	Lamp = block.Register(block.Custom{Name: "furniture:lamp", Title: "Lamp", Texture: image("wood"),
		Textures: map[string]block.Texture{"shade": image("shade_off")}, Model: read("models/lamp.geo.json"),
		Box: box(3, 0, 3, 13, 16, 13), Hardness: 0.3, Sound: "wood",
		Looks: []block.Look{{Textures: map[string]block.Texture{"shade": image("shade_on")}, Light: 15}}})

	Window = block.Register(block.Custom{Name: "furniture:window", Title: "Coloured Window", Texture: image("window"),
		Render: block.Blend, Hardness: 0.3, Sound: "glass"})

	Trampoline = block.Register(block.Custom{Name: "furniture:trampoline", Title: "Trampoline", Texture: image("trampoline_side"),
		Textures: map[string]block.Texture{"up": image("trampoline_top")}, Hardness: 0.8, Sound: "cloth"})

	Present = block.Register(block.Custom{Name: "furniture:present", Title: "Present", Texture: image("gift_side"),
		Textures: map[string]block.Texture{"up": image("gift_top"), "down": image("gift_top")}, Hardness: 0.2, Sound: "cloth",
		Drops: []block.Drop{{Item: "diamond", Min: 1, Max: 3}}})
)

func init() {
	server.Register(server.Plugin{Name: "Furniture", Version: "1.0.0", Enable: enable})
}

func enable(ctx *server.Context) error {
	planks, wool, none := item.Any("oak_planks"), item.Any("red_wool"), item.Ingredient{}
	if err := ctx.Server.AddRecipe(&item.Recipe{Station: "crafting_table", Width: 2,
		Input: []item.Ingredient{planks, none, planks, wool}, Output: []item.Stack{item.OfBlock(Chair, 1)}}); err != nil {
		return err
	}

	// A right click changes the look of the chair and the lamp, and opens the present.
	server.On(ctx, server.Normal, func(e *server.PlayerInteractEvent) {
		if e.Left || e.Player.Sneaking() {
			return
		}
		at := e.Player.Location().Pos
		switch {
		case e.Block.Is(Chair):
			e.World.SetBlock(e.Pos, e.Block.WithLook((e.Block.Look()+1)%3))
			e.World.PlaySound(at, "dig.cloth", 1, 1)
		case e.Block.Is(Lamp):
			e.World.SetBlock(e.Pos, e.Block.WithLook(1-e.Block.Look()))
			e.World.PlaySound(at, "random.click", 1, 1)
		case e.Block.Is(Present):
			e.World.SetBlock(e.Pos, block.Air())
			e.World.PlaySound(at, "random.levelup", 1, 1)
			e.Player.Give(item.Must("diamond", 1))
		default:
			return
		}
		e.Cancel()
	})

	// Whoever lands on the trampoline is thrown up again; sneaking stops it.
	server.On(ctx, server.Monitor, func(e *server.PlayerMoveEvent) {
		p := e.Player
		if e.From.Pos.Y-e.To.Pos.Y < 0.01 || p.Sneaking() || p.Flying() || !on(e.To) {
			return
		}
		p.SetMotion(server.Vec3{Y: 1})
		e.To.World.PlaySound(e.To.Pos, "mob.slime.small", 1, 1)
	})
	server.On(ctx, server.Normal, func(e *server.PlayerDamageEvent) {
		if e.Cause == server.ByFall && on(e.Player.Location()) {
			e.Cancel()
		}
	})

	ctx.Server.AddPermission("furniture.command", server.ForOps)
	ctx.AddCommand(server.Command{Name: "furniture", Description: "Gives one of every piece of furniture", Permission: "furniture.command",
		Run: func(by server.CommandSender, args []string) error {
			p, ok := by.(*server.Player)
			if !ok {
				return errors.New("only players can do this")
			}
			for _, b := range []block.ID{Chair, Table, Lamp, Window, Trampoline, Present} {
				p.Give(item.OfBlock(b, 1))
			}
			return nil
		}})
	return nil
}

// on tells whether the feet are on a trampoline.
func on(l server.Location) bool {
	l.Pos.Y -= 0.05 // what the game sends isn't exact
	return l.World.Block(l.Block()).Is(Trampoline)
}
