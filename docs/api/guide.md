# Plugin API guide

CoreLight runs plugins written in Go or Rust. A plugin is compiled to WebAssembly, one file that works on Windows and Linux without being rebuilt. It runs in a memory of its own, so a mistake in a plugin can't break the server or other plugins.

- [Building and loading](building.md): the manifest, the build tool, folders, limits, servers without internet
- [Go SDK](go.md) and [Rust SDK](rust.md)
- [API reference](reference.md) and [events](events.md): everything there is, generated from the same definition as the server and both SDKs
- [Examples](examples.md): complete plugins
- [Versions and migration](versioning.md)
- [ABI](abi.md): for SDKs in other languages
- [Design](design.md): the decisions behind this API, with their reasons

There is a second kind of plugin: Go packages that are [built into the server](../03-plugin.md). They can reach everything inside the server, but they must be rebuilt with it and a mistake in them can stop it. Use them if the plugin API lacks what you need. Both kinds can be used together and can depend on each other.

## Your first plugin

You need the CoreLight program and [Go](https://go.dev/dl) 1.24 or newer, or [Rust](https://rustup.rs) with the target for WebAssembly:

```sh
rustup target add wasm32-unknown-unknown
```

Make a project. This writes a working plugin with a copy of the SDK, so nothing has to be downloaded:

```sh
corelight plugin new go hello
corelight plugin new rust hello
```

Build it, which makes `hello/plugin.wasm`:

```sh
corelight plugin build hello
```

Copy the folder `hello` into the folder `plugins` of your server, or only `plugin.wasm` under any name such as `hello.wasm`, and restart the server. Type `/hello` in the game.

With Go or Rust on the server, you can skip building: if the source in `plugins/hello` has changed, the server builds it when it starts.

## The life of a plugin

| Moment | What it's for |
|---|---|
| Load | Before the server starts. Only here you can add custom items, custom blocks and resource packs. There are no worlds and players. |
| Enable | The server runs. Listen to events, add commands, plan tasks. An error keeps the plugin off, and the reason is in the log. |
| Disable | The server stops. Save what you need. Listeners, commands and tasks end by themselves. |

After a crash the plugin starts again with fresh memory: Load and Enable are called once more. So keep what must survive in files, and don't count on Disable being called. Files are written in the background. If that fails, the server tries again until it works, and reading gives the newest content meanwhile.

## Where code runs

Each world does its work in a loop of its own, at the same time as the others, 20 times per second. The server has one more loop for what belongs to no world. A player, entity, block or inventory may only be used in the loop of the world where it is.

You rarely have to think about it, because your code is already in the right place:

- a handler of an event runs where the event happens,
- a command runs where the player is who typed it,
- `player.later`, `player.every`, forms and menus run where the player is then, even if the world has changed,
- `Server.later` and `Server.every` run in the server's loop.

To reach something elsewhere, ask for it to be done there:

```go
for _, p := range corelight.Server.Players() {
	p.Run(func() { p.SetHealth(20) }) // a moment later, in each player's world
}
```

Functions marked *any* in the reference, such as `player.message` or `player.name`, work everywhere. If you use one marked *here* in the wrong place, it fails and says so in the log. Nothing is damaged.

A plugin does one thing at a time. If two worlds call it at once, one waits for the other, so there are no data races in your own variables. It also means that slow code holds up others: **never wait in a plugin**. Use `later` instead of sleeping.

## Events

A handler gets every event of its kind. All of them are in the [list of events](events.md).

- Fields marked *can be changed* have an effect if the handler changes them. `cancel` stops what is about to happen, where that is possible.
- Handlers run in the order of their priority: Lowest, Low, Normal, High, Highest, and at last Monitor, which is only for looking.
- A handler doesn't get events that an earlier one has cancelled, unless it asks for them.
- Only listen to what you need. Events that no plugin listens to cost nothing, but those that happen all the time, such as `PlayerMove`, cost a call each.

How to write it: [Go](go.md#events), [Rust](rust.md#events).

## Handles

`Player`, `World`, `Entity`, `Inventory`, `Menu` and `Task` are numbers that stand for something in the server. They are cheap to copy and to compare.

| Handle | How long it's good |
|---|---|
| Player | Until the player leaves; the name and similar things some minutes longer. `online` tells. |
| World | Until it's closed. |
| Entity | While it's in the world. `removed` tells while you are in the function that got it. |
| Inventory | Until the function that asked for it returns. Ask again next time. |
| Menu | Until you delete it. |
| Block | Until the server stops. Save the text from `state` instead of the number. |

Items are values, not handles: changing one changes nothing in the game until you put it somewhere.

## Mistakes

A plugin that uses something wrongly gets an error. In Go, functions without an error result panic, and the SDK catches it at the end of your handler. In Rust, every function returns a `Result`. Either way the handler ends, the log says what went wrong and where, and the plugin goes on. An event keeps the values it had before.

If a plugin runs too long, uses too much memory or ends itself, it's stopped and started again after a second. After several crashes within ten minutes it stays off. [The limits](building.md#limits) are in `corelight.yml`.

`/timings` shows how much time each plugin needs, event by event and task by task, and how long worlds had to [wait for each other](../20-performance.md#timings-what-needs-the-time) because of it.
