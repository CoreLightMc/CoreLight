# 8. Chest menus

[Guide index](GUIDE.md)

A menu displayed as a chest. Complete example: [examples/shop](../examples/shop/shop.go).

```go
m := server.NewChestMenu("§2Shop", 27)
m.Button(13, item.Must("diamond", 1).WithCustomName("§bDiamond").WithLore("§75 emeralds"), func(c *server.Click) {
	price := item.Must("emerald", 5)
	if !c.Player.Inventory().Contains(price) {
		c.Player.SendMessage("§cNot enough emeralds")
		return
	}
	c.Player.Inventory().Remove(price)
	c.Player.Give(item.Must("diamond", 1))
})
p.OpenMenu(m)
```

- Sizes: `27` (chest), `54` (large chest), `9` (3 by 3) or `5` (hopper). Slot numbering starts at 0.
- **Players cannot take or place anything** unless explicitly allowed. Button items stay in their slots.
- To change pages, call `m.Reset()` and then `Button` again; no need to close the window.
- `m.SetItem(slot, stack)` places an item without a button (e.g. decorative glass).
- Close with `p.CloseWindow()`.
- Create a new menu for every player. A shared menu is possible only among players in **one world**; otherwise `OpenMenu` returns `false`.

## A menu that accepts items

```go
m := server.NewChestMenu("Trash", 27)
m.OnClick = func(c *server.Click) { // Slots without a button.
	if !c.New.Empty() { // Placing, not taking.
		c.Allow()
	}
}
m.OnClose = func(p *server.Player) {
	for _, s := range m.Items() {
		if !s.Empty() {
			p.Messagef("§7Thrown away: %d x %s", s.Count, s.Name)
		}
	}
}
p.OpenMenu(m)
```

Items left in the menu are not automatically returned when it closes; return them using `p.Give(…)` or save them in `OnClose`.
