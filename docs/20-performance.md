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

## Why one world is not split

In a world with 100 walking players and 2000 moving mobs, only the movement of entities could be calculated in parallel without changing the order of events. It was 16% of a tick, so a tick could become at most 1.2 times as fast, with any number of CPUs. Splitting a world into regions would allow more, but events that affect two regions (explosions, projectiles, players who hit each other) would need locks or delays, and plugins could no longer rely on "one world, one loop". Use several worlds for areas that are independent of each other.

## Measuring

`TestScale` puts a server under artificial load without a network. It is not part of the normal tests.

```sh
SCALE=all go test ./server -run TestScale -v
SCALE=mixed,crowded GOMAXPROCS=2 go test ./server -run TestScale -v
```

`GOMAXPROCS` limits Go. To limit the whole process, use `taskset -c 0,1` on Linux or `start /affinity 3` on Windows. Always compare two versions on the same computer, in turns, and more than once: other programs and the temperature of the CPU change the results. The loads show which version is better, not how many players a server can hold.
