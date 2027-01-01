# CoreLight v0.8.6

Date: 2027-01-01

## Fixed

- Items are no longer there twice, or gone, when the process is killed after only one side was saved. A player who put something into a chest and left was saved at once, but the chest only with the next autosave. Now players and chunks that have exchanged items are saved in the same tick, also through others: when one player drops something and another takes it, both are saved with the chunk. This covers chests and other containers, dropped items, tridents, item frames and the like, placed blocks, items dropped at death, and going to another world.
- Items on the cursor, in the crafting grid or on a table during an autosave are saved with the player. They were missing if the process was killed afterwards.

## Performance

- Nothing is written more often because of players who don't exchange items. Noting an exchange takes about 10 ns. Saving a player with 3 chunks takes 0.2 ms of the world's time; if 200 players are connected through 100 chunks and one of them leaves, it takes 13 ms, once.
- The load tests `autosave` and `mixed` gave the same results as v0.8.5 within their variation.

## Validation

- A real server process in which three players kept moving 192 diamonds between themselves, three chests and the ground was killed at random moments. With this version the number was right after all 16 kills. With the links switched off it was wrong after 12 of 16.
- New tests start a second server from a copy of the files after every kind of save, with random exchanges, and count the items. They fail with the links switched off.
- All tests and `go vet` pass. The tests for MySQL were skipped because they need a database, and the race detector wasn't used because it needs a C compiler.
- It hasn't been tried with real clients, or with a power failure.

## Known limits

- Everything since the last save is still lost when the process is killed. Both sides are then equally old.
- Players and chunks are different files. If the process is killed in the milliseconds between the two writes, or only one of them fails, they can still differ. After a power failure the system may have written only one of them.
- Items that plugins move themselves between inventories aren't linked.
- Arrows and experience aren't linked.
