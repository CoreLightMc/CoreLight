# 3. Creating a plugin

[Guide index](GUIDE.md)

A plugin is a Go package directory in `plugins/local/`. Use a lowercase English directory name, such as `plugins/local/greeter`.

The smallest complete plugin goes in `plugins/local/greeter/greeter.go`:

```go
package greeter

import "corelight/server"

func init() {
	server.Register(server.Plugin{Name: "Greeter", Version: "1.0.0", Enable: enable})
}

func enable(ctx *server.Context) error {
	server.On(ctx, server.Normal, func(e *server.PlayerJoinEvent) {
		e.Player.SendMessage("§aHello " + e.Player.Name())
	})
	return nil
}
```

Then run `start.bat`; the server is built with the plugin. If the code contains errors, compilation fails and reports the offending line number.

## server.Plugin

| Field | Meaning |
|---|---|
| `Name`, `Version` | Name and version |
| `Depend` | Names of plugins that must be enabled first |
| `Enable` | Starts the plugin. Returning an `error` leaves it disabled and logs the reason. |
| `Disable` | Runs during shutdown after all players leave. Use it for final saves. Optional. |

## server.Context

`ctx` belongs to this plugin and is used to register its functionality.

| | |
|---|---|
| `ctx.Server` | Server |
| `ctx.Log` | Logger, e.g. `ctx.Log.Info("saved", "count", 5)` |
| `ctx.Folder()` | Plugin data directory: `run/plugin_data/<name>` |
| `ctx.Config(…)`, `ctx.SaveConfig(…)` | Configuration |
| `ctx.AddCommand(…)` | [Commands](06-commands.md) |
| `ctx.Every`, `ctx.Later`, `ctx.EveryFor`, `ctx.LaterFor` | [Scheduler](13-tasks.md) |
| `ctx.MySQL`, `ctx.SQL`, `ctx.Redis`, `ctx.Subscribe` | [Databases](14-database.md) |

## Configuration

The file is created with the supplied defaults on first use, then the user's edited configuration is read.

```go
type config struct {
	Prefix string         `yaml:"prefix"`
	Prices map[string]int `yaml:"prices"`
}

const defaults = `prefix: "§7[shop]"
prices:
  diamond: 100
`

func enable(ctx *server.Context) error {
	var c config
	if err := ctx.Config("config.yml", defaults, &c); err != nil {
		return err
	}
	ctx.Log.Info("loaded", "prices", len(c.Prices))
	c.Prices["emerald"] = 50
	return ctx.SaveConfig("config.yml", c) // Rewrites the file; comments are lost.
}
```

## Combining plugins

Plugins are ordinary Go packages. Another plugin can call exported functions (capitalized names) using `import "corelight/plugins/local/money"`. Add the dependency's plugin name to `Depend`. Two plugins cannot import each other cyclically.

## Plugin errors

A runtime panic does not shut down the server; its location is logged and other work continues. A goroutine you create yourself with `go` has no such protection; use `server.Async`.

Next, the most important section: [Where code runs](04-loops.md).
