# 20. Performance

[Guide index](GUIDE.md)

CoreLight works with one CPU. More CPUs help when several worlds are busy, when many new chunks are needed, or when plugins calculate a lot. They do not make a single full world faster, because each world uses one CPU at a time.

## Settings

```yaml
performance:
  cpu: auto
  workers: auto
```

| Key | Meaning |
|---|---|
| `cpu` | How many logical CPUs may work at the same time. `auto` takes all that the system or the container allows. Set a number to leave CPUs for other programs on the machine. |
| `workers` | How many chunks are generated and encoded at the same time. `auto` is three quarters of the CPUs, at least 2. |

The log shows the result at startup, for example `CPUs use=8 because of="all CPUs that the system allows" workers=6`. Leave both at `auto` unless a measurement on your server shows that another value is better.

## Reading `/status`

| Value | Meaning |
|---|---|
| TPS | The ticks that really happened per second, up to 20 |
| busy | How much of the time the world was working, including waiting for a free CPU. Near 100% there is no reserve left. |
| ticks late | How much too late the worst tick of the last 5 seconds began |
| ticks long | The longest tick |
| work waited | The longest time that something given to `Do` had to wait |

In a plugin, `w.Stats()` and `s.Stats()` return the same values:

```go
if st := w.Stats(); st.TPS < 18 {
	ctx.Log.Warn("this world is slow", "world", w.Name(), "tps", st.TPS, "tick", st.Tick, "waiting", st.Queue)
}
```

## Finding the cause

| What you see | Likely cause |
|---|---|
| One world is slow, and the others are fine | Too much in this world: entities, or a plugin that does too much in one callback |
| All worlds are late, but their ticks are short | There are not enough CPUs, or another program uses them |
| `a tick took very long` in the log | A callback in this loop is slow: a database, a file, or a long calculation. Use `AsyncFor` or `Compute`. |
| `work has to wait for very long` in the log | More work arrives for this world than it can do |
| `the connection is too slow` | A player did not receive data fast enough and was disconnected |

## How the CPUs are shared

- Each world and the server have one loop each. Their data belongs to that loop, so game code needs no locks.
- As many loops and calculations work at the same time as there are CPUs. If more want to work, the one whose tick has been due the longest goes first. Chunks and `Compute` come after ticks that are due, but after waiting for 50 ms they count as much as a tick, so that they always go on.
- Whoever keeps a CPU for more than 20 ms while others wait goes on, but another one may start as well. No world can block the others.
- Files are read and written by separate workers. The writes of one world keep their order.
- `Async` work that waits is nearly free. While the CPUs are busy, only a little new `Async` work is started.
- Queues have limits: 512 unwritten chunks per world, 1024 running pieces of `Async` work, 64 MB per slow player, and 512 MB for all slow players together.

## Many players in one world

When 500 players see each other, there are 250,000 movements to send in every tick. CoreLight keeps this small:

- Movements are collected per chunk. At the end of the tick, each chunk's movements are encoded and compressed once per game version, and everyone near gets the same bytes in one batch.
- Movements up to 3 chunks away are sent in every tick, up to 7 chunks away in every second, and farther away in every fourth; the client fills the steps in between. If a player gets more than `moves-per-tick` on average, these distances shrink in two steps. The last position is always sent.
- Things that look for players, such as dropped items and projectiles, look only near them.

A plugin that handles `PacketSendEvent` turns the first two off, because it wants to see each packet. Avoid that event on a full server.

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
