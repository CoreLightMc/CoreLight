// Package welcome greets players. It's also an example of how a plugin is made.
package welcome

import (
	"strings"

	"apex/server"
)

type config struct {
	Join    string `yaml:"join"`
	Quit    string `yaml:"quit"`
	Title   string `yaml:"title"`
	Message string `yaml:"message"`
}

const defaults = `# {name} is the player. An empty text turns a message off.
join: "§8[§a+§8] §7{name}"
quit: "§8[§c-§8] §7{name}"
title: "§bApex Network"
message: "§7Welcome, §f{name}§7!"
`

func init() {
	server.Register(server.Plugin{Name: "Welcome", Version: "1.0.0", Enable: enable})
}

func enable(ctx *server.Context) error {
	var c config
	if err := ctx.Config("config.yml", defaults, &c); err != nil {
		return err
	}
	fill := func(text string, p *server.Player) string {
		return strings.NewReplacer("{name}", p.DisplayName()).Replace(text)
	}
	server.On(ctx, server.Normal, func(e *server.PlayerJoinEvent) {
		p := e.Player
		e.Message = fill(c.Join, p)
		if c.Message != "" {
			p.SendMessage(fill(c.Message, p))
		}
		if c.Title != "" {
			ctx.Later(20, func() { // the loading screen needs a moment to go away
				if p.Online() {
					p.SendTitle(fill(c.Title, p), "", 10, 40, 10)
				}
			})
		}
	})
	server.On(ctx, server.Normal, func(e *server.PlayerQuitEvent) { e.Message = fill(c.Quit, e.Player) })
	ctx.AddCommand(server.Command{Name: "info", Description: "Shows information about the server", Run: func(by server.CommandSender, _ []string) error {
		p, ok := by.(*server.Player)
		if !ok {
			by.SendMessage("Only players can see it")
			return nil
		}
		p.SendForm(&server.Menu{Title: "§bApex Network", Content: "Welcome, " + p.Name() + "!", Buttons: []server.Button{
			{Text: "Who is online?", OnClick: func(p *server.Player) { p.Server().Execute(p, "list") }},
			{Text: "Close"},
		}})
		return nil
	}})
	return nil
}
