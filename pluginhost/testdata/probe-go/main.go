// A plugin for tests. probe-rust does the same in Rust, and both must have the same results.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	corelight "corelight/sdk/go"
)

const own = "probe-go"

func init() {
	corelight.Register(corelight.Plugin{Load: load, Enable: enable, Disable: func() { corelight.Log("disabled") }})
}

func main() {}

var png []byte

func load() error {
	icon, _ := corelight.Server.ReadFile("icon.png")
	if err := corelight.Server.RegisterItem(corelight.CustomItem{Name: own + ":gem", Title: "Gem", Texture: corelight.Texture{Name: own + "_gem", Image: icon}, Max: 16}); err != nil {
		return err
	}
	if err := corelight.Server.RegisterItem(corelight.CustomItem{Name: "no prefix"}); err == nil {
		return errors.New("a wrong item was taken")
	}
	return corelight.Server.RegisterBlock(corelight.CustomBlock{Name: own + ":ore", Title: "Ore", Texture: corelight.Texture{Name: own + "_ore", Image: icon}, Hardness: 3,
		Tool: corelight.ToolKindPickaxe, Drops: []corelight.CustomDrop{{Item: own + ":gem", Min: 2, Max: 2}}})
}

var runs int

func enable() error {
	corelight.Server.Provide("echo", func(from string, data []byte) []byte {
		if string(data) == "back" {
			b, err := corelight.Server.Call(from, "echo", []byte("again"))
			return fmt.Appendf(nil, "%s %v", b, err)
		}
		return []byte(from + " says " + string(data))
	})
	corelight.OnPlayerChat(func(e *corelight.PlayerChatEvent) {
		switch {
		case !strings.HasPrefix(e.Message, own):
		case strings.HasSuffix(e.Message, "cancel"):
			e.Cancel()
		default:
			e.Message += "!"
			e.Format = "<{name}> {message}"
		}
	})
	corelight.OnBlockBreak(func(e *corelight.BlockBreakEvent) {
		if e.Block.Name() == own+":ore" {
			e.Xp = 7
			e.Drops = append(e.Drops, item("minecraft:apple", 3))
		}
	}, corelight.At(corelight.PriorityHigh))
	corelight.Server.AddCommand(corelight.Command{Name: own, Params: []corelight.ParamList{{Params: []corelight.Param{{Name: "what", Kind: corelight.ParamKindText}}}}},
		func(s corelight.Sender, args []string) error {
			f := probes[args[0]]
			if f == nil {
				return corelight.ErrUsage
			}
			return f(s.Player)
		})
	return nil
}

func item(name string, count int) corelight.Item {
	i, ok := corelight.Server.Item(name, count)
	if !ok {
		panic("no item " + name)
	}
	return i
}

func block(text string) corelight.Block {
	b, ok := corelight.Server.Block(text)
	if !ok {
		panic("no block " + text)
	}
	return b
}

func text(err error) string {
	if err == nil {
		return "fine"
	}
	return err.Error()
}

