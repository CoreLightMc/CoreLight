# CoreLight v0.6.9

Date: 2026-12-30

## Added

- Systems: parts of the game that a world runs besides its core, with a limit on their time in each tick. They are the place for the thinking of mobs, natural spawning and farming later. They are internal, and worlds without them do no work for them.
- `World.Area`: a picture of the blocks in a part of a world that can be used outside its loop, for example to look for a way in `Compute`.
- The guide [Architecture](../docs/21-architecture.md).

## Changed

- Growing plants and other random ticks are the first system. In a world that is too busy they wait instead of making the tick longer.

## Verification

- A test runs systems that never have enough: the world keeps 20 ticks per second, and each gets its turn.
- A test has mobs find their way around a wall outside the world's loop. This is only in the test; mobs still don't think in the game.
- All server tests pass. The MySQL test and the race detector were not run.
- Bots of 25 game versions ran the scenarios for blocks, fighting, entities, crafting, the world, small features, plugins, and inventories over RakNet, and joining and inventories over NetherNet; fighting and blocks also with one CPU. 24 versions pass. 1.20.60 fails as before, because of the bot library.
- With `protocol=766-860`, versions inside the range joined over RakNet and NetherNet, and others were refused with the message.
- 160 bots at once in one world: 20 ticks per second; see [Performance](../docs/20-performance.md).
- Not tested with a real game client.
