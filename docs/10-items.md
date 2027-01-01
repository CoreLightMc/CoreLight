# 10. Items, Inventory, and Crafting Recipes

[Guide Contents](GUIDE.md)

`item.Stack` is a **value**: the `With…` methods return a new copy without changing the original item. To modify an item in an inventory, place it back with `SetItem`.

## Creating Items

```go
sword := item.Must("diamond_sword", 1). // Invalid names panic; use only for constant names.
	WithCustomName("§r§bIce sword").
	WithLore("§r§7Very cold").
	WithEnchantment(9, 5) // 9 = sharpness

typed, err := item.Parse("golden_apple", 3) // For input from a user or a file.
if err != nil {
	return err
}
p.Give(sword, typed)
```

Names without a namespace default to `minecraft:`. Use the full name for custom items: `item.Must("example:ruby", 1)`. Look up an enchantment ID by name: `id, max, ok := item.ParseEnchantment("sharpness")`.

Reading properties: `s.Name`, `s.Count`, `s.Empty()`, `s.CustomName()`, `s.Lore()`, `s.Enchantment(9)`, `s.Damage()` (wear), and `s.SameType(other)`.

## Hidden Item Data

Do not rely on the display name to identify your custom items; players can rename items at an anvil.

```go
key := item.Must("tripwire_hook", 1).WithTag("crate", nbt.String("rare"))
p.Give(key)
if p.HeldItem().NBT.GetString("crate") == "rare" {
	p.SetHeldItem(p.HeldItem().WithCount(p.HeldItem().Count - 1))
}
```

## Inventory

`p.Inventory()` (hotbar slots 0–8), `p.Armor()` (0 for helmet through 3 for boots), `p.OffHand()`, `p.EnderChest()`, and `w.Container(at)` (chest; `nil` if absent).

```go
inv := p.Inventory()
price := item.Must("emerald", 10)
if !inv.Contains(price) {
	return errors.New("you need 10 emeralds")
}
inv.Remove(price)
left := inv.Add(item.Must("diamond", 64)) // Items that did not fit.
for _, s := range left {
	w.DropItem(p.Location().Pos, s, nil)
}
inv.SetItem(8, item.Must("compass", 1))
```

Other methods: `Item(slot)`, `Items()`, `Count(stack)`, `Room(stack)`, `First(stack)`, `FirstEmpty()`, `Swap(a, b)`, `Clear()`, and `OnChange(f)`.

Prevent item movement with `server.InventoryTransactionEvent` and item dropping with `server.PlayerDropItemEvent`.

## Saving Items

Players are saved together with the chunks they exchanged items with by playing: chests, dropped items, and blocks they used. After a crash, both sides are as old as each other. Items that a plugin moves itself, for example from `w.Container(pos)` to `p.Inventory()` or from one player to another, are noticed if both happen in the same tick. If a plugin takes an item now and gives it later, or keeps it in its own file or database, it has to take care of a crash itself.

```go
saved := p.HeldItem().Save(0) // *nbt.Compound, including all details.
back, _, err := item.Load(saved)
if err != nil {
	return err
}
p.Give(back)
```

## Crafting Recipes

```go
gem, stick := item.Any("diamond"), item.Any("stick")
err := s.AddRecipe(
	// Shaped: one column, from top to bottom.
	&item.Recipe{Station: item.CraftingTable, Width: 1, Input: []item.Ingredient{gem, gem, stick}, Output: []item.Stack{item.Must("diamond_sword", 1)}},
	// Shapeless: Width is zero.
	&item.Recipe{Station: item.CraftingTable, Input: []item.Ingredient{item.Tagged("minecraft:planks"), stick}, Output: []item.Stack{item.Must("chest", 1)}},
	// Furnace.
	&item.Recipe{Station: "furnace", Input: []item.Ingredient{item.Any("rotten_flesh")}, Output: []item.Stack{item.Must("leather", 1)}},
)
if err != nil {
	return err
}
s.RemoveRecipes(func(r *item.Recipe) bool {
	return len(r.Output) > 0 && r.Output[0].Name == "minecraft:tnt"
})
```

An empty slot in a shaped recipe is `item.Ingredient{}`.

Remove special vanilla recipes (repairing two tools, copying books and banners, crafting firework stars and rockets, and decorated pots) with `s.RemoveSpecialRecipes()`.

## Books and Maps

```go
p.Give(server.NewBook("Rules", "Staff", "Be nice.", "Page two"))
for i, page := range server.BookPages(p.HeldItem()) {
	p.Messagef("%d: %s", i+1, page)
}
m := w.NewMap(pos, 0) // Scale 0–4; saved with the world.
m.Draw(func(x, y int) color.RGBA { return color.RGBA{R: uint8(x * 2), G: uint8(y * 2), A: 255} }) // 128 by 128 pixels, for example an image.
p.Give(m.Item())
```
