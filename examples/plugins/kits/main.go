// Kits lets players choose a kit from a menu. It shows commands, chest menus, files, permissions, and a function for other plugins.
package main

import (
	"encoding/json"
	"fmt"
	"time"

	corelight "corelight/sdk/go"
)

// Kit is one entry of kits.json in the plugin's folder.
type Kit struct {
	Name  string
	Icon  string
	Items map[string]int
}

var defaults = []Kit{
	{"Miner", "iron_pickaxe", map[string]int{"iron_pickaxe": 1, "torch": 32, "bread": 8}},
	{"Fighter", "iron_sword", map[string]int{"iron_sword": 1, "shield": 1, "golden_apple": 2}},
}

const pause = 10 * time.Minute

var (
	kits []Kit
	last = map[string]time.Time{} // by the player's UUID, when they had one
)

func init() { corelight.Register(corelight.Plugin{Enable: enable, Disable: save}) }

func main() {}

func enable() error {
	if err := read(); err != nil {
		return err
	}
	if b, ok := corelight.Server.ReadFile("last.json"); ok {
		if err := json.Unmarshal(b, &last); err != nil {
			return fmt.Errorf("last.json: %w", err)
		}
	}
	command := corelight.Command{Name: "kits", Description: "Choose a kit", Usage: "/kits [reload]",
		Params: []corelight.ParamList{{Params: []corelight.Param{{Name: "reload", Options: []string{"reload"}, Optional: true}}}}}
	corelight.Server.AddCommand(command, func(sender corelight.Sender, args []string) error {
		if len(args) == 1 && args[0] == "reload" {
			if !sender.HasPermission("kits.reload") {
				return fmt.Errorf("you may not do that")
			}
			if err := read(); err != nil {
				return err
			}
			sender.Messagef("There are %d kits now", len(kits))
			return nil
		}
		if len(args) > 0 || sender.Player == 0 {
			return corelight.ErrUsage
		}
		return open(sender.Player)
	})
	// Another plugin can give a kit with Server.Call("kits", "give", ...). It runs where that plugin is, which may not be where the
	// player is.
	corelight.Server.Provide("give", func(from string, data []byte) []byte {
		var ask struct{ Player, Kit string }
		if err := json.Unmarshal(data, &ask); err != nil {
			return []byte("wrong question")
		}
		p, ok := corelight.Server.Player(ask.Player)
		for _, k := range kits {
			if ok && k.Name == ask.Kit {
				p.Run(func() { give(p, k) })
				return []byte("ok")
			}
		}
		return []byte("no such player or kit")
	})
	corelight.Server.Every(20*60*5, save)
	return nil
}

func read() error {
	b, ok := corelight.Server.ReadFile("kits.json")
	if !ok {
		kits = defaults
		b, _ = json.MarshalIndent(kits, "", "  ")
		return corelight.Server.WriteFile("kits.json", b)
	}
	var list []Kit
	if err := json.Unmarshal(b, &list); err != nil {
		return fmt.Errorf("kits.json: %w", err)
	}
	if len(list) > 27 {
		return fmt.Errorf("kits.json: there are %d kits, but the menu has 27 slots", len(list))
	}
	for _, k := range list {
		for name := range k.Items {
			if _, ok := corelight.Server.Item(name, 1); !ok {
				return fmt.Errorf("kits.json: %s has an unknown item %s", k.Name, name)
			}
		}
	}
	kits = list
	return nil
}

func save() {
	for id, at := range last {
		if time.Since(at) > pause {
			delete(last, id)
		}
	}
	b, _ := json.Marshal(last)
	if err := corelight.Server.WriteFile("last.json", b); err != nil {
		corelight.Server.Log(corelight.LogLevelError, "the times can't be saved: "+err.Error())
	}
}

func open(p corelight.Player) error {
	shown := kits // the list may change while the menu is open
	var menu corelight.Menu
	menu, err := corelight.Server.NewMenu("Kits", 27, func(c corelight.MenuClick) bool {
		if c.Slot < len(shown) {
			c.Player.CloseWindow()
			choose(c.Player, shown[c.Slot])
		}
		return false // nothing can be taken out
	}, func(corelight.Player) { menu.Delete() })
	if err != nil {
		return err
	}
	for i, k := range shown {
		icon, ok := corelight.Server.Item(k.Icon, 1)
		if !ok {
			icon, _ = corelight.Server.Item("chest", 1)
		}
		icon.CustomName = "§r§e" + k.Name
		menu.Set(i, icon)
	}
	p.OpenMenu(menu)
	return nil
}

func choose(p corelight.Player, k Kit) {
	if left := pause - time.Since(last[p.Uuid()]); left > 0 {
		p.Messagef("§cYou can have a kit again in %v", left.Round(time.Second))
		return
	}
	last[p.Uuid()] = time.Now()
	give(p, k)
}

func give(p corelight.Player, k Kit) {
	var items []corelight.Item
	for name, count := range k.Items {
		if i, ok := corelight.Server.Item(name, count); ok {
			items = append(items, i)
		}
	}
	p.Give(items) // what doesn't fit is dropped
	p.Messagef("§aYou have the kit %s", k.Name)
}