var probes = map[string]func(p corelight.Player) error{
	"item": func(p corelight.Player) error {
		i := item("diamond_sword", 1)
		sharp, _ := corelight.Server.Enchantment("sharpness")
		i.CustomName, i.Lore, i.Damage, i.Unbreakable = "Blade", []string{"one", "two"}, 5, true
		i.Enchantments = append(i.Enchantments, corelight.Enchantment{Id: sharp, Level: 3})
		i = i.WithTag("owner", p.Name())
		inv := p.Inventory()
		inv.Set(3, i)
		got := inv.Get(3)
		owner, _ := got.TagValue("owner")
		p.Messagef("%s %d %s %s %d %v %v %s %d", got.Name, got.Count, got.CustomName, strings.Join(got.Lore, "+"), got.Damage, got.Unbreakable, got.Enchantments[0].Level, owner, len(got.Data))
		info := corelight.Server.ItemInfo(got)
		p.Messagef("%s %d %v %d", info.Title, info.Durability, info.AttackDamage, info.Tool)
		rest := inv.Add([]corelight.Item{item(own+":gem", 20)})
		p.Messagef("%d %d %d", len(rest), inv.Count(item(own+":gem", 1)), inv.Size())
		_, ok := corelight.Server.Item("no_such_thing", 1)
		p.Messagef("%v %v", ok, inv.Get(30).Empty())
		return nil
	},
	"block": func(p corelight.Player) error {
		b := block("oak_log[pillar_axis=x]")
		axis, _ := b.Property("pillar_axis")
		up, ok := b.With("pillar_axis", "y")
		_, no := b.With("pillar_axis", "q")
		p.Messagef("%s %s %s %v %v %v", b.State(), axis, up.State(), ok, no, b.Is(up))
		w, at := p.World(), p.Location().Pos.Block().Add(1, 0, 0)
		w.SetBlock(at, b)
		w.SetBlocks([]corelight.BlockChange{{Pos: at.Add(0, 1, 0), Block: block(own + ":ore")}})
		p.Messagef("%s %s %v", w.Block(at).State(), w.Block(at.Add(0, 1, 0)).Name(), w.Block(at.Add(0, 1, 0)).Hardness())
		hit, ok := w.Ray(at.Middle().Add(corelight.Vec3{Y: 5}), at.Middle())
		p.Messagef("%v %v %d", ok, hit.Pos == at.Add(0, 1, 0), hit.Face)
		return nil
	},
	"far": func(p corelight.Player) error {
		p.World().SetBlock(corelight.BlockPos{X: 1 << 20}, block("stone"))
		return nil
	},
	"tasks": func(p corelight.Player) error {
		n := 0
		var t corelight.Task
		t = p.Every(1, func() {
			if n++; n == 3 {
				t.Cancel()
				p.Messagef("ticked %d", n)
			}
		})
		p.Later(8, func() { p.Messagef("still %d", n) })
		return nil
	},
	"files": func(p corelight.Player) error {
		s := corelight.Server
		_, before := s.ReadFile("data/a.txt")
		err := s.WriteFile("data/a.txt", []byte("hello"))
		b, ok := s.ReadFile("data/a.txt")
		list, _ := s.ListFiles("data")
		p.Messagef("%v %s %s %v %s", before, text(err), b, ok, strings.Join(list, ","))
		p.Message(text(s.WriteFile("../other/a.txt", nil)))
		err = s.DeleteFile("data/a.txt")
		_, ok = s.ReadFile("data/a.txt")
		list, _ = s.ListFiles("data")
		p.Messagef("%s %v %d", text(err), ok, len(list))
		return nil
	},
	"form": func(p corelight.Player) error {
		p.SendForm("Form", []corelight.FormField{corelight.LabelField("label"), corelight.InputField("name", "hint", ""), corelight.ToggleField("on", false),
			corelight.SliderField("size", 0, 10, 1, 5), corelight.DropdownField("color", []string{"red", "blue"}, 0)}, func(p corelight.Player, a *corelight.FormAnswers) {
			if a == nil {
				p.Message("closed")
				return
			}
			p.Messagef("%d %s %v %v %d", len(a.Fields), a.Fields[1].Text, a.Fields[2].On, a.Fields[3].Number, a.Fields[4].Option)
		})
		return nil
	},
	"buttons": func(p corelight.Player) error {
		p.SendMenu("Menu", "text", []corelight.FormButton{{Text: "a"}, {Text: "b", Image: "textures/items/apple"}}, func(p corelight.Player, n int) { p.Messagef("button %d", n) })
		return nil
	},
	"chest": func(p corelight.Player) error {
		m, err := corelight.Server.NewMenu("Chest", 27, func(c corelight.MenuClick) bool { return false }, func(p corelight.Player) { p.Message("chest closed") })
		if err != nil {
			return err
		}
		m.Set(4, item("apple", 2))
		p.Messagef("%v %d %d", p.OpenMenu(m), m.Get(4).Count, len(m.Viewers()))
		p.CloseWindow()
		_, err = corelight.Server.NewMenu("Chest", 28, nil, nil)
		p.Message(text(err))
		return nil
	},
	"entities": func(p corelight.Player) error {
		w, at := p.World(), p.Location()
		e, _ := w.DropItem(at.Pos, item("apple", 2))
		i, _ := e.Item()
		p.Messagef("%s %d %v", e.Kind(), i.Count, e.Removed())
		n := w.SpawnNpc(at, "Bob", func(p corelight.Player) {})
		n.SetEquipment(item("stone", 1), corelight.Item{}, nil)
		n.LookAt(at.Pos)
		m, ok := w.SpawnMob("pig", at)
		p.Messagef("%s %v %v %v", n.NameTag(), ok, m.Health(), m.Damage(3, corelight.DamageCauseFire))
		_, owned := n.Owner()
		p.Messagef("%v %v", m.Health(), owned)
		for _, e := range []corelight.Entity{e, n, m} {
			e.Remove()
		}
		_, ok = w.Entity(n.Id())
		p.Messagef("%v %v", ok, m.Removed())
		return nil
	},
	"player": func(p corelight.Player) error {
		p.SetHealth(11.5)
		p.SetLevel(4)
		speed, _ := corelight.Server.Effect("speed")
		p.AddEffect(corelight.Effect{Kind: speed, Ticks: 200, Amplifier: 1})
		p.SetGameMode(corelight.GameModeCreative)
		p.Title("t", "s", 1, 2, 3)
		p.Sidebar("side", []string{"a", "b"})
		p.BossBar("bar", 0.5, corelight.BarColorRed)
		p.HideHud([]corelight.Hud{corelight.HudHealth})
		p.LockInput([]corelight.InputLock{corelight.InputLockJumping})
		e := p.Effects()[0]
		p.Messagef("%v %d %d %d %d %v %v", p.Health(), p.Level(), e.Amplifier, e.Ticks, p.GameMode(), p.HasPermission("probe.everyone"), p.HasPermission("probe.nobody"))
		found, ok := corelight.Server.Player(strings.ToUpper(p.Name()))
		_, none := corelight.Server.Player("nobody")
		p.Messagef("%v %v %v %v", ok, found == p, none, p.Online())
		return nil
	},
	"events": func(p corelight.Player) error {
		p.Chat(own + " hey")
		p.Chat(own + " cancel")
		return nil
	},
	"call": func(p corelight.Player) error {
		other := "probe-rust"
		b, err := corelight.Server.Call(other, "echo", []byte("hi"))
		p.Messagef("%s %s", b, text(err))
		b, err = corelight.Server.Call(other, "echo", []byte("back"))
		p.Messagef("%s %s", b, text(err))
		_, err = corelight.Server.Call(other, "nothing", nil)
		p.Message(strings.ReplaceAll(text(err), other, "other"))
		return nil
	},
	"fail": func(p corelight.Player) error { return errors.New("a mistake") },
	"wrong": func(p corelight.Player) error { // the inventory may not be used in the next task
		inv := p.Inventory()
		p.Later(1, func() { p.Messagef("not %d", inv.Size()) })
		return nil
	},
	"panic": func(p corelight.Player) error { panic("on purpose") },
	"loop": func(p corelight.Player) error {
		for {
			runs++
		}
	},
	"exit": func(p corelight.Player) error { os.Exit(3); return nil },
	"runs": func(p corelight.Player) error {
		runs++
		p.Messagef("run %d", runs)
		return nil
	},
}
