package server

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"apex/effect"
	"apex/item"
	"apex/world"
)

// registerCommands adds the commands of the server itself. The permissions have PocketMine's names.
func (s *Server) registerCommands() {
	for _, n := range []string{"help", "me", "tell", "version", "plugins", "list"} {
		s.AddPermission("pocketmine.command."+n, ForEveryone)
	}
	target := Param{Name: "player", Type: Target}
	add := func(name, params, description string, forms [][]Param, run func(CommandSender, []string) error, aliases ...string) {
		s.addCommand(Command{Name: name, Aliases: aliases, Description: description, Usage: strings.TrimSpace("/" + name + " " + params),
			Permission: "pocketmine.command." + name, Params: forms, Run: run})
	}
	online := func(args []string) (*Player, error) {
		if len(args) == 0 {
			return nil, ErrUsage
		}
		if p := s.FindPlayer(args[0]); p != nil {
			return p, nil
		}
		return nil, ErrNoPlayer
	}
	// self returns the named player, or the sender if there's no name.
	self := func(by CommandSender, args []string) (*Player, error) {
		if len(args) > 0 {
			return online(args)
		}
		if p, ok := by.(*Player); ok {
			return p, nil
		}
		return nil, ErrUsage
	}

	add("help", "[page|command]", "Shows the commands", nil, func(by CommandSender, args []string) error {
		if len(args) == 1 {
			if c := s.commands.byName[strings.ToLower(args[0])]; c != nil && c.allowed(by) {
				by.SendMessage("§6/" + c.Name + "§f: " + c.Description + "\n§6Usage:§f " + c.Usage)
				return nil
			}
		}
		page := 1
		if len(args) == 1 {
			if n, err := strconv.Atoi(args[0]); err == nil {
				page = n
			}
		}
		cmds := slices.DeleteFunc(s.Commands(), func(c *Command) bool { return !c.allowed(by) })
		const size = 8
		pages := max(1, (len(cmds)+size-1)/size)
		page = max(1, min(pages, page))
		lines := []string{fmt.Sprintf("§2--- Help, page %d of %d (/help <page>) ---", page, pages)}
		for _, c := range cmds[(page-1)*size : min(len(cmds), page*size)] {
			lines = append(lines, "§2/"+c.Name+"§f: "+c.Description)
		}
		by.SendMessage(strings.Join(lines, "\n"))
		return nil
	}, "?")
	add("version", "", "Shows the version of the server", [][]Param{{}}, func(by CommandSender, _ []string) error {
		by.SendMessage(fmt.Sprintf("This server runs %s %s (%s)", Name, Version, runtime.Version()))
		return nil
	}, "ver", "about")
	add("plugins", "", "Shows the plugins", [][]Param{{}}, func(by CommandSender, _ []string) error {
		var names []string
		for _, p := range s.Plugins() {
			names = append(names, "§a"+p.Name+" v"+p.Version+"§f")
		}
		by.SendMessage(fmt.Sprintf("Plugins (%d): %s", len(names), strings.Join(names, ", ")))
		return nil
	}, "pl")
	add("list", "", "Shows who is online", [][]Param{{}}, func(by CommandSender, _ []string) error {
		var names []string
		for _, p := range s.online {
			names = append(names, p.Name())
		}
		by.SendMessage(fmt.Sprintf("Players online (%d/%d): %s", len(names), s.Conf.MaxPlayers, strings.Join(names, ", ")))
		return nil
	})
	add("me", "<action>", "Says what you do", nil, func(by CommandSender, args []string) error {
		if len(args) == 0 {
			return ErrUsage
		}
		s.Broadcast("* " + by.Name() + " " + Clean(strings.Join(args, " ")))
		return nil
	})
	add("tell", "<player> <message>", "Writes to one player", [][]Param{{target, {Name: "message", Type: Text}}}, func(by CommandSender, args []string) error {
		p, err := online(args)
		if err != nil || len(args) < 2 {
			return errors.Join(err, usageIf(err == nil))
		}
		m := Clean(strings.Join(args[1:], " "))
		by.SendMessage("§7[me -> " + p.Name() + "] " + m)
		p.SendMessage("§7[" + by.Name() + " -> me] " + m)
		return nil
	}, "w", "msg")
	add("say", "<message>", "Writes to everyone", nil, func(by CommandSender, args []string) error {
		if len(args) == 0 {
			return ErrUsage
		}
		s.Broadcast("§d[" + by.Name() + "] " + strings.Join(args, " "))
		return nil
	})
	add("op", "<player>", "Makes someone an operator", [][]Param{{target}}, func(by CommandSender, args []string) error {
		if len(args) != 1 {
			return ErrUsage
		}
		by.SendMessage(args[0] + " is an operator now")
		return s.SetOp(args[0], true)
	})
	add("deop", "<player>", "Takes the operator rank from someone", [][]Param{{target}}, func(by CommandSender, args []string) error {
		if len(args) != 1 {
			return ErrUsage
		}
		by.SendMessage(args[0] + " isn't an operator any more")
		return s.SetOp(args[0], false)
	})
	add("kick", "<player> [reason]", "Throws a player out", [][]Param{{target, {Name: "reason", Type: Text, Optional: true}}}, func(by CommandSender, args []string) error {
		p, err := online(args)
		if err != nil {
			return err
		}
		r := strings.Join(args[1:], " ")
		if !p.Kick("Kicked by the staff" + reasonText(r)) {
			return errors.New("a plugin prevented it")
		}
		s.Broadcast("§e" + p.Name() + " was kicked" + reasonText(r))
		return nil
	})
	add("ban", "<player> [reason]", "Bans a player", [][]Param{{target, {Name: "reason", Type: Text, Optional: true}}}, func(by CommandSender, args []string) error {
		if len(args) == 0 {
			return ErrUsage
		}
		name, r := args[0], strings.Join(args[1:], " ")
		if p := s.Player(name); p != nil {
			name = p.Name()
			p.Disconnect("You are banned" + reasonText(r))
		}
		s.lists.bans = slices.DeleteFunc(s.lists.bans, func(b Ban) bool { return strings.EqualFold(b.Name, name) })
		s.lists.bans = append(s.lists.bans, Ban{Name: name, Reason: r, By: by.Name(), Date: time.Now()})
		by.SendMessage(name + " is banned")
		return s.lists.save()
	})
	add("pardon", "<player>", "Lifts a ban", nil, func(by CommandSender, args []string) error {
		if len(args) != 1 {
			return ErrUsage
		}
		n := len(s.lists.bans)
		s.lists.bans = slices.DeleteFunc(s.lists.bans, func(b Ban) bool { return strings.EqualFold(b.Name, args[0]) })
		if n == len(s.lists.bans) {
			return errors.New("that player isn't banned")
		}
		by.SendMessage(args[0] + " isn't banned any more")
		return s.lists.save()
	}, "unban")
	add("banlist", "", "Shows the banned players", [][]Param{{}}, func(by CommandSender, _ []string) error {
		var names []string
		for _, b := range s.lists.bans {
			names = append(names, b.Name)
		}
		by.SendMessage(fmt.Sprintf("Banned players (%d): %s", len(names), strings.Join(names, ", ")))
		return nil
	})
	add("whitelist", "<on|off|add|remove|list> [player]", "Controls who may join",
		[][]Param{{{Name: "action", Options: []string{"on", "off", "list"}}}, {{Name: "change", Options: []string{"add", "remove"}}, target}},
		func(by CommandSender, args []string) error {
			if len(args) == 0 {
				return ErrUsage
			}
			switch a := strings.ToLower(args[0]); {
			case a == "on" || a == "off":
				s.Conf.Whitelist = a == "on"
				by.SendMessage("The white list is " + a + " until the server restarts (see server.properties)")
			case a == "list":
				by.SendMessage(fmt.Sprintf("White list (%d): %s", len(s.lists.white), strings.Join(s.lists.white, ", ")))
			case (a == "add" || a == "remove") && len(args) == 2:
				s.lists.white = toggleName(s.lists.white, args[1], a == "add")
				by.SendMessage("The white list has " + strconv.Itoa(len(s.lists.white)) + " players now")
				return s.lists.save()
			default:
				return ErrUsage
			}
			return nil
		})
	add("stop", "", "Stops the server", [][]Param{{}}, func(by CommandSender, _ []string) error {
		s.stopping = true
		return nil
	})
	add("save-all", "", "Saves worlds and players", [][]Param{{}}, func(by CommandSender, _ []string) error {
		s.SaveAll()
		by.SendMessage("Saved")
		return nil
	})
	add("status", "", "Shows how the server does", [][]Param{{}}, func(by CommandSender, _ []string) error {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		tps, load := s.TPS()
		chunks := 0
		for _, w := range s.worlds {
			chunks += len(w.chunks)
		}
		by.SendMessage(fmt.Sprintf("§6Uptime:§f %s\n§6TPS:§f %.1f (%.1f%% busy)\n§6Memory:§f %d MB\n§6Players:§f %d\n§6Worlds:§f %d with %d chunks",
			time.Since(s.started).Round(time.Second), tps, load*100, m.Sys>>20, len(s.online), len(s.worlds), chunks))
		return nil
	}, "tps")
	modes := []string{"survival", "creative", "adventure", "spectator"}
	add("gamemode", "<mode> [player]", "Changes the game mode", [][]Param{{{Name: "mode", Options: modes}, {Name: "player", Type: Target, Optional: true}}},
		func(by CommandSender, args []string) error {
			if len(args) == 0 {
				return ErrUsage
			}
			m, ok := ParseGameMode(args[0])
			if !ok {
				return fmt.Errorf("there is no game mode %q", args[0])
			}
			p, err := self(by, args[1:])
			if err != nil {
				return err
			}
			if !p.SetGameMode(m) {
				return errors.New("a plugin prevented it")
			}
			by.SendMessage(p.Name() + " is in " + strings.ToLower(m.String()) + " mode now")
			return nil
		}, "gm")
	add("give", "<player> <item> [count]", "Gives an item to a player", [][]Param{{{Name: "player", Type: Target}, {Name: "item", Type: Word}, {Name: "count", Type: Integer, Optional: true}}},
		func(by CommandSender, args []string) error {
			if len(args) < 2 || len(args) > 3 {
				return ErrUsage
			}
			p, err := online(args)
			if err != nil {
				return err
			}
			s, err := item.Parse(args[1], 1)
			if err != nil {
				return err
			}
			s.Count = s.MaxCount()
			if len(args) == 3 {
				if s.Count, err = strconv.Atoi(args[2]); err != nil || s.Count < 1 || s.Count > 32767 {
					return errors.New("the count must be from 1 to 32767")
				}
			}
			n := s.Count
			for _, s := range p.inv.Add(s) {
				n -= s.Count
			}
			if n == 0 {
				return errors.New("the inventory of " + p.Name() + " is full")
			}
			by.SendMessage(fmt.Sprintf("Gave %d x %s to %s", n, s.Name, p.Name()))
			return nil
		})
	add("clear", "[player] [item] [count]", "Takes items away", [][]Param{{{Name: "player", Type: Target, Optional: true}, {Name: "item", Type: Word, Optional: true},
		{Name: "count", Type: Integer, Optional: true}}},
		func(by CommandSender, args []string) error {
			if len(args) > 3 {
				return ErrUsage
			}
			p, err := self(by, args)
			if err != nil {
				return err
			}
			left := math.MaxInt
			var want item.Stack
			if len(args) > 1 {
				if want, err = item.Parse(args[1], 1); err != nil {
					return err
				}
			}
			if len(args) > 2 {
				if left, err = strconv.Atoi(args[2]); err != nil || left < 1 {
					return errors.New("the count must be a number above 0")
				}
			}
			n := 0
			for _, inv := range []*Inventory{p.inv, p.cursor, p.armor, p.offHand, p.grid} {
				for i, s := range inv.Items() {
					if s.Empty() || want.Name != "" && !matches(s, want) || left == 0 {
						continue
					}
					take := min(s.Count, left)
					inv.SetItem(i, s.WithCount(s.Count-take))
					n, left = n+take, left-take
				}
			}
			by.SendMessage(fmt.Sprintf("Took %d items from %s", n, p.Name()))
			return nil
		})
	add("tp", "[player] <player | x y z>", "Teleports", [][]Param{{{Name: "to", Type: Target}}, {{Name: "position", Type: Position}},
		{{Name: "who", Type: Target}, {Name: "to", Type: Target}}, {{Name: "who", Type: Target}, {Name: "position", Type: Position}}},
		func(by CommandSender, args []string) error {
			who := by
			if len(args) == 2 || len(args) == 4 {
				p, err := online(args)
				if err != nil {
					return err
				}
				who, args = p, args[1:]
			}
			p, ok := who.(*Player)
			if !ok {
				return ErrUsage
			}
			to := p.loc
			switch len(args) {
			case 1:
				o, err := online(args)
				if err != nil {
					return err
				}
				to = o.loc
			case 3:
				var err error
				if to.Pos, err = parsePosition(args, p.loc.Pos); err != nil {
					return err
				}
			default:
				return ErrUsage
			}
			if !p.Teleport(to) {
				return errors.New("a plugin prevented it")
			}
			by.SendMessage(fmt.Sprintf("Teleported %s to %.1f %.1f %.1f", p.Name(), to.Pos.X, to.Pos.Y, to.Pos.Z))
			return nil
		}, "teleport")
	add("world", "<list | tp <world> | load <world> | unload <world> | create <world> [flat|void]>", "Controls the worlds",
		[][]Param{{{Name: "list", Options: []string{"list"}}}, {{Name: "action", Options: []string{"tp", "load", "unload"}}, {Name: "world", Type: Word}},
			{{Name: "create", Options: []string{"create"}}, {Name: "world", Type: Word}, {Name: "type", Options: []string{"flat", "void"}, Optional: true}}},
		func(by CommandSender, args []string) error {
			if len(args) == 0 || args[0] == "list" {
				var names []string
				for _, w := range s.Worlds() {
					names = append(names, fmt.Sprintf("%s (%d players)", w.Name(), len(w.Players())))
				}
				by.SendMessage("Worlds: " + strings.Join(names, ", "))
				return nil
			}
			if len(args) < 2 {
				return ErrUsage
			}
			name := args[1]
			switch args[0] {
			case "tp":
				p, ok := by.(*Player)
				if !ok {
					return errors.New("only players can do that")
				}
				w, err := s.LoadWorld(name)
				if err != nil {
					return fmt.Errorf("world %s couldn't be loaded", name)
				}
				p.Teleport(w.SafeSpawn())
			case "load":
				if _, err := s.LoadWorld(name); err != nil {
					return err
				}
				by.SendMessage("World " + name + " is loaded")
			case "unload":
				w := s.World(name)
				if w == nil {
					return errors.New("that world isn't loaded")
				}
				if err := s.UnloadWorld(w); err != nil {
					return err
				}
				by.SendMessage("World " + name + " is unloaded")
			case "create":
				kind := "flat"
				if len(args) > 2 {
					kind = args[2]
				}
				if _, err := s.CreateWorld(name, kind, "", time.Now().UnixNano()); err != nil {
					return err
				}
				by.SendMessage("World " + name + " is ready")
			default:
				return ErrUsage
			}
			return nil
		}, "mw")
	add("setworldspawn", "[x y z]", "Sets where players appear", [][]Param{{{Name: "position", Type: Position, Optional: true}}}, func(by CommandSender, args []string) error {
		p, ok := by.(*Player)
		if !ok {
			return errors.New("only players can do that")
		}
		to := p.loc.Pos
		if len(args) > 0 {
			var err error
			if to, err = parsePosition(args, to); err != nil {
				return err
			}
		}
		b := blockAt(to)
		p.loc.World.SetSpawn(b)
		by.SendMessage(fmt.Sprintf("Players appear at %d %d %d now", b.X, b.Y, b.Z))
		return nil
	})
	add("time", "<set <day|noon|night|midnight|number> | add <number> | stop | start | query>", "Changes the time",
		[][]Param{{{Name: "set", Options: []string{"set"}}, {Name: "time", Options: []string{"day", "noon", "night", "midnight"}}},
			{{Name: "change", Options: []string{"set", "add"}}, {Name: "ticks", Type: Integer}}, {{Name: "action", Options: []string{"start", "stop", "query"}}}},
		func(by CommandSender, args []string) error {
			worlds := s.Worlds()
			if p, ok := by.(*Player); ok {
				worlds = []*World{p.loc.World}
			}
			if len(args) == 0 {
				return ErrUsage
			}
			for _, w := range worlds {
				switch args[0] {
				case "stop", "start":
					w.TimeStopped = args[0] == "stop"
				case "query":
				case "set", "add":
					if len(args) != 2 {
						return ErrUsage
					}
					t, ok := map[string]int64{"day": 1000, "noon": 6000, "night": 13000, "midnight": 18000}[args[1]]
					if !ok {
						var err error
						if t, err = strconv.ParseInt(args[1], 10, 32); err != nil {
							return ErrUsage
						}
					}
					if args[0] == "add" {
						t += w.time
					}
					w.SetTime(t)
				default:
					return ErrUsage
				}
				by.SendMessage(fmt.Sprintf("Time in %s: %d", w.Name(), w.time))
			}
			return nil
		})
	add("difficulty", "<0-3>", "Changes the difficulty", [][]Param{{{Name: "difficulty", Type: Integer}}}, func(by CommandSender, args []string) error {
		if len(args) != 1 {
			return ErrUsage
		}
		d, err := strconv.Atoi(args[0])
		if err != nil || d < 0 || d > 3 {
			return ErrUsage
		}
		for _, w := range s.worlds {
			w.SetDifficulty(d)
		}
		by.SendMessage(fmt.Sprintf("The difficulty is %d now", d))
		return nil
	})
	add("title", "<player> <title> [subtitle]", "Shows a big text to a player", [][]Param{{target, {Name: "title", Type: Word}, {Name: "subtitle", Type: Text, Optional: true}}},
		func(by CommandSender, args []string) error {
			p, err := online(args)
			if err != nil || len(args) < 2 {
				return errors.Join(err, usageIf(err == nil))
			}
			p.SendTitle(args[1], strings.Join(args[2:], " "), 0, 0, 0)
			return nil
		})
	s.registerLifeCommands(add, online, self)
	add("transferserver", "<address> [port]", "Sends you to another server", [][]Param{{{Name: "address", Type: Word}, {Name: "port", Type: Integer, Optional: true}}},
		func(by CommandSender, args []string) error {
			p, ok := by.(*Player)
			if !ok || len(args) == 0 {
				return ErrUsage
			}
			port := 19132
			if len(args) > 1 {
				var err error
				if port, err = strconv.Atoi(args[1]); err != nil {
					return ErrUsage
				}
			}
			p.Transfer(args[0], port)
			return nil
		})
}

