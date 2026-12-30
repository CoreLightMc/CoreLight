# CoreLight v0.7.2

Date: 2026-12-30

## Added

- `/timings [seconds]` measures what needs the time in every world: each plugin with its events, tasks, commands and forms, each kind of entity, packets, blocks, chunks and saving. At the end there is a short report, and a file with everything in the folder `timings`. `/timings stop` ends it earlier. See [Performance](../docs/20-performance.md).

## Performance

- Without a recording, timings cost a check for nil at each part. With one, each entry takes about 0.1 µs. In the load test with 4000 entities in 8 worlds this was 1.09 to 1.22 instead of 1.02 to 1.07 used CPUs, on a computer that was also doing other things.

## Validation

- All tests of the server and of the packages `docs`, `world`, `network` and `cpus` pass, except the one for MySQL, which was skipped because it needs a database. `go vet` has no complaints.
- New tests: time within other parts, crashes, plugins' events, tasks, commands and async work, several worlds at the same time, a world that hangs, and one that is closed during a recording.
- Bots of 24 game versions, from 1.20.70 to 1.26.70, pass the tests for blocks, fights, entities, crafting, worlds, small things, plugins and items, and for items over NetherNet. Blocks, fights, entities, small things, plugins and items were tested while timings were taken. The bot for 1.20.60 fails as it did before, because it doesn't get the list of commands.
- The bots ran before this was put on top of v0.7.1. Afterwards all tests ran again, and the bots for blocks and plugins.
- 100 connections at the same time worked. With 160, some bots ran out of time on a computer that was busy with a game.
- Not tested: `/timings` with a real game client, and the race detector.
