package server

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"corelight/effect"
	"corelight/internal/statusstyle"
	"corelight/item"
	"corelight/world"
)

func (s *Server) sendReport(by CommandSender, category, text string) {
	if _, ok := by.(*Console); ok {
		s.Log.Info(text, "category", category)
		return
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = statusstyle.Bedrock.Line(line)
	}
	by.SendMessage(strings.Join(lines, "\n") + "§r")
}

// registerCommands adds CoreLight's own commands. Each has the permission corelight.command.<name>, and those that work on other
// players as well have corelight.command.<name>.other for that.
func (s *Server) registerCommands() {
	for _, n := range []string{"help", "me", "tell", "version", "plugins", "list"} {
		s.AddPermission(commandPermission+n, ForEveryone)
	}
	for _, n := range []string{"gamemode", "give", "clear", "tp", "spawnpoint", "kill", "effect", "enchant", "xp"} {
		s.AddPermission(commandPermission+n+".other", AsParent)
	}
	target := Param{Name: "player", Type: Target}
	modes := []string{"survival", "creative", "adventure", "spectator"}
	add := func(name, params, description string, forms [][]Param, run func(CommandSender, []string) error, aliases ...string) {
		if _, ok := s.Permissions()[commandPermission+name]; !ok {
			s.AddPermission(commandPermission+name, ForOps)
		}
		s.addCommand(Command{Name: name, Aliases: aliases, Description: description, Usage: strings.TrimSpace("/" + name + " " + params),
			Permission: commandPermission + name, Params: forms, Run: func(by CommandSender, args []string) error {
				// @s is who sends the command
				if p, ok := by.(*Player); ok && slices.ContainsFunc(forms, func(f []Param) bool { return slices.ContainsFunc(f, func(p Param) bool { return p.Type == Target }) }) {
					for i := range args {
						if args[i] == "@s" {
							args[i] = p.Name()
						}
					}
				}
				return run(by, args)
			}})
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
	// other returns the named player if the sender may use the command on them.
	other := func(by CommandSender, name string, args []string) (*Player, error) {
		p, err := online(args)
		if err == nil && by != CommandSender(p) && !by.HasPermission(commandPermission+name+".other") {
			return nil, errors.New("you may only do that with yourself")
		}
		return p, err
	}
	// self returns the named player, or the sender if there's no name.
	self := func(by CommandSender, name string, args []string) (*Player, error) {
		if len(args) > 0 {
			return other(by, name, args)
		}
		if p, ok := by.(*Player); ok {
			return p, nil
		}
		return nil, ErrUsage
	}

	add("help", "[page|command]", "Shows the commands", nil, func(by CommandSender, args []string) error {
		if len(args) == 1 {
			if c := s.commands.find(args[0]); c != nil && c.allowed(by) {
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
		s.sendReport(by, "VERSION", s.versionLines())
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
		for _, p := range s.onlineNow() {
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
		if err := s.SetOp(args[0], true); err != nil {
			return err
		}
		by.SendMessage(args[0] + " is an operator now")
		return nil
	})
	add("deop", "<player>", "Takes the operator rank from someone", [][]Param{{target}}, func(by CommandSender, args []string) error {
		if len(args) != 1 {
			return ErrUsage
		}
		if err := s.SetOp(args[0], false); err != nil {
			return err
		}
		by.SendMessage(args[0] + " isn't an operator any more")
		return nil
	})
	what := Param{Name: "permission", Type: Word}
	add("permission", "<give|take|reset|check> <player> <permission> | list [text] | reload", "Controls who may do what", [][]Param{
		{{Name: "action", Options: []string{"give", "take", "reset", "check"}}, target, what},
		{{Name: "list", Options: []string{"list"}}, {Name: "text", Type: Word, Optional: true}}, {{Name: "reload", Options: []string{"reload"}}}},
		s.permissionCommand, "perm")
	add("kick", "<player> [reason]", "Throws a player out", [][]Param{{target, {Name: "reason", Type: Text, Optional: true}}}, func(by CommandSender, args []string) error {
		p, err := online(args)
		if err != nil {
			return err
		}
		return s.With(by, p, func() error {
			r := strings.Join(args[1:], " ")
			if !p.Kick("Kicked by the staff" + reasonText(r)) {
				return errors.New("a plugin prevented it")
			}
			s.Broadcast("§e" + p.Name() + " was kicked" + reasonText(r))
			return nil
		})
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
		by.SendMessage(name + " is banned")
		return s.lists.change(func() {
			s.lists.pardon(name)
			s.lists.bans = append(s.lists.bans, Ban{Name: name, Reason: r, By: by.Name(), Date: time.Now()})
		})
	})
	add("pardon", "<player>", "Lifts a ban", nil, func(by CommandSender, args []string) error {
		if len(args) != 1 {
			return ErrUsage
		}
		found := false
		err := s.lists.change(func() {
			n := len(s.lists.bans)
			s.lists.pardon(args[0])
			found = len(s.lists.bans) < n
		})
		if !found {
			return errors.New("that player isn't banned")
		}
		by.SendMessage(args[0] + " isn't banned any more")
		return err
	}, "unban")
	add("banlist", "", "Shows the banned players", [][]Param{{}}, func(by CommandSender, _ []string) error {
		_, names := s.lists.names()
		by.SendMessage(fmt.Sprintf("Banned players (%d): %s", len(names), strings.Join(names, ", ")))
		return nil
	})
	add("ban-ip", "<player|address> [reason]", "Bans an internet address", [][]Param{{{Name: "address", Type: Word}, {Name: "reason", Type: Text, Optional: true}}}, func(by CommandSender, args []string) error {
		if len(args) == 0 {
			return ErrUsage
		}
		ip, r := args[0], strings.Join(args[1:], " ")
		if p := s.Player(ip); p != nil {
			ip = p.conn.Login.IP
		}
		if a, err := netip.ParseAddr(ip); err != nil {
			return errors.New("that is neither a player who is online nor an address")
		} else {
			ip = a.String()
		}
		err := s.lists.change(func() {
			s.lists.ips = slices.DeleteFunc(slices.Clone(s.lists.ips), func(b Ban) bool { return b.Name == ip })
			s.lists.ips = append(s.lists.ips, Ban{Name: ip, Reason: r, By: by.Name(), Date: time.Now()})
		})
		n := 0
		for _, p := range s.Players() {
			if p.conn.Login.IP == ip {
				p.Disconnect("You are banned" + reasonText(r))
				n++
			}
		}
		by.SendMessage(fmt.Sprintf("%s is banned, %d players had to leave", ip, n))
		return err
	})
	add("pardon-ip", "<address>", "Lifts the ban of an address", [][]Param{{{Name: "address", Type: Word}}}, func(by CommandSender, args []string) error {
		if len(args) != 1 {
			return ErrUsage
		}
		found := false
		err := s.lists.change(func() {
			n := len(s.lists.ips)
			s.lists.ips = slices.DeleteFunc(slices.Clone(s.lists.ips), func(b Ban) bool { return b.Name == args[0] })
			found = len(s.lists.ips) < n
		})
		if !found {
			return errors.New("that address isn't banned")
		}
		by.SendMessage(args[0] + " isn't banned any more")
		return err
	}, "unban-ip")
	add("whitelist", "<on|off|add|remove|list> [player]", "Controls who may join",
		[][]Param{{{Name: "action", Options: []string{"on", "off", "list"}}}, {{Name: "change", Options: []string{"add", "remove"}}, target}},
		func(by CommandSender, args []string) error {
			if len(args) == 0 {
				return ErrUsage
			}
			switch a := strings.ToLower(args[0]); {
			case a == "on" || a == "off":
				s.whitelist.Store(a == "on")
				by.SendMessage("The white list is " + a + " until the server restarts (see server.properties)")
			case a == "list":
				names, _ := s.lists.names()
				by.SendMessage(fmt.Sprintf("White list (%d): %s", len(names), strings.Join(names, ", ")))
			case (a == "add" || a == "remove") && len(args) == 2:
				err := s.lists.change(func() { s.lists.white = toggleName(s.lists.white, args[1], a == "add") })
				names, _ := s.lists.names()
				by.SendMessage("The white list has " + strconv.Itoa(len(names)) + " players now")
				return err
			default:
				return ErrUsage
			}
			return nil
		})
	add("stop", "", "Stops the server", [][]Param{{}}, func(by CommandSender, _ []string) error {
		s.StopBecause("/stop from " + by.Name())
		return nil
	})
	add("save-all", "", "Saves worlds and players", [][]Param{{}}, func(by CommandSender, _ []string) error {
		s.SaveAll()
		by.SendMessage("Saving everything")
		return nil
	})
	for _, on := range []bool{true, false} {
		name, text := "save-on", "The server saves by itself again"
		if !on {
			name, text = "save-off", "The server doesn't save by itself any more, only when it stops or with /save-all"
		}
		add(name, "", "Turns saving at intervals on or off", [][]Param{{}}, func(by CommandSender, _ []string) error {
			s.noSaving.Store(!on)
			by.SendMessage(text)
			return nil
		})
	}
	add("defaultgamemode", "<mode>", "Changes how new players play", [][]Param{{{Name: "mode", Options: modes}}}, func(by CommandSender, args []string) error {
		if len(args) != 1 {
			return ErrUsage
		}
		m, ok := ParseGameMode(args[0])
		if !ok {
			return ErrUsage
		}
		s.SetDefaultGameMode(m)
		by.SendMessage("New players play in " + m.String() + " mode until the server restarts (see server.properties)")
		return nil
	})
	add("status", "", "Shows how the server does", [][]Param{{}}, func(by CommandSender, _ []string) error {
		s.sendReport(by, "STATUS", s.statusLines())
		return nil
	}, "tps")
	add("timings", "[seconds|stop]", "Measures what needs the time", [][]Param{{{Name: "seconds", Type: Integer, Optional: true}}, {{Name: "action", Options: []string{"stop"}}}},
		func(by CommandSender, args []string) error {
			seconds := 60
			switch {
			case len(args) > 1:
				return ErrUsage
			case len(args) == 1 && strings.EqualFold(args[0], "stop"):
				r := s.recording.Load()
				if r == nil {
					return errors.New("no timings are being taken")
				}
				r.end()
				return nil
			case len(args) == 1:
				n, err := strconv.Atoi(args[0])
				if err != nil {
					return ErrUsage
				}
				if n < 1 || n > 3600 {
					return errors.New("timings can be taken for 1 to 3600 seconds")
				}
				seconds = n
			}
			err := s.takeTimings(time.Duration(seconds)*time.Second, func(short, file string, err error) {
				if err != nil {
					s.Log.Error("timings couldn't be saved", "err", err)
				} else {
					s.Log.Info("Timings saved", "category", "COMMAND", "file", file)
					short += "\n§6Everything is in the file§f " + file
				}
				by.SendMessage(short)
			})
			if err == nil {
				by.SendMessage(fmt.Sprintf("Timings are being taken for %d seconds. Play as usual; /timings stop shows them earlier.", seconds))
			}
			return err
		})
	add("gamemode", "<mode> [player]", "Changes the game mode", [][]Param{{{Name: "mode", Options: modes}, {Name: "player", Type: Target, Optional: true}}},
		func(by CommandSender, args []string) error {
			if len(args) == 0 {
				return ErrUsage
			}
			m, ok := ParseGameMode(args[0])
			if !ok {
				return fmt.Errorf("there is no game mode %q", args[0])
			}
			p, err := self(by, "gamemode", args[1:])
			if err != nil {
				return err
			}
			return s.With(by, p, func() error {
				if !p.SetGameMode(m) {
					return errors.New("a plugin prevented it")
				}
				by.SendMessage(p.Name() + " is in " + strings.ToLower(m.String()) + " mode now")
				return nil
			})
		}, "gm")
	add("give", "<player> <item> [count]", "Gives an item to a player", [][]Param{{{Name: "player", Type: Target}, {Name: "item", Type: Word}, {Name: "count", Type: Integer, Optional: true}}},
		func(by CommandSender, args []string) error {
			if len(args) < 2 || len(args) > 3 {
				return ErrUsage
			}
			p, err := other(by, "give", args)
			if err != nil {
				return err
			}
			it, err := item.Parse(args[1], 1)
			if err != nil {
				return err
			}
			it.Count = it.MaxCount()
			if len(args) == 3 {
				if it.Count, err = strconv.Atoi(args[2]); err != nil || it.Count < 1 || it.Count > 32767 {
					return errors.New("the count must be from 1 to 32767")
				}
			}
			return s.With(by, p, func() error {
				n := it.Count
				for _, s := range p.inv.Add(it) {
					n -= s.Count
				}
				if n == 0 {
					return errors.New("the inventory of " + p.Name() + " is full")
				}
				by.SendMessage(fmt.Sprintf("Gave %d x %s to %s", n, it.Name, p.Name()))
				return nil
			})
		})
	add("clear", "[player] [item] [count]", "Takes items away", [][]Param{{{Name: "player", Type: Target, Optional: true}, {Name: "item", Type: Word, Optional: true},
		{Name: "count", Type: Integer, Optional: true}}},
		func(by CommandSender, args []string) error {
			if len(args) > 3 {
				return ErrUsage
			}
			p, err := self(by, "clear", args)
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
			return s.With(by, p, func() error {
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
		})
	add("tp", "[player] <player | x y z>", "Teleports", [][]Param{{{Name: "to", Type: Target}}, {{Name: "position", Type: Position}},
		{{Name: "who", Type: Target}, {Name: "to", Type: Target}}, {{Name: "who", Type: Target}, {Name: "position", Type: Position}}},
		func(by CommandSender, args []string) error {
			who := by
			if len(args) == 2 || len(args) == 4 {
				p, err := other(by, "tp", args)
				if err != nil {
					return err
				}
				who, args = p, args[1:]
			}
			p, ok := who.(*Player)
			if !ok {
				return ErrUsage
			}
			teleport := func(to Location) error {
				if !p.Teleport(to) {
					return errors.New("a plugin prevented it")
				}
				by.SendMessage(fmt.Sprintf("Teleported %s to %.1f %.1f %.1f", p.Name(), to.Pos.X, to.Pos.Y, to.Pos.Z))
				return nil
			}
			switch len(args) {
			case 1:
				o, err := online(args)
				if err != nil {
					return err
				}
				return s.With(by, o, func() error { // first find out where that player is, then move the other one
					to := o.loc
					return s.With(o, p, func() error {
						if err := teleport(to); err != nil {
							by.SendMessage("§cA plugin prevented it.")
						}
						return nil
					})
				})
			case 3:
				return s.With(by, p, func() error {
					to := p.loc
					var err error
					if to.Pos, err = parsePosition(args, p.loc.Pos); err != nil {
						return err
					}
					return teleport(to)
				})
			default:
				return ErrUsage
			}
		}, "teleport")
	add("world", "<list | tp <world> | load <world> | unload <world> | create <world> [normal|flat|void|nether] | grow <world> <on|off>>", "Controls the worlds",
		[][]Param{{{Name: "list", Options: []string{"list"}}}, {{Name: "action", Options: []string{"tp", "load", "unload"}}, {Name: "world", Type: Word}},
			{{Name: "create", Options: []string{"create"}}, {Name: "world", Type: Word}, {Name: "type", Options: WorldTypes(), Optional: true}},
			{{Name: "grow", Options: []string{"grow"}}, {Name: "world", Type: Word}, {Name: "state", Options: []string{"on", "off"}}}},
		func(by CommandSender, args []string) error {
			if len(args) == 0 || args[0] == "list" {
				var names []string
				for _, w := range s.Worlds() {
					note := ""
					if w.ReadOnly() {
						note = ", read-only"
					}
					names = append(names, fmt.Sprintf("%s (%d players%s)", w.Name(), len(w.Players()), note))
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
					return fmt.Errorf("world %s couldn't be loaded: %w", Clean(name), err)
				}
				p.Teleport(w.SpawnLocation())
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
				return s.UnloadWorld(w, func(err error) {
					if err != nil {
						by.SendMessage("§cWorld " + name + " couldn't be saved.")
						return
					}
					by.SendMessage("World " + name + " is unloaded")
				})
			case "create":
				kind := "flat"
				if len(args) > 2 {
					kind = args[2]
				}
				if _, err := s.CreateWorld(name, kind, "", time.Now().UnixNano()); err != nil {
					return err
				}
				by.SendMessage("World " + name + " is ready")
			case "grow":
				w := s.World(name)
				if w == nil {
					return errors.New("that world isn't loaded")
				}
				if len(args) < 3 || args[2] != "on" && args[2] != "off" {
					return ErrUsage
				}
				w.Do(func() { w.SetGameplay(growth, args[2] == "on") })
				by.SendMessage("Growth in world " + name + " is " + args[2] + " until the server stops")
			default:
				return ErrUsage
			}
			return nil
		}, "mw")
	add("spawnpoint", "[player] [x y z]", "Sets where a player comes back after death", [][]Param{{{Name: "player", Type: Target, Optional: true}, {Name: "position", Type: Position, Optional: true}}},
		func(by CommandSender, args []string) error {
			p, err := self(by, "spawnpoint", args[:min(len(args), 1)])
			if err != nil {
				return err
			}
			return s.With(by, p, func() error {
				to := p.loc
				if len(args) > 1 {
					if to.Pos, err = parsePosition(args[1:], to.Pos); err != nil {
						return err
					}
				}
				b := blockAt(to.Pos)
				p.SetSpawn(&Location{World: to.World, Pos: Vec3{X: float64(b.X) + 0.5, Y: float64(b.Y), Z: float64(b.Z) + 0.5}, Yaw: to.Yaw})
				by.SendMessage(fmt.Sprintf("%s comes back at %d %d %d in %s", p.Name(), b.X, b.Y, b.Z, to.World.Name()))
				return nil
			})
		})
	add("seed", "", "Shows the seed of the world", [][]Param{{}}, func(by CommandSender, _ []string) error {
		worlds := s.Worlds()
		if p, ok := by.(*Player); ok {
			worlds = []*World{p.loc.World}
		}
		for _, w := range worlds {
			by.SendMessage(fmt.Sprintf("Seed of %s: %d", w.Name(), w.storage.Level.Seed()))
		}
		return nil
	})
	add("particle", "<name> [x y z] [count]", "Shows a particle, such as minecraft:heart_particle", [][]Param{{{Name: "name", Type: Word}, {Name: "position", Type: Position, Optional: true}, {Name: "count", Type: Integer, Optional: true}}},
		func(by CommandSender, args []string) error {
			p, ok := by.(*Player)
			if !ok {
				return errors.New("only players can use it")
			}
			if len(args) == 0 {
				return ErrUsage
			}
			at, n, name := Vec3{X: p.loc.Pos.X, Y: p.loc.Pos.Y + 2.2, Z: p.loc.Pos.Z}, 1, args[0]
			if len(args) >= 4 {
				var err error
				if at, err = parsePosition(args[1:4], p.loc.Pos); err != nil {
					return err
				}
			}
			if len(args) == 5 || len(args) == 2 {
				var err error
				if n, err = strconv.Atoi(args[len(args)-1]); err != nil || n < 1 || n > 500 {
					return errors.New("the count must be from 1 to 500")
				}
			} else if len(args) != 1 && len(args) != 4 {
				return ErrUsage
			}
			if !strings.Contains(name, ":") {
				name = "minecraft:" + name
			}
			for range n {
				p.loc.World.Particle(at, name)
			}
			by.SendMessage(fmt.Sprintf("Particle %s, %d times", Clean(name), n))
			return nil
		})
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
			var change func(w *World)
			switch args[0] {
			case "stop", "start":
				change = func(w *World) { w.TimeStopped = args[0] == "stop" }
			case "query":
				change = func(*World) {}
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
				change = func(w *World) {
					if args[0] == "add" {
						w.SetTime(w.time + t)
					} else {
						w.SetTime(t)
					}
				}
			default:
				return ErrUsage
			}
			for _, w := range worlds {
				w.Do(func() {
					change(w)
					by.SendMessage(fmt.Sprintf("Time in %s: %d", w.Name(), w.time))
				})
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
		for _, w := range s.Worlds() {
			w.Do(func() { w.SetDifficulty(d) })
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
	s.registerLifeCommands(add, other, self)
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
	other, self func(CommandSender, string, []string) (*Player, error)) {
	target := Param{Name: "player", Type: Target}
	count := func(s string, lo, hi int) (int, error) {
		n, err := strconv.Atoi(s)
		if err != nil || n < lo || n > hi {
			return 0, fmt.Errorf("%q isn't a number from %d to %d", s, lo, hi)
		}
		return n, nil
	}
	add("kill", "[player]", "Kills a player", [][]Param{{{Name: "player", Type: Target, Optional: true}}}, func(by CommandSender, args []string) error {
		p, err := self(by, "kill", args)
		if err != nil {
			return err
		}
		return s.With(by, p, func() error {
			if !p.Kill() {
				return errors.New(p.Name() + " can't be killed now")
			}
			by.SendMessage("Killed " + p.Name())
			return nil
		})
	}, "suicide")
	kinds := append(MobKinds(), "npc", "text", "xp")
	add("summon", "<mob|npc|text|xp> [name|text|amount]", "Puts a mob, a figure with your looks, a text or experience where you stand", [][]Param{{{Name: "what", Options: kinds},
		{Name: "name", Type: Text, Optional: true}}}, func(by CommandSender, args []string) error {
		p, ok := by.(*Player)
		if !ok {
			return errors.New("only players can use it")
		}
		if len(args) == 0 {
			return ErrUsage
		}
		w, at, name := p.loc.World, p.loc, strings.ReplaceAll(strings.Join(args[1:], " "), "\\n", "\n")
		switch what := strings.ToLower(args[0]); what {
		case "npc":
			if name == "" {
				name = p.DisplayName()
			}
			n := w.SpawnNPC(at, name, p.Skin())
			if n == nil {
				return errors.New("that didn't work here")
			}
			n.Watches = 8
			n.SetHeldItem(p.HeldItem())
			n.Keep()
		case "text":
			if name == "" {
				return ErrUsage
			}
			t := w.SpawnText(Vec3{X: at.Pos.X, Y: at.Pos.Y + 1.5, Z: at.Pos.Z}, name)
			if t == nil {
				return errors.New("that didn't work here")
			}
			t.Keep()
		case "xp":
			n, err := strconv.Atoi(name)
			if err != nil || n < 1 || n > 100_000 {
				return errors.New("the amount must be from 1 to 100000")
			}
			d := at.Direction()
			w.DropXP(Vec3{X: at.Pos.X + d.X*3, Y: at.Pos.Y + 1, Z: at.Pos.Z + d.Z*3}, n)
		default:
			at.Pitch = 0
			m := w.SpawnMob(what, at)
			if m == nil {
				return errors.New("there is no mob " + Clean(what))
			}
			if name != "" {
				m.SetNameTag(name)
			}
		}
		by.SendMessage("Summoned " + Clean(args[0]))
		return nil
	})
	sorts := []string{"all", "items", "xp", "projectiles", "mobs", "npcs", "texts"}
	add("clearentities", "<all|items|xp|projectiles|mobs|npcs|texts> [world]", "Removes entities from the loaded part of a world; all leaves NPCs and texts", [][]Param{{{Name: "what", Options: sorts},
		{Name: "world", Type: Word, Optional: true}}}, func(by CommandSender, args []string) error {
		if len(args) == 0 || len(args) > 2 || !slices.Contains(sorts, strings.ToLower(args[0])) {
			return ErrUsage
		}
		w := s.defaultWorld
		if p, ok := by.(*Player); ok {
			w = p.loc.World
		}
		if len(args) == 2 {
			if w = s.World(args[1]); w == nil {
				return errors.New("that world isn't loaded")
			}
		}
		w.Do(func() {
			by.SendMessage(fmt.Sprintf("Removed %d from %s", w.removeKind(strings.ToLower(args[0])), w.Name()))
		})
		return nil
	})
	add("effect", "<player> <effect|clear> [seconds] [amplifier] [hideParticles]", "Gives or ends effects", [][]Param{
		{target, {Name: "effect", Options: effect.Names()}, {Name: "seconds", Type: Integer, Optional: true}, {Name: "amplifier", Type: Integer, Optional: true},
			{Name: "hideParticles", Options: []string{"true", "false"}, Optional: true}}, {target, {Name: "clear", Options: []string{"clear"}}}},
		func(by CommandSender, args []string) error {
			if len(args) < 2 || len(args) > 5 {
				return ErrUsage
			}
			p, err := other(by, "effect", args)
			if err != nil {
				return err
			}
			if strings.EqualFold(args[1], "clear") {
				return s.With(by, p, func() error {
					p.ClearEffects()
					by.SendMessage(p.Name() + " has no effects any more")
					return nil
				})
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
			return s.With(by, p, func() error {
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
		})
	add("xp", "<amount[L]> [player]", "Gives or takes experience", [][]Param{{{Name: "amount", Type: Word}, {Name: "player", Type: Target, Optional: true}}},
		func(by CommandSender, args []string) error {
			if len(args) < 1 || len(args) > 2 {
				return ErrUsage
			}
			p, err := self(by, "xp", args[1:])
			if err != nil {
				return err
			}
			amount, levels := strings.CutSuffix(strings.ToLower(args[0]), "l")
			n, err := count(amount, -1000000, 1000000)
			if err != nil {
				return err
			}
			return s.With(by, p, func() error {
				if levels {
					if !p.SetLevel(p.level + n) {
						return errors.New("a plugin prevented it")
					}
				} else if !p.AddXP(n) {
					return errors.New("a plugin prevented it")
				}
				by.SendMessage(fmt.Sprintf("%s has level %d now", p.Name(), p.level))
				return nil
			})
		}, "experience")
	names := item.EnchantmentNames()
	slices.Sort(names)
	add("enchant", "<player> <enchantment> [level]", "Enchants what a player holds",
		[][]Param{{target, {Name: "enchantment", Options: names}, {Name: "level", Type: Integer, Optional: true}}}, func(by CommandSender, args []string) error {
			if len(args) < 2 || len(args) > 3 {
				return ErrUsage
			}
			p, err := other(by, "enchant", args)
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
			return s.With(by, p, func() error {
				held := p.HeldItem()
				if held.Empty() {
					return errors.New(p.Name() + " holds nothing")
				}
				p.SetHeldItem(held.WithEnchantment(id, level))
				by.SendMessage("Enchanted the item of " + p.Name())
				return nil
			})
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
