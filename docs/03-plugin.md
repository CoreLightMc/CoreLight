# 3. Creating a plugin

[Guide index](GUIDE.md)

There are two kinds of plugins, and a server can use both at the same time:

| | Plugin API | Built into the server |
|---|---|---|
| Languages | Go and Rust | Go |
| What you install | one `.wasm` file, or a folder | a folder with source |
| The server needs Go | no | yes |
| A serious mistake | the plugin starts again | can stop the server |
| Reaches | what the [API](api/reference.md) offers | everything, including databases, web requests and packets |

**Start with the [plugin API](api/guide.md)** unless you need something that it lacks. This page and the following ones are about plugins that are built into the server.

A plugin is a Go package directory in the folder `plugins` of the server (`run/plugins` if you start it with `start.bat`). Use a lowercase English directory name, such as `plugins/greeter`.

The smallest complete plugin goes in `plugins/greeter/greeter.go`:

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

Then restart the server; it builds itself with the plugin ([installation](01-start.md)). If the code contains errors, the console shows the file and the line, and the server starts with the last plugins that worked.

While you write a plugin, its folder can also be in `plugins/local/` of the source. An editor for Go then finds mistakes at once, and `go vet ./plugins/local/greeter` checks it without starting the server.

## server.Plugin

| Field | Meaning |
|---|---|
| `Name`, `Version` | Name and version |
| `Depend` | Names of plugins that must be enabled first |
| `After` | Names of plugins that are enabled first if they are there |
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

Plugins are ordinary Go packages. Another plugin can call exported functions (capitalized names) using `import "corelight/plugins/local/money"`, wherever the folder `money` is. Add the dependency's plugin name to `Depend`. Two plugins cannot import each other cyclically.

## Plugin errors

A runtime panic does not shut down the server; its location is logged and other work continues. A goroutine you create yourself with `go` has no such protection; use `server.Async`.

Next, the most important section: [Where code runs](04-loops.md).
