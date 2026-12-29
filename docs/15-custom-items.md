# 15. Custom Items

[Guide Contents](GUIDE.md)

Complete example with textures: [examples/ruby](../examples/ruby/ruby.go).

```go
//go:embed images/ruby.png
var rubyImage []byte

//go:embed images/ruby_sword.png
var swordImage []byte

var (
	Ruby = item.Register(item.Custom{Name: "myserver:ruby", Title: "Ruby", Texture: block.Image(rubyImage)})

	Sword = item.Register(item.Custom{Name: "myserver:ruby_sword", Title: "Ruby Sword", Texture: block.Image(swordImage),
		Tool: block.Sword, Level: block.DiamondLevel, Damage: 10, Durability: 2000, Repair: "myserver:ruby"})
)
```

(The file must also contain `import _ "embed"`.)

- Textures are PNG files, usually 16 by 16 pixels. **The server automatically generates the resource pack** and sends it to players; it is also written to `run/custom_pack.zip`.
- Register items in a package-level variable or `init`. Registering during `Enable` is too late and causes an error.
- Names must have your own namespace and **must never change**; worlds and player data identify items by name.
- Items also appear in the creative menu, `/give`, and crafting recipes. In code: `Ruby.WithCount(5)` or `item.Must("myserver:ruby", 5)`.

| Field | Meaning |
|---|---|
| `Max` | Maximum stack size; defaults to 64. |
| `Tool`, `Level`, `Speed` | Tool type, material tier, and mining speed. |
| `Damage`, `Durability`, `Enchantability`, `Repair` | Attack damage, durability, enchantability, and repair item. |
| `Armor` | Armor: `&item.Armor{Slot: 0, Points: 4, Worn: png}` |
| `Food` | Food: `&item.Food{Hunger: 6, Saturation: 8, Gives: …}` |
| `Cooldown`, `Fuel` | Cooldown ticks after use and furnace burn time in ticks. |
| `Glint`, `Held`, `OffHand` | Enchantment glint, tool-like held appearance, and offhand support. |
| `Category`, `Group`, `NotInMenu` | Placement in the creative menu. |
| `Components` | Additional vanilla item components. |

Use an existing resource-pack texture: `Texture: block.Named("my_texture")`.

## Handling Clicks

```go
server.On(ctx, server.Normal, func(e *server.PlayerItemUseEvent) {
	if e.Item.Name != "myserver:wand" {
		return
	}
	e.Cancel()
	e.Player.SetMotion(server.Vec3{Y: 0.8})
})
```

## Behind a Proxy

Some proxies send resource packs themselves. In that case, copy `run/custom_pack.zip` into the proxy's packs directory and replace it whenever textures change. Items and blocks must be identical across all servers behind a proxy because the game receives their registries only when connecting.
