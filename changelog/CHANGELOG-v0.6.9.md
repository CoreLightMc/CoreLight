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