// registerLifeCommands adds the commands for health, effects, experience and enchantments.
func (s *Server) registerLifeCommands(add func(name, params, description string, forms [][]Param, run func(CommandSender, []string) error, aliases ...string),
	online func([]string) (*Player, error), self func(CommandSender, []string) (*Player, error)) {
	target := Param{Name: "player", Type: Target}
	count := func(s string, lo, hi int) (int, error) {
		n, err := strconv.Atoi(s)
		if err != nil || n < lo || n > hi {
			return 0, fmt.Errorf("%q isn't a number from %d to %d", s, lo, hi)
		}
		return n, nil
	}
	add("kill", "[player]", "Kills a player", [][]Param{{{Name: "player", Type: Target, Optional: true}}}, func(by CommandSender, args []string) error {
		p, err := self(by, args)
		if err != nil {
			return err
		}
		if !p.Kill() {
			return errors.New(p.Name() + " can't be killed now")
		}
		by.SendMessage("Killed " + p.Name())
		return nil
	}, "suicide")
	add("effect", "<player> <effect|clear> [seconds] [amplifier] [hideParticles]", "Gives or ends effects", [][]Param{
		{target, {Name: "effect", Options: effect.Names()}, {Name: "seconds", Type: Integer, Optional: true}, {Name: "amplifier", Type: Integer, Optional: true},
			{Name: "hideParticles", Options: []string{"true", "false"}, Optional: true}}, {target, {Name: "clear", Options: []string{"clear"}}}},
		func(by CommandSender, args []string) error {
			if len(args) < 2 || len(args) > 5 {
				return ErrUsage
			}
			p, err := online(args)
			if err != nil {
				return err
			}
			if strings.EqualFold(args[1], "clear") {
				p.ClearEffects()
				by.SendMessage(p.Name() + " has no effects any more")
				return nil
			}
			t, ok := effect.Parse(args[1])
			if !ok {
				return fmt.Errorf("there is no effect %q", args[1])
			}
			e := effect.Effect{Type: t, Duration: 30 * TicksPerSecond}
			if len(args) > 2 {
				if strings.HasPrefix(strings.ToLower(args[2]), "inf") {
					e.Duration = effect.Forever
				} else if e.Duration, err = count(args[2], 0, 1000000); err != nil {
					return err
				} else {
					e.Duration *= TicksPerSecond
				}
			}
			if len(args) > 3 {
				if e.Amplifier, err = count(args[3], 0, 255); err != nil {
					return err
				}
			}
			e.Hidden = len(args) > 4 && strings.EqualFold(args[4], "true")
			if e.Duration == 0 {
				if !p.RemoveEffect(t) {
					return errors.New(p.Name() + " doesn't have that effect")
				}
				by.SendMessage(fmt.Sprintf("Ended %s of %s", t, p.Name()))
				return nil
			}
			if !p.AddEffect(e) {
				return errors.New(p.Name() + " has a stronger effect of that kind, or a plugin prevented it")
			}
			by.SendMessage(fmt.Sprintf("Gave %s %d to %s", t, e.Level(), p.Name()))
			return nil
		})
	add("xp", "<amount[L]> [player]", "Gives or takes experience", [][]Param{{{Name: "amount", Type: Word}, {Name: "player", Type: Target, Optional: true}}},
		func(by CommandSender, args []string) error {
			if len(args) < 1 || len(args) > 2 {
				return ErrUsage
			}
			p, err := self(by, args[1:])
			if err != nil {
				return err
			}
			amount, levels := strings.CutSuffix(strings.ToLower(args[0]), "l")
			n, err := count(amount, -1000000, 1000000)
			if err != nil {
				return err
			}
			if levels {
				if !p.SetLevel(p.level + n) {
					return errors.New("a plugin prevented it")
				}
			} else if !p.AddXP(n) {
				return errors.New("a plugin prevented it")
			}
			by.SendMessage(fmt.Sprintf("%s has level %d now", p.Name(), p.level))
			return nil
		}, "experience")
	names := item.EnchantmentNames()
	slices.Sort(names)
	add("enchant", "<player> <enchantment> [level]", "Enchants what a player holds",
		[][]Param{{target, {Name: "enchantment", Options: names}, {Name: "level", Type: Integer, Optional: true}}}, func(by CommandSender, args []string) error {
			if len(args) < 2 || len(args) > 3 {
				return ErrUsage
			}
			p, err := online(args)
			if err != nil {
				return err
			}
			id, most, ok := item.ParseEnchantment(args[1])
			if !ok {
				return fmt.Errorf("there is no enchantment %q", args[1])
			}
			level := 1
			if len(args) > 2 {
				if level, err = count(args[2], 1, most); err != nil {
					return err
				}
			}
			held := p.HeldItem()
			if held.Empty() {
				return errors.New(p.Name() + " holds nothing")
			}
			p.SetHeldItem(held.WithEnchantment(id, level))
			by.SendMessage("Enchanted the item of " + p.Name())
			return nil
		})
}

func usageIf(b bool) error {
	if b {
		return ErrUsage
	}
	return nil
}

// parsePosition reads "x y z", where ~ stands for the sender's own position.
func parsePosition(args []string, from Vec3) (Vec3, error) {
	if len(args) != 3 {
		return from, ErrUsage
	}
	out := [3]float64{from.X, from.Y, from.Z}
	for i, a := range args {
		rel, tilde := strings.CutPrefix(a, "~")
		v := 0.0
		if rel != "" || !tilde {
			var err error
			if v, err = strconv.ParseFloat(rel, 64); err != nil {
				return from, ErrUsage
			}
			if i != 1 && !tilde && !strings.Contains(rel, ".") {
				v += 0.5 // the middle of the block
			}
		}
		if tilde {
			v += out[i]
		}
		out[i] = v
	}
	if !finite(out[:]...) || math.Abs(out[1]) > 4*world.MaxY {
		return from, errors.New("that is too far away")
	}
	return Vec3{X: out[0], Y: out[1], Z: out[2]}, nil
}
