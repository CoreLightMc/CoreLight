// Package hello shows the basics: a config file, an event, a command, a form and a repeating task.
package hello

import (
	"fmt"

	"corelight/block"
	"corelight/server"
)

type config struct {
	Greeting string `yaml:"greeting"`
	Minutes  int64  `yaml:"minutes"`
}

const defaults = `# What a player reads after joining.
greeting: "§aHello, %s!"
# Every how many minutes everyone is told how many players are online. 0 turns it off.
minutes: 10
`

func init() {
	server.Register(server.Plugin{Name: "Hello", Version: "1.0.0", Enable: enable})
}

func enable(ctx *server.Context) error {
	var c config
	if err := ctx.Config("config.yml", defaults, &c); err != nil {
		return err
	}
	s := ctx.Server

	// An event. It runs in the loop of the player's world, so the player can be used right away.
	server.On(ctx, server.Normal, func(e *server.PlayerJoinEvent) {
		e.Player.Messagef(c.Greeting, e.Player.Name())
	})

	// An event that is stopped: nobody breaks bedrock, not even in creative mode.
	server.On(ctx, server.High, func(e *server.BlockBreakEvent) {
		if e.Block == block.Of("bedrock") {
			e.Cancel()
			e.Player.SendTip("§cNot this one")
		}
	})

	// A task that repeats itself. 20 ticks are one second.
	if c.Minutes > 0 {
		ctx.Every(c.Minutes*60*20, func() {
			s.Broadcast(fmt.Sprintf("§7%d players are online", len(s.Players())))
		})
	}

	// A command that opens a form.
	s.AddPermission("hello.command", server.ForEveryone)
	ctx.AddCommand(server.Command{
		Name: "hello", Description: "Says hello", Permission: "hello.command",
		Run: func(by server.CommandSender, args []string) error {
			p, ok := by.(*server.Player)
			if !ok {
				return fmt.Errorf("only players can do this")
			}
			p.SendForm(&server.CustomForm{
				Title:  "Hello",
				Fields: []server.Field{server.Input{Text: "Whom do you want to greet?"}, server.Toggle{Text: "In bold", Default: true}},
				OnSubmit: func(p *server.Player, a server.Answers) {
					text := a.Text(0)
					if a.On(1) {
						text = "§l" + text
					}
					s.Broadcast(p.Name() + " greets " + text)
				},
			})
			return nil
		},
	})
	return nil
}
