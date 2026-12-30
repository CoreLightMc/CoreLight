# CoreLight v0.7.5

Date: 2026-12-30

## Added

- `Server.Simulate` lets a plugin play a client, for tests with many players. The server encodes, compresses and encrypts everything as for a real player, but nothing goes over the network, so nobody can join this way from outside. Such players can't use the name of an operator, and nothing about them is saved. `Player.Simulated` tells them apart.
- The plugin `tools/fakeplayers`: fake players that walk, explore, dig, build, fight, chat, rest, die, leave and come back like people do, with the command `/fake`. The blocks that they change are put back. It isn't part of the server; copy its folder into the server's `plugins` to use it.
- `World.Loaded` tells whether a chunk is in memory.

## Validation

- Simulated players of every supported version joined, walked, went to another world and left in a test.
- The plugin has tests for each behaviour, for the speed of walking, sprinting, sneaking and jumping, for several worlds, and for putting back every block.
- The plugin was also built from the `plugins` folder of a temporary server with a normal world. With 80 fake players the server kept 20.0 TPS for the 25 seconds of the timings; the world was busy for 25% of the time, 6% of it for the plugin itself. This was on an i3-1315U under Windows.
- All tests pass, except the one for MySQL, which was skipped because it needs a database. The test of saving with a slow disk failed once while six groups of tests ran at the same time, and passed five times out of five by itself.
- Bots of 24 versions over a real connection played with blocks and items as before. As before, the bot of 1.20.60 doesn't get the list of commands.
- Not tested: the look of the fake players in the real game.
