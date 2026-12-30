# CoreLight v0.7.0

Date: 2026-12-30

## Fixed

- The ground of flat worlds disappeared. Such a chunk isn't saved as long as it can be made again, but when only an entity such as a dropped item or an arrow was in it, the chunk was saved without its blocks and was empty after the next loading. Now a chunk that isn't on the disk yet is always written whole.
- Chunks that older versions saved without their ground get it back when they are loaded, together with the entities in them. The log mentions each of them. A chunk in which someone has placed or broken a block since then can't be told from one that was dug out, and stays as it is.
- Chunks in an older format of the game are written whole when only their entities or tiles have changed. Before, they were marked as today's format although their blocks and biomes were still in the old one.

## Changed

- `memory: auto` takes at most 4 GB on a computer without a container limit, instead of 75% of all memory, because other programs run there as well. A value in `corelight.yml` still holds as it is.

## Verification

- A new test drops an item on the ground of a flat world, restarts the server and looks at the ground. It fails with v0.6.9.
- A new test follows a player who is up to 300 blocks away with a view distance of 20 chunks: the client gets the player and all movements. Up to which distance the game draws other players is up to the game.
- Two worlds damaged by v0.6.9 were loaded from a copy: 17 chunks got their ground back at the first start, and none needed it at the second.
- All unit tests pass; the one for MySQL was skipped, because it needs a database. Bots of 24 game versions from 1.20.70 on pass the scenarios for building, fighting, entities, crafting, the world, small features, plugins and inventories over RakNet, and inventories over NetherNet. The bot of 1.20.60 fails as before: it doesn't get to see the server's list of commands.
- Bots of four versions changed between two flat worlds every two seconds. The bot itself was wrong in one case there: it forgot where its first change of world leads. That is fixed in `tools/bot`.
- Not tested: the real game client, the race detector, a real container.
