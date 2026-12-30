# CoreLight v0.6.7

Date: 2026-12-30

## Added

- `moves-per-tick` in `server.yml`: how many movements per tick a player gets on average before those that are farther away are sent less often. The default is 150.
- The loads `square-500`, `city-500` and `city-200` of `TestScale`: many players in one world, with everything done for sending but the network itself.

## Changed

- Movements of players and entities are collected per chunk and sent once at the end of the tick, instead of one packet per movement and viewer. They are encoded and compressed once per game version for everyone who sees the chunk.
- Movements up to 3 chunks away are sent in every tick, up to 7 chunks away in every second, and farther away in every fourth. In a crowd the near distances become smaller. The last position is always sent.
- Everything that a tick sends to a player goes out as one batch.
- While a plugin handles `PacketSendEvent`, movements are sent one by one in every tick, as before.

## Performance

500 players in one world who all move, simulated on a laptop with 8 logical CPUs. The players are part of the same process, and nothing is sent over a network. Ticks per second, and the average time that a tick took:

| Load | CPUs | v0.6.6 | v0.6.7 |
|---|---|---|---|
| All see each other | 1 | 8.2, 107 ms | 20.0, 2.4 ms |
| | 4 | 17.2, 56 ms | 20.0, 2.4 ms |
| | 8 | 11.2, 84 ms | 20.0, 2.8 ms |
| Spread over a town, each sees 43 | 1 | 20.0, 12 ms | 20.0, 4.0 ms |
| | 4 | 20.0, 28 ms | 20.0, 4.8 ms |
| | 8 | 20.0, 35 ms | 20.0, 4.8 ms |

- A part of the gain in the crowd comes from sending movements that are farther away less often.
- Dropped items, experience orbs and projectiles look only at players near them.

## Verification

- All Go tests pass, except the MySQL test, which was not run.
- A new test lets 60 clients of four versions walk, teleport, hide, and change game modes, and checks that everyone sees everyone exactly where they are in the end. Another one reads batches that were put together out of compressed parts.
- The results are from single runs. They were not measured with real clients or over a network.
