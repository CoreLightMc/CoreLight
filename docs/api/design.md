# Design of the plugin API

[Plugin API guide](guide.md)

What was decided, and why. Read this before you change the API or how plugins run.

## WebAssembly

Plugins are WebAssembly modules, run by [wazero](https://wazero.io), which is written in Go. That gives each plugin a memory of its own, one file for all systems, and a server that is still built without a C compiler. The price is that everything between plugin and server is copied. On a laptop with an i3-1315U, a plugin needs 0.4 µs to ask for a number, 0.5 µs for a block, 1.2 µs for the item in a hand and 1.7 µs to set a block. A call from the server into a plugin and back needs about 2 µs. `go test ./pluginbuild -run - -bench Plugin` measures it.

Plugins that are built into the server stay, for what the API doesn't offer.

## One definition

[`pluginapi/v1.api`](../../pluginapi/v1.api) lists every function, event and type once. `tools/sdkgen` makes from it the server's side, both SDKs and the reference. So the languages can't drift apart, and a new function is one line in one file. A test fails if the generated files are old.

The definition has no types of the server's packages, and nothing about packets or versions of the game: blocks and items are named by text, and the numbers of block states are only good for one run.

## Changing without breaking

- The names of imports and exports have the version of the ABI in them. A second version can exist next to the first.
- Each function is an import of its own. A module says itself what it needs, and one that needs too much is refused before it runs, with the name of what is missing.
- Values that may grow begin with their length, so old plugins skip new fields.
- Small values such as `Vec3` can't grow, and save the length.

## Limits by counting

The runtime can end a plugin that runs too long, but its way made loops 15 to 30 times slower. Instead the server adds a counter to the module when it's loaded: at the start of loops and functions. Every 131,072 steps it looks at the clock. A round of an empty loop takes about 2.5 ns this way.

After a limit is passed, the memory of the module can be in any state, so the plugin never goes on with it. It starts anew.

## One thing at a time

Worlds run at the same time, but a module has one memory. Calls into a plugin therefore take turns. A plugin that calls another one, which calls the first again, isn't blocked: whoever waits for a plugin's answer may be called by it. Waiting ends after 15 seconds with an error, whatever happens.

## Handles

Plugins get numbers instead of pointers. The server looks them up in a list for that plugin on every use, so a wrong number is an error and can't reach anything else. Inventories are only good until the call ends, because they are the ones that get lost with players and blocks. Functions that need the right world check it.

## Room for more of the game

Mobs with a mind of their own, redstone, physics of blocks and other worlds aren't part of the server yet. They are meant to come as parts that can be turned off:

- `server.RegisterGameplay` adds a part under a name. `gameplay.yml` and plugins turn it on and off for each world.
- A part puts systems into a world with `World.AddSystem`. A system gets its turns within the time that a tick has left. A world where the part is off has no system for it, so it costs nothing.
- `server.RegisterGenerator` adds a kind of world.

A new part appears in `Server.gameplay_names` by itself, so the plugin API doesn't have to change for it. The first one is `random-ticks`, for plants and the like.

## Not in version 1.0

| What | Why |
|---|---|
| Databases, web requests | They need rules for what a plugin may reach, and calls that end later. Better none than ones that have to be taken back. |
| Packets | They differ between versions of the game, which the API hides on purpose. |
| Loading while the server runs | Custom items and blocks are told to players when they join, so they can't come and go. |
