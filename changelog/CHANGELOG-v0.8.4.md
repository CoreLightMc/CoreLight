# CoreLight v0.8.4

Date: 2027-01-01

## Fixed

- Player data that can't be written, for example because the disk is full, is no longer thrown away after four tries. It stays in memory and is tried again until it works, and whoever comes back meanwhile gets the newest data. Before, a known player got old data and a new one an empty profile.
- The files of WebAssembly plugins had the same mistake, for writing and for deleting.
- `Server.UnloadWorld` gives `done` an error if `level.dat`, a chunk or a map couldn't be saved. Before, it only reported failures of closing the database. The result now also arrives if the server stops at the same moment.
- When a world is closed, what can't be written is tried again for up to 10 seconds. This includes chunks whose writing failed just before the end.
- A map that couldn't be written is written with the next saving. Before, its changes stayed unsaved until someone drew on it again.
- After a chunk couldn't be written, its biomes are written again too.

## Changed

- When the server stops, it tries for up to 10 seconds to write the last player data, and for 3 seconds per plugin. The log then names the files that are lost.
- If the data of 1000 players can't be written, nobody new can join until the disk works again, so that the memory isn't used up. A plugin with 1000 such files can't make new ones.
- The log no longer has a line for every file and chunk that can't be written. For players and plugins there is one when it begins, one every 30 seconds while it goes on, and one when everything is saved again. For a world there is one when it begins and one with every further saving.

## Validation

- New tests make writing impossible for player data, files of plugins, `level.dat` and chunks. They check that nothing newer is lost, that it's written when the disk works again, and that the failure is reported. The ones for the shared part also let many goroutines write while the disk fails now and then.
- The mistakes with player data and `UnloadWorld` were first reproduced with v0.8.3.
- The real program was stopped while `level.dat` couldn't be written. It gave up after 10 seconds with an error in the log, and when writing worked again after 2 seconds it stopped without a loss.
- All tests and `go vet` pass. The tests for MySQL were skipped because they need a database, and the race detector wasn't used because it needs a C compiler.
- It hasn't been tried with a disk that is really full, or on a server with real players.

## Known limits

- If the process is killed between two savings, what was changed since then is lost, and things that were moved between a player and a chest can be lost or doubled. This version doesn't change that.
