# 16. Custom Blocks

[Guide Contents](GUIDE.md)

Registration and texture rules are the same as for [custom items](15-custom-items.md). Complete examples: [examples/ruby](../examples/ruby/ruby.go), and [examples/furniture](../examples/furniture/furniture.go) for models, several looks, and translucent blocks.

```go
//go:embed images/ruby_ore.png
var oreImage []byte

var Ore = block.Register(block.Custom{
	Name: "myserver:ruby_ore", Title: "Ruby Ore", Texture: block.Image(oreImage), Sound: "stone",
	Hardness: 3, Tool: block.Pickaxe, Level: block.IronLevel,
	Drops: []block.Drop{{Item: "myserver:ruby", Min: 1, Max: 3}},
})
```

In code, use custom blocks like any other block: `w.SetBlock(at, Ore)` and `e.Block.Is(Ore)`.

| Field | Meaning |
|---|---|
| `Texture`, `Textures` | Texture for all faces or individual faces: `up`, `down`, `north` (front), `south`, `east`, `west`, and `side`. |
| `Render` | `block.Opaque`, `block.Cutout` (transparent cutouts, like leaves), `block.Blend` (translucent, like glass). |
| `Model`, `Geometry` | Blockbench model (Bedrock geometry JSON file). |
| `Box`, `WalkThrough`, `SeeThrough` | Collision bounds, ability to walk through, and light transmission. |
| `Turns` | Rotate the block's front toward the player placing it. |
| `Looks` | Additional appearances of the same block (up to 15). |
| `Hardness` | Breaking hardness; stone is 1.5, and -1 means unbreakable. |
| `Tool`, `Level` | Appropriate tool and minimum material tier. |
| `Drops`, `NoDrops` | Dropped items; defaults to the block itself. |
| `Light`, `Friction`, `Burns`, `BlastResistance`, `Sound` | Light, friction, flammability, blast resistance, and sound. |

## Changing Appearance

A lamp that turns on when clicked:

```go
func lamps(ctx *server.Context, lamp block.ID) {
	server.On(ctx, server.Normal, func(e *server.PlayerInteractEvent) {
		if e.Left || !e.Block.Is(lamp) || e.Player.Sneaking() {
			return
		}
		e.Cancel()
		e.World.SetBlock(e.Pos, e.Block.WithLook(1-e.Block.Look()))
	})
}
```

`Looks: []block.Look{{Texture: …, Light: 15}}` defines appearance 1; appearance 0 is the base block.

If a custom block's plugin is removed, the blocks remain in the world but appear as unknown blocks to players. Restoring the plugin restores the blocks' appearance. Its items stay in the chests and other blocks they are in; if such a block is broken meanwhile, they lie there as dropped items once the plugin is back.
