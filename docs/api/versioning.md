# Versions and migration

[Plugin API guide](guide.md)

The plugin API has its own version, `1.0` now. It doesn't follow the version of the server.

| Change | Example | Old plugins |
|---|---|---|
| Second number | 1.0 → 1.1: new functions, events, fields | keep working without being rebuilt |
| First number | 1.x → 2.0: something is changed or taken away | the server keeps the old API next to the new one for a while |

The manifest says what a plugin was made for: `api: "1.1"` runs on servers with 1.1, 1.2 and so on, but not on 1.0 or 2.0. Write the lowest version that has all you use. `corelight plugin check` tells you if a function is newer than the manifest says. The reference marks functions, events and fields that came later with their version.

## What stays the same within a version

- Functions keep their name, arguments and results.
- Events keep their name and the order of their fields. New fields come at the end of values that can grow.
- Numbers of constants don't change. New ones can be added, so be ready for a value that you don't know: in Go have a `default` in a `switch`, in Rust a `_` in a `match`.
- A plugin that was compiled with an older SDK is as good as a new one. Update the SDK only if you want something new.

Not promised: texts of errors and logs, the order of plugins with the same priority, and how long something takes.

The game's own names, such as those of blocks and items, belong to the game. When it renames something, the server translates the old name where it can.

## Moving to a newer SDK

1. Replace the folder `sdk` of your project with that of a new one from `corelight plugin new`. A folder without `sdk` always uses the one in the server's program.
2. Raise `api` in `plugin.yml` if you use something new.
3. Build and read the [changelog](../../changelog/README.md) for notes on the plugin API.

## Moving a plugin that is built into the server

There is no need to: both kinds stay. If you want the protection of a memory of its own, these are the differences:

| Built into the server | Plugin API |
|---|---|
| `server.Register(server.Plugin{…})` | `corelight.Register(corelight.Plugin{…})` |
| `server.On(ctx, server.Normal, func(e *server.BlockBreakEvent) {…})` | `corelight.OnBlockBreak(func(e *corelight.BlockBreakEvent) {…})` |
| `ctx.AddCommand(…)`, `ctx.Later(…)` | `corelight.Server.AddCommand(…)`, `corelight.Server.Later(…)` or `player.Later(…)` |
| `p.SendMessage`, `p.HeldItem()` as `item.Stack` | `p.Message`, `p.HeldItem()` as `corelight.Item`, a plain struct |
| pointers that stay valid | [handles](guide.md#handles) |
| packages `os`, `net/http`, databases, goroutines that wait | [files of the plugin](building.md#files) only |

Databases, web requests and packets aren't part of version 1.0. A plugin that needs them can leave that to a built-in plugin and [call it](reference.md#server) with `Server.call`.
