# 20. Performance

[Guide index](GUIDE.md)

CoreLight works with one CPU and fits itself to the CPUs and the memory that there are. More CPUs help when several worlds are busy, when many new chunks are needed, or when plugins calculate a lot. They do not make a single full world faster, because each world uses one CPU at a time.

## Settings

```yaml
performance:
  cpu: auto
  memory: auto
  workers:
    chunks: auto
    calculations: auto
    files: auto
  queues:
    async: auto
    chunk-writes: auto
    slow-player: auto
    slow-players: auto
```

| Key | Meaning | `auto` |
|---|---|---|
| `cpu` | How many logical CPUs may work at the same time, for everything together. | Up to 4, within CPU affinity and container quotas. |
| `memory` | Soft memory budget, such as `2048M`, `2G` or `50%` of total memory. At least 256M. | Half of the memory available at startup, from 256M to 2G, including in containers. When free memory is unknown, the calculation uses total memory. |
| `workers.chunks` | How many chunks are generated and encoded at the same time | Three quarters of the CPUs, at least 2 |
| `workers.calculations` | How many calculations of plugins (`Compute`) run at the same time | Half of the CPUs, at least 1 |
| `workers.files` | How many files are read and written at the same time | As many as CPUs, from 2 to 8 |
| `queues.async` | How much `Async` work runs at the same time | 1024 |
| `queues.chunk-writes` | How many chunks of a world may wait for the disk | 512 |
| `queues.slow-player`, `queues.slow-players` | How much may wait for one player who is too slow, and for all of them together | 64M and 512M, or less if the memory limit is below 4G |

Workers do not reserve CPUs. Chunks and calculations share `cpu` with the worlds, and ticks go first, so eight workers on one CPU are safe, only useless. The log shows the result at startup. Leave everything at `auto` unless a measurement on your server shows that another value is better.

With `auto`, an explicit `GOMAXPROCS` or `GOMEMLIMIT` takes precedence over the respective default. Go can use more operating system threads than the number of CPUs performing work. The executable checks available memory and, on Linux, remaining process and thread slots before plugin preparation and crash monitoring. If it detects less than 256 MiB available or fewer than five free slots, it explains the shortage and exits before opening the game port. The checks cannot predict a later spike in usage.

### When memory runs out

Go collects garbage in time to stay below the limit. What is really in use depends mostly on how many different chunks players see. The server looks at it every second:

| In use | What happens |
|---|---|
| 70% of the limit | Chunks that nobody sees leave the memory after 2 seconds instead of 30 |
| 80% | Players see half as far, but at least 4 chunks |
| 90% | Players see at most 4 chunks far, and only operators can join |

Each step ends when the use is 10% lower, after at least 20 seconds. Changes are always saved, and nobody is disconnected. The limit is no guarantee: if the players and plugins need more even so, the server uses more.

At 90% the server also writes `crashes/memory-….txt`: which parts of the program have the memory, the worlds, and the players. Send this file along when you report a problem with memory. If the computer itself has almost nothing left, `errors.log` warns of that too, because the system may end the server then. If that happens, the next start says so.

## Reading `/status`

Chat and console use the same report. White labels separate aqua values. TPS is green from 18, yellow below 18 and red below 15. The percentage is tick load, not process CPU usage.

| Value | Meaning |
|---|---|
| Current TPS / Average TPS | Completed ticks per second over 5 and 60 seconds respectively, capped at 20. A new loop uses the time since it started. Each window shows the slowest sampled loop, breaking ties by tick load. |
| Percentage after TPS | Time spent executing those ticks divided by elapsed time, excluding work between ticks. |
| Tick time | Mean and nearest-rank p99 of that minute's tick durations. World lines use the shorter window. |
| CPU | Process CPU time divided by elapsed time and the configured logical CPU budget. |
| Network | Game transport payload sent and received per second, excluding transport headers and retransmissions. Rates need two samples, about one second apart. |
| Memory | Resident process memory, Go heap objects including uncollected objects, and virtual address space. Missing counters show N/A. |
| OS threads / Goroutines | Process threads and Go tasks, counted separately. |
| World | Players, loaded chunks, chunks selected for random ticks, and non-player entities. |
| ticks late | How much too late the worst tick of the last 5 seconds began |
| work waited | The longest time that something given to `Do` had to wait |

