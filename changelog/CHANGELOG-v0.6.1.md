# CoreLight v0.6.1

Date: 2026-12-30

## Added

- `World.Stats` and `Server.Stats` tell the real number of ticks, how late and how long they were, how long work had to wait, how much is waiting, and how many ticks were left out. `/status` shows the delays of worlds that have any.
- `TestScale` measures the server under different loads. It only runs when the environment variable `SCALE` is set.

## Changed

- `TPS` now counts the ticks that really happened. Before, it was estimated from how long ticks took, so other work and a loop that hung were not seen: a world with 0.8 ticks per second reported 20.0.
- Load now includes the work outside of ticks.

## Fixed

- Much work for a world, such as a flood of `Do`, no longer keeps its ticks waiting. Both take turns, and the order of the work stays the same.
- A player with much work waiting no longer keeps the others in the world waiting.

## Verification

- All Go tests of `server` and `network` pass, except the MySQL test, which was not run.
- With 100 ms of work arriving every 80 ms, a world did 0.0 to 3.4 ticks per second before and 20.0 now (Windows, i3-1315U, 8 logical CPUs).
