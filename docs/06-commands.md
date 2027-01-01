# 6. Commands and permissions

[Guide index](GUIDE.md)

Use `/ver` or `/version` for the CoreLight version, supported Bedrock range, allowed versions and Go platform. A clean build with revision metadata also shows its commit. Chat uses Bedrock colours and the console uses terminal colours when available.

```go
s.AddPermission("heal.others", server.ForOps)
ctx.AddCommand(server.Command{
	Name:        "heal",
	Aliases:     []string{"h"},
	Description: "Heals a player",
	Usage:       "/heal <player>",
	Permission:  "heal.others",
	Params:      [][]server.Param{{{Name: "player", Type: server.Target}}},
	Run: func(by server.CommandSender, args []string) error {
		if len(args) != 1 {
			return server.ErrUsage // Displays the usage text.
		}
		target := s.FindPlayer(args[0])
		if target == nil {
			return server.ErrNoPlayer
		}
		return s.With(by, target, func() error { // The target may be in another world.
			target.SetHealth(target.MaxHealth())
			by.SendMessage("Healed " + target.Name())
			return nil
		})
	},
})
```

- `by` is the player or console. If only players may execute the command:

```go
ctx.AddCommand(server.Command{Name: "fly", Description: "Turns flying on or off", Permission: "fly.use", Run: func(by server.CommandSender, _ []string) error {
	p, ok := by.(*server.Player)
	if !ok {
		return errors.New("only players can do this")
	}
	p.SetAllowFlight(!p.AllowFlight())
	return nil
}})
```

- A returned `error` is shown to the sender in red.
- `args` contains the words after the command. Names containing spaces inside `"…"` count as one argument.

## Params: in-game suggestions

Each list describes a command usage pattern. Types: `server.Text` (rest of line), `Word`, `Integer`, `Number`, `Target` (player), `Position`. `Options` offers fixed choices and `Optional: true` allows omission. These are suggestions only; validate `args` yourself.

```go
params := [][]server.Param{
	{{Name: "action", Options: []string{"create", "delete"}}, {Name: "name", Type: server.Word}},
	{{Name: "list", Options: []string{"list"}}},
}
ctx.AddCommand(server.Command{Name: "clan", Description: "Clans", Params: params, Run: func(by server.CommandSender, args []string) error {
	return server.ErrUsage
}})
```

## Permissions

- An empty `Permission` allows everyone.
- `s.AddPermission(name, server.ForOps | server.ForEveryone | server.ForNobody)` specifies the default. Unregistered permissions are operator-only.
- `server.AsParent` is for a part of another permission: with it, whoever has `shop.sell` also has `shop.sell.other`, unless that is taken away.
- `p.HasPermission("shop.buy")`, `p.SetPermission("shop.*", true)`, `p.UnsetPermission(…)`. Permissions last until the player leaves; rank plugins must grant them again on every `PlayerJoinEvent`.
- Server owners can give and take permissions without a plugin, with `/permission` or in [`permissions.yml`](02-settings.md#permissions). What a plugin sets counts more. Registered permissions appear in `/permission list`, so register all that your plugin has.
- CoreLight's own commands have `corelight.command.<name>`.
- `s.Execute(p, "list")` executes as the player, and `s.Execute(s.Console(), "save-all")` executes as the console (from the server loop).