Console output uses local time. Each line in `server.log` includes the date and milliseconds without terminal colours. Set `NO_COLOR` to disable colours or `FORCE_COLOR=1` for an ANSI-aware panel. A dumb terminal stays plain.

Plugins can read the original five-second loop statistics with `w.Stats()` and `s.Stats()`:

```go
if st := w.Stats(); st.TPS < 18 {
	ctx.Log.Warn("this world is slow", "world", w.Name(), "tps", st.TPS, "tick", st.Tick, "waiting", st.Queue)
}
```

`s.Memory()` returns the memory in use and the limit in bytes.

## Timings: what needs the time

`/status` tells which world is slow. `/timings` tells why. It needs the permission `corelight.command.timings`, which operators have, and also works in the console.

| Command | What it does |
|---|---|
| `/timings` | Measures for 60 seconds |
| `/timings 300` | Measures for 300 seconds; up to 3600 |
| `/timings stop` | Ends it early and shows the result |

Measure while the server is as busy as when it's slow. At the end you get a short report, and everything is in a file such as `timings/2026-12-30_19-07-54.txt` in the server's folder:

```
World world: 20.0 TPS, 31.4% busy, 1200 ticks, 5.90 ms on average, 14.20 ms at most, 0 longer than 50 ms
     Time   ms/tick      Calls   Average ms   Longest ms   Part
   18.20%     9.100      24000       0.4550       12.300   plugin Shop: event PlayerMoveEvent
    6.10%     3.050     360000       0.0102        0.900   entities: minecraft:zombie
```

- Each world has its own table, the busiest first. A world has 50 ms for a tick, so all parts together should stay well below 100%.
- **Time** is how long the world was occupied with this part. What ran within it counts for itself: a plugin's event isn't in the time of the packet that caused it.
- **Longest** is the longest single call. If it's more than about 20 ms, everyone in that world can feel it, even if the average is small.
- At the end of the file are the sums of all plugins, and the work outside the loops, such as `Async` and chunks. That doesn't hold up a world; for a database, much of it is waiting.

| Part | Meaning |
|---|---|
| `plugin Shop: event …`, `task`, `async task`, `command /…`, `form`, … | Code of this plugin. `async task` in a world is what is done with the result. |
| `packets: …` | What players do. `PlayerAuthInputPacket` is walking and looking. |
| `players: ticks`, `players: sending movements` | Hunger, effects and the like; telling players where the others are |
| `entities: …` | Each kind of entity |
| `blocks: …`, `systems: …` | Water, sand, furnaces, growing plants |
| `chunks: …`, `saving: …` | Loading, sending and saving the land |
| `chunks: needed at once, so the world waited for the disk` | A plugin or command wants a block where nothing is loaded |
| `waiting: for plugin …` | The world stood still because another one was using this WebAssembly plugin |
| `other: …` | What isn't listed on its own |

Worlds take turns in a WebAssembly plugin. If any had to wait, a list near the end of the file shows for how long, and which world waited for which when it took the longest:

```
Waiting for plugins that another world was using, in all loops together
     Total ms      Calls   Average ms   Longest ms   Plugin
      478.977          4      119.744      120.479   slow (the longest: World arena waited for World home)
```

What kept the plugin busy is in the table of the other world: look there for the lines of this plugin with a high **Longest**. Waits of less than a millisecond are normal and don't matter. Plugins that are built into the server don't take turns, so they aren't in this list; what they wait for with locks of their own counts as their time.

