# Go SDK

[Plugin API guide](guide.md) · [Reference](reference.md) · [Events](events.md)

```go
package main

import corelight "corelight/sdk/go"

func init() {
	corelight.Register(corelight.Plugin{Load: load, Enable: enable, Disable: disable})
}

func main() {} // must be there, but does nothing

func load() error   { return nil }
func enable() error { corelight.Log("Hello"); return nil }
func disable()      {}
```

Leave out what you don't need. The normal Go compiler builds plugins; most of the standard library works, except for what needs the system: files outside the API, the network, other programs.

## Names

The [reference](reference.md) writes names as in Rust. In Go they are in camel case, functions of the server hang on `corelight.Server`, and constants have the name of their type in front:

| Reference | Go |
|---|---|
| `Server.find_player(prefix string) Player?` | `p, ok := corelight.Server.FindPlayer("Ste")` |
| `Server.load_world(name string) World`, **fails** | `w, err := corelight.Server.LoadWorld("arena")` |
| `GameMode`, `Creative` | `corelight.GameModeCreative` |

## Events

```go
corelight.OnBlockBreak(func(e *corelight.BlockBreakEvent) {
	if e.Pos.Y < 10 && !e.Player.Operator() {
		e.Cancel()
		e.Player.Tip("Not so deep!")
	}
})
corelight.OnPlayerJoin(func(e *corelight.PlayerJoinEvent) {
	e.Message = "§e" + e.Player.Name() + " is here"
}, corelight.At(corelight.PriorityHigh), corelight.AlsoCancelled())
```

## Commands

```go
heal := corelight.Command{
	Name: "heal", Description: "Makes someone healthy", Usage: "/heal [player]", Permission: "example.heal",
	Params: []corelight.ParamList{{Params: []corelight.Param{{Name: "player", Kind: corelight.ParamKindPlayer, Optional: true}}}},
}
corelight.Server.AddPermission("example.heal", corelight.PermissionDefaultOperators)
corelight.Server.AddCommand(heal, func(sender corelight.Sender, args []string) error {
	p := sender.Player
	if len(args) > 0 {
		var ok bool
		if p, ok = corelight.Server.FindPlayer(args[0]); !ok {
			return fmt.Errorf("%s isn't here", args[0])
		}
	}
	if !p.Exists() { // the console
		return corelight.ErrUsage
	}
	p.Run(func() { p.SetHealth(p.MaxHealth()) }) // p may be in another world than the sender
	sender.Message("Done")
	return nil
})
```

The sender sees the text of an error, and the usage for `ErrUsage`.

## Tasks

```go
left := 5
var task corelight.Task
task = corelight.Server.Every(20, func() {
	corelight.Server.Broadcast(fmt.Sprint(left))
	if left--; left == 0 {
		task.Cancel()
	}
})
```

`Player.Later`, `Player.Every`, `World.Later` and `World.Every` do the same where the player or world is, and end with them.

Don't use `time.Sleep`, and don't wait for channels: the plugin stands still meanwhile and is stopped after a second. Goroutines only run while the server is calling the plugin.

## Forms

```go
fields := []corelight.FormField{
	corelight.InputField("Name", "Steve", ""),
	corelight.ToggleField("Loud", true),
}
p.SendForm("Greeting", fields, func(p corelight.Player, a *corelight.FormAnswers) {
	if a == nil {
		return // closed
	}
	p.Message("Hello, " + a.Fields[0].Text)
})
```

## Errors

Functions marked **fails** return an `error`. The others can only go wrong if they are used in a way that is never right, for example in the wrong world. Then they panic with a `*corelight.Error`. The SDK catches this at the end of the handler, writes it to the log with the line of your code, and the plugin goes on.
