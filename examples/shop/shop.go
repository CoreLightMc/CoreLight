// Package shop shows a menu that looks like a chest: players buy things there with emeralds.
package shop

import (
	"fmt"

	"corelight/item"
	"corelight/server"
)

type offer struct {
	Item  string `yaml:"item"`
	Count int    `yaml:"count"`
	Price int    `yaml:"price"`
}

type config struct {
	Title  string  `yaml:"title"`
	Offers []offer `yaml:"offers"`
}

const defaults = `title: "§2Shop"
# The prices are in emeralds.
offers:
  - {item: bread, count: 16, price: 1}
  - {item: iron_sword, count: 1, price: 5}
  - {item: golden_apple, count: 1, price: 8}
`

func init() {
	server.Register(server.Plugin{Name: "Shop", Version: "1.0.0", Enable: enable})
}

func enable(ctx *server.Context) error {
	var c config
	if err := ctx.Config("config.yml", defaults, &c); err != nil {
		return err
	}
	for _, o := range c.Offers {
		if _, err := item.Parse(o.Item, o.Count); err != nil { // better now than when somebody buys it
			return err
		}
	}
	ctx.AddCommand(server.Command{Name: "shop", Description: "Opens the shop", Run: func(by server.CommandSender, _ []string) error {
		p, ok := by.(*server.Player)
		if !ok {
			return fmt.Errorf("only players can do this")
		}
		p.OpenMenu(menu(c))
		return nil
	}})
	return nil
}

// menu makes a new menu for each player who opens the shop.
func menu(c config) *server.ChestMenu {
	m := server.NewChestMenu(c.Title, 27)
	for i, o := range c.Offers {
		if i >= 27 {
			break
		}
		goods, _ := item.Parse(o.Item, o.Count)
		sign := goods.WithLore(fmt.Sprintf("§r§7Price: §a%d emeralds", o.Price))
		m.Button(i, sign, func(k *server.Click) {
			p, price := k.Player, item.Must("emerald", o.Price)
			if !p.Inventory().Contains(price) {
				p.SendMessage("§cYou don't have enough emeralds")
				p.PlaySound("note.bass", 1, 1)
				return
			}
			p.Inventory().Remove(price)
			p.Give(goods)
			p.PlaySound("random.orb", 1, 1)
		})
	}
	return m
}