What the network does, such as compressing and encrypting, runs outside the loops and isn't measured. Times are real time, so they are too long if other programs take the CPU away. On Windows the clock goes in steps of about half a millisecond, so single short calls show 0 there; over many calls the sum is still about right. Measuring costs about 0.1 µs for each call in the list, and some more for events that a plugin calls itself with `server.Call`; without it, the server only checks that nobody is measuring. `SCALE_TIMINGS=1` lets `TestScale` measure all the time, to see the difference.


## Fake players

A server without players has nothing to measure. The plugin in `tools/fakeplayers` brings some in. Copy that folder into the folder `plugins` of the server and restart it. Operators and the console can use:

| Command | Meaning |
|---|---|
| `/fake add 20` | 20 fake players come to you, a few each second |
| `/fake add 20 explorer` | All of them do one thing: `player` (a bit of everything), `walker`, `explorer`, `miner`, `builder`, `fighter`, `social` or `afk` |
| `/fake add 20 miner lobby` | They start in the world `lobby` |
| `/fake do fighter` | All fake players do something else from now on |
| `/fake come` | All of them come to you |
| `/fake list` | How many there are, where, and how much is sent to them |
| `/fake remove 5`, `/fake remove all` | The newest five leave, or all |

A useful test is `/fake add 50`, then `/timings 60` when all have joined. In the report, the server's work for them is in the same lines as for real players. What the fake players themselves need is in the lines of the plugin `FakePlayers` and, for calling each of them in every tick, in the server's own loop. Real players don't cause that, so the server can take a few more of them than the test shows. The network itself isn't part of the test.

They dig and build for real, but every block comes back after a minute and when the server stops. If the server crashes, it doesn't, so use a world that may change. They count for `max-players`, and other plugins take them for real players. Everything else is in `plugin_data/FakePlayers/config.yml`.

## Finding the cause

Take timings first; they name the part. These are the usual cases:


| What you see | Likely cause |
|---|---|
| One world is slow, and the others are fine | Too much in this world: entities, or a plugin that does too much in one callback |
| `waiting: for plugin …` is high | The plugin is slow in another world; the list of waits at the end of the file names it |
| All worlds are late, but their ticks are short | There are not enough CPUs, or another program uses them |
| `a tick took very long` in the log | A callback in this loop is slow: a database, a file, or a long calculation. Use `AsyncFor` or `Compute`. |
| `work has to wait for very long` in the log | More work arrives for this world than it can do |
| `the connection is too slow` | A player did not receive data fast enough and was disconnected |

## How the CPUs are shared

- Each world and the server have one loop each. Their data belongs to that loop, so game code needs no locks.
- As many loops and calculations work at the same time as there are CPUs. If more want to work, the one whose tick has been due the longest goes first. Chunks and `Compute` come after ticks that are due, but after waiting for 50 ms they count as much as a tick, so that they always go on.
- Whoever keeps a CPU for more than 20 ms while others wait goes on, but another one may start as well. No world can block the others.
- Files are read and written by separate workers. The writes of one world keep their order. What can't be written, for example because the disk is full, stays in memory and is tried again, a few files at a time; the log and `/status` say so. Files of players and of plugins may each take 1/64 of the memory limit, from 16 to 64 MiB. After that nobody new can join until the disk works, but those who are there are kept. When the disk of a world was full and has room again, its database is opened again by itself. When the server stops, it waits as long as the disk gets on, and gives up when nothing was written for 10 seconds.
- `Async` work that waits is nearly free. While the CPUs are busy, only a little new `Async` work is started.
- Queues have limits, which are in the settings above. When too many chunks wait for the disk or too much `Async` work runs, the rest waits where it is. Only players whose connection is too slow are disconnected.

## Many players in one world

When 500 players see each other, there are 250,000 movements to send in every tick. CoreLight keeps this small:

- Movements are collected per chunk. At the end of the tick, each chunk's movements are encoded and compressed once per game version, and everyone near gets the same bytes in one batch.
- Movements up to 3 chunks away are sent in every tick, up to 7 chunks away in every second, and farther away in every fourth; the client fills the steps in between. If a player gets more than `moves-per-tick` on average, these distances shrink in two steps. The last position is always sent.
- When a player begins to run, sneak or eat, those who see it are told only what has changed. Somebody who begins to see the player gets everything.
- What a new player needs to know about the others, which is mostly their skins, is prepared once for all who join at that time.
- Things that look for players, such as dropped items and projectiles, look only near them.

