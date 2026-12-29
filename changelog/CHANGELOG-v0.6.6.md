# CoreLight v0.6.6

Date: 2026-12-30

## Added

- The guide [Performance](../docs/20-performance.md): settings, reading `/status`, finding what is slow, how CPUs are shared, and measuring. The other guides and `AI.md` describe `Compute`, `Stats`, and the order of work.

## Changed

- All players whose connections don't keep up may have at most 512 MB waiting together. Before, there was only the limit of 64 MB for each. When it's reached, slow players are disconnected; only what a player has waiting beyond 4 MB counts.
- The 64 MB of a player now include what is being written. Before, up to twice as much could be kept.

## Verification

- All Go tests pass with all CPUs, except the MySQL test, which was not run. The tests of `server` also pass with 1 and 2 CPUs; one new test had assumed that a worker starts at once and was corrected.
- Queueing a packet takes as long as before (13 to 14 ns).
- Bots of 24 game versions pass building and the small features over RakNet and inventories over NetherNet. With v0.6.5 they also passed the other scenarios (fighting, crafting, the world, plugins). Several scenarios ran while the server was limited to 1 CPU. 1.20.60 fails because of the bot library. No real game client was used.
