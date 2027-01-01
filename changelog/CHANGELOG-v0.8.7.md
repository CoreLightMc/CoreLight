# CoreLight v0.8.7

Date: 2027-01-01

## Fixed

- After a disk had been full once, or a write to a world had failed for another reason, nothing in this world could be saved any more until the server was restarted, even when there was room again. Now the database of the world is opened again by itself as soon as the disk has room. Until then the world can still be read.
- Players and the chunks that they have exchanged items with are written in one go. Before, they were written one after the other, and if the process was killed in between, items were there twice or gone. What a player has is noted in the world first, and brought back from there at the next start if the player's own file is older.
- A power failure can no longer leave half a player file, or a new player file with an old world. Player files and these shared writes are forced to the disk.
- Items that plugins move are covered too, if they are taken and given in the same tick: between players, chests, ender chests and the ground.

## Changed

- The folder `players` gets a small file `.id` when it's needed for the first time. It keeps the notes in a world from being used for the players of another server when the folder of the world is copied. If it's deleted, a new one is made.
- Unloading a world waits until the files of the players who were noted in it are written, for 10 seconds without progress at most.

## Performance

- Changing a slot of an inventory takes about 0.1 µs longer. Saving players takes the same time in the loop of the world as in v0.8.6. Writing 200 player files in the background took 0.8 to 0.9 s instead of 0.5 to 0.7 s, because the disk has to confirm each of them. In the load test `mixed`, where everything is saved within 8 seconds instead of 5 minutes, this took about 0.1 to 0.2 of a CPU core more.

## Validation

- A server process that saved all the time was killed 56 times at random moments, with three players who moved 192 diamonds: the number was always right. With v0.8.6 it was wrong 21 times.
- Power failures were simulated 84 times by throwing away everything in the database of the world that wasn't forced to the disk: the number was always right.
- New tests use the real database on a simulated disk that is full, looks as if it had room, and has room again. Others die between the two writes, use a world on another server, and move items like a plugin. The last ones fail without this change.
- All tests and `go vet` pass. The tests for MySQL were skipped because they need a database, and the race detector wasn't used because it needs a C compiler.
- It hasn't been tried with a real power failure, a really full disk, or real clients.

## Known limits

- Everything since the last save is still lost when the process is killed. All sides are then equally old.
- If the disk is full and the process is killed before there is room again, players and chests may differ.
- If a world is loaded only after a player has joined again, what was noted about them in it isn't used.
- A plugin that takes an item in one tick and gives it in another, or stores it itself, isn't covered. Arrows and experience aren't either.
