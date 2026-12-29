# CoreLight v0.6.4

Date: 2026-12-30

## Added

- `Compute` for calculations of plugins. As many run at the same time as the CPUs allow, and the ticks of worlds go first.
- `performance.workers` in `server.yml` sets how many chunks are made and encoded at the same time.

## Changed

- Making and encoding chunks and `Compute` share the CPUs with the worlds: a tick that is due goes first, and work that has waited for 50 ms is as important as a tick, so that neither can keep the other out.
- `Async` no longer starts everything at once. Up to 1024 pieces of work that wait for something run side by side, but while the CPUs are busy only a few start. Work that waits for a long time starts anyway.
- Planned tasks are kept in the order in which they are due, so tasks that aren't due cost nothing. Cancelled tasks are forgotten early.

## Fixed

- With one or two CPUs, long calculations in `Async` could stop the ticks almost completely.
- With one CPU, making chunks side by side caused pauses of several hundred milliseconds. Go gives each goroutine up to 10 ms in turn, so a tick had to wait for all of them, several times.
- A chunk was encoded once for each player who needed it at the same time, instead of once for each version.
- A chunk that changed faster than it could be encoded never reached the player.

## Performance

Before (v0.6.0) and after, on Windows with an i3-1315U:

- 64 plugin calculations that never pause, with 1 CPU: the slowest world went from 0.4 to 17.2 ticks per second.
- Four worlds with 3000 mobs each, 12 players who come to new land, saving, and four calculations, with 1 CPU: from 9.0 to about 18.8 ticks per second.
- 2000 pieces of `Async` work that wait 20 ms each take 0.2 s instead of 0.03 s until all are done, because they no longer start all at once.
- 8 workers with 1 CPU: 16 ticks per second and pauses of 279 to 369 ms without the shared order, 20 and 102 to 105 ms with it.

## Verification

- All Go tests of `server` pass, except the MySQL test, which was not run.
