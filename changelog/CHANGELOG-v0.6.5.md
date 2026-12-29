# CoreLight v0.6.5

Date: 2026-12-30

## Added

- The log warns, at most once in a minute for each world, when work for it had to wait for more than 3 seconds.

## Changed

- The list of players who see a chunk is kept until it changes. Before, it was made again for every entity in every tick.
- A connection's writer is woken once for all that is queued, and not again for each packet.
- The warning about a slow tick names the world.

## Performance

- One world with 100 walking players and 2000 mobs that never rest, on Windows with an i3-1315U: a tick takes about 12.5 ms instead of 18, and 5 seconds need 130 MB of memory instead of 690.

## Not changed on purpose

- One world still uses one CPU at a time. In the world above, only the movement of entities could be calculated side by side without changing the order of events. It's 16% of a tick, so even with any number of CPUs a tick could be at most 1.2 times as fast, and plugins would lose the rule that a world belongs to one loop.

## Verification

- All Go tests of `server` and `network` pass, except the MySQL test, which was not run.