A plugin that handles `PacketSendEvent` turns off that movements and lists are prepared once for all, because it wants to see each packet. Avoid that event on a full server.

## Why one world is not split

In a world with 100 walking players and 2000 moving mobs, only the movement of entities could be calculated in parallel without changing the order of events. It was 16% of a tick, so a tick could become at most 1.2 times as fast, with any number of CPUs. Splitting a world into regions would allow more, but events that affect two regions (explosions, projectiles, players who hit each other) would need locks or delays, and plugins could no longer rely on "one world, one loop". Use several worlds for areas that are independent of each other.

## Measuring

`square-500` and `city-500` are 500 players in one world, close together and spread over a town. [The changelog of v0.6.7](../changelog/CHANGELOG-v0.6.7.md) has their results.

`TestScale` puts a server under artificial load without a network. It is not part of the normal tests.

```sh
SCALE=all go test ./server -run TestScale -v
SCALE=mixed,crowded GOMAXPROCS=2 go test ./server -run TestScale -v
```

`GOMAXPROCS` limits Go. To limit the whole process, use `taskset -c 0,1` on Linux or `start /affinity 3` on Windows. Always compare two versions on the same computer, in turns, and more than once: other programs and the temperature of the CPU change the results. The loads show which version is better, not how many players a server can hold.

### Real connections

160 bots of four game versions in one flat world, over RakNet on the same computer (Windows, 8 CPUs, one run each): v0.6.6 kept 20 TPS with the world 14 to 15% busy, v0.6.9 kept 20 TPS with 2 to 4%. The bots needed CPU time of their own, and there was no real network in between. 500 real connections have not been measured yet.

### Results of v0.6.6

Before (v0.6.0) and after, on a shared Linux server with a Xeon E5-2667 v4, at the lowest priority on 1, 2, 4 and 8 logical CPUs. Each cell has the ticks per second of the slowest world and the longest gap between two ticks in 99% of cases. All values are the averages of two runs, except in the last three rows, which were measured once.

| Load | CPUs | Before | After |
|---|---|---|---|
| Plugins that calculate all the time in `Async` | 1 | 1.6, 1308 ms | 20.0, 82 ms |
| | 2 | 14.4, 352 ms | 20.0, 62 ms |
| | 4 | 10.4, 282 ms | 17.9, 114 ms |
| | 8 | 18.0, 152 ms | 20.0, 101 ms |
| 16 worlds with 24000 mobs each | 1 | 2.9, 662 ms | 2.9, 418 ms |
| | 2 | 5.5, 405 ms | 6.0, 225 ms |
| | 4 | 10.7, 216 ms | 10.8, 124 ms |
| | 8 | 19.3, 102 ms | 20.0, 78 ms |
| Mobs, new land, saving, and calculations together | 1 | 17.7, 143 ms | 18.4, 158 ms |
| | 2 | 19.8, 102 ms | 20.0, 103 ms |
| | 4 | 19.9, 77 ms | 20.0, 85 ms |
| | 8 | 20.0, 53 ms | 20.0, 63 ms |
| Too much work for one world through `Do` | 1 | 0.6, 1405 ms | 20.0, 56 ms |
| The world stands still while 50 players and 2025 chunks are saved | 1 | 185 ms | 6.5 ms |
| 24 players come to different new land: time until all have it | 8 | more than 6.5 s | 3.3 s |

What this shows:

- More CPUs were not needed for most of the gain: it comes from the order of the work.
- The number of mobs that fit on a CPU is the same as before. Only the gaps became shorter.
- With four or more CPUs that are not busy, the mixed load has gaps that are up to 10 ms longer than before.
- Calculations get less CPU time than before when there are few CPUs, because ticks go first.
