# 21. Architecture

[Guide index](GUIDE.md)

This page is for people who work on CoreLight itself: who owns which data, where new parts of the game belong, and why it is built this way. Plugins only need [Loops](04-loops.md).

## The layers

| Layer | Knows | Does not know |
|---|---|---|
| `network/` | Connections, versions, batches, compression | Worlds and the game |
| `world/` | Chunks in memory and on the disk | Players, entities, rules |
| `block/`, `item/`, `effect/` | What blocks, items and effects are | Where they are |
| `server/`, core | Loops, players, entities, who sees what, saving, resources | What a mob wants or when a plant grows |
| `server/`, systems | One part of the game each | Each other |
| Plugins | The public API | Packets, except in the packet events |
| `wasm/` | Running WebAssembly modules within limits | The game |
| `pluginapi/` | The definition of the plugin API, manifests and versions | How the server does it |
| `pluginhost/` | Plugins on one side, the public API of `server/` on the other | The core's insides |
| `pluginbuild/`, `sdk/` | How a plugin is built and written | The server |

## Who owns the data

- Everything in a world (blocks, entities, the players in it) belongs to the world's loop. Nothing else reads or changes it. The tests check this.
- When items go between a player and a chunk, or from chunk to chunk, this is noted (`exchange` and `join` in `server/together.go`). Whoever is saved takes the others along in the same tick, so a killed process leaves no item twice or nowhere. They are written in one batch into the database of the world, with a note of what each player has; the player's own file follows, and then the note is removed (`server/journal.go`). Notes that are still there when a world is opened are newer than the files, and are brought back. New ways to move items need the same note.
- Work outside a loop gets a copy that nobody changes: a clone of a chunk to save or encode it, or an `Area` to look at blocks. Its result comes back through `Do` and must be checked, because the world has gone on.
- Between loops there are only messages. No loop waits for another one.

## A tick of a world

1. All connections of the world are held back.
2. Players, saving, entities, furnaces, scheduled blocks.
3. Systems, with a limit on their time.
4. The movements of the tick, per chunk ([Performance](20-performance.md)).
5. The connections are released, and each player gets one batch.

## Resources

All limits come from `performance` in `corelight.yml`. New work belongs to one of these, and never gets goroutines of its own without a limit:

| Kind of work | Where |
|---|---|
| Short and part of the game | The world's loop |
| Part of the game that can wait for the next tick | A system |
| Calculations | `Compute`, or the pools in `server/pool.go`. They share the CPUs with the worlds; ticks go first. |
| Waiting for something | `Async`, `AsyncFor` |
| Files of the server | `s.disk`; the writes of a world keep their order. Files that must not get lost go through `internal/keep`, which tries again until they are written. |

## When the program ends

A program that crashed can't tell about it any more, so a second, tiny copy of it (`crash/`) watches the server through a pipe. Go writes its crash output into `cache/crash.txt`, and the server notes its state in `cache/running.json` every 5 seconds and keeps that file locked. When the pipe closes without a clean end, the watcher explains the cause and writes the report. If the watcher was ended as well, the next start does it. The lock also keeps a second server out of the same folder.

Inside of the server, `guard` in `server/watchdog.go` runs outside of all loops and looks at them from there. Every piece of work of a loop must be between `begin` and `rest`, so that it can see one that doesn't end. What to do about known errors is in `internal/advice`.

## Systems

A system (`server/system.go`) is a part of the game that a world runs besides its core. Growing plants are the first one. The thinking of mobs, natural spawning and farming can be others. A system

- has its turn in the world's loop, every tick or less often, and may use everything there;
- asks `more()` before each small piece of work, stops when it says no, and goes on from there in the next tick. All systems together get what is left of the first half of the tick, and each at least a millisecond. Too much work makes plants grow later, but not the ticks longer;
- is told about every entity that comes into the world, also from the disk, and keeps its own data about those it cares for;
- can be added to one world and not to another. A world without a system does not do anything for it.

`World.AddSystem` adds one. A part of the game that owners should be able to turn off is registered with `server.RegisterGameplay`: it gets a line in `gameplay.yml`, `/timings` shows its time, and it adds its systems in the worlds where it's on. New kinds of worlds are registered with `server.RegisterGenerator`.

`TestMobsCouldThink` in `server/system_test.go` is a complete small example. It exists only in the test: zombies look for a way around a wall outside the loop, walk it, and look again when a block is in the way.

Systems are open to plugins that are built into the server. They aren't part of the [plugin API](api/guide.md), whose promises are stricter; it only has the switches.

## Where future parts belong

| Part | What is there | What it still needs |
|---|---|---|
| Thinking of mobs, finding ways | Systems, `Area`, `SetMotion`, collisions | The behaviours, and which mob has which |
| Natural spawning | Systems, light, `SpawnMob` with its event | The rules, and limits per world |
| Farming | Random ticks as a system, `Schedule`, bone meal, events | More plants; what a block does is still chosen in `step` and `RandomTick`, and should become a table when plugins add to it |
| Own blocks, items and recipes | Registration for all versions | - |
| Physics | One place for all entities (`fly`), scheduled blocks | Pushing entities apart |
| Plugins | The [plugin API](api/design.md), and plugins that are compiled in | Databases and web requests in the plugin API |

## Why one world is one loop

The aim is at least 500 players in one world at 20 ticks per second. Measurements decided how to get there. With 500 players who all see each other, 63% of the CPU time went into packing the same movements again for each viewer, and most of the tick into handing them out. Splitting the world would have spread that work over more CPUs; sending it once per chunk took it away. In this artificial load, a tick with 500 players now takes a few milliseconds, also with one CPU. It has not been measured with 500 real players.

What is left in the loop is mostly the order of events, which regions would have to give up or lock. If a world with real players shows that the loop is full again, the movement of entities is the part that could be calculated in parallel first: it only reads blocks and its own entity.
