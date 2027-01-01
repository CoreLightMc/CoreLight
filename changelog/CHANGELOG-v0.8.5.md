# CoreLight v0.8.5

Date: 2027-01-01

## Fixed

- A disk that hangs, so that writing neither works nor fails, no longer keeps the server from stopping or a world from being unloaded. When nothing at all could be written for 10 seconds, they give up and the log says what isn't saved. Plugins get 3 seconds for their files, all together instead of each.
- Players who can't be saved in time when the server stops no longer hold it up for a second each.
- A world can't be loaded again before its files are closed, also if that takes longer than unloading waited. The error says so.

## Added

- `/status` has a line about saving: what waits for the disk, for how long, and why something failed.
- The error that `Server.UnloadWorld` gives to `done` tells a disk that doesn't answer (`didn't finish in time`) from a failure. In the first case what the disk was given may still be written later.

## Changed

- Files of players and of plugins that wait for the disk have a limit in memory, each 1/64 of the server's memory limit, from 16 to 64 MiB. It counts what is waiting, what is being written and what failed. When it's reached, nobody new can join and plugins get an error for new files. Players who are there are always saved. Before, only the number of failed files had a limit, so a disk that hung could use up the memory.
- Nobody new can join either if 1000 files of players have been waiting and the oldest for more than 10 seconds.
- A plugin may take half of the limit for plugins.

## Performance

- Files that couldn't be written are tried again at most 8 at a time, each at its own time, instead of all at once. With 1000 such files, other work for the disk waited up to 4 ms instead of 418 ms, and everything was written 1.2 s after the disk worked again instead of 4.2 s. This was measured with a simulated disk that takes 1 ms per file.
- Closing a world copies at most as many chunks as may wait for the disk (512) at a time, instead of all that have changed.
- Without failures nothing has changed: the load tests `autosave` and `mixed` gave the same results as v0.8.4 within their variation.

## Validation

- New tests use a simulated clock and disks that hang, fail, are slow or come back, with several that wait at the same time. They check the time limits, the memory that is counted, that no file has to wait for ever, and that the newest content wins.
- Other tests stop a real server and unload a world while the disk hangs, and check that what the disk was given is written when it works again. Closing a big world on a slow disk saves every chunk.
- All tests and `go vet` pass. The tests for MySQL were skipped because they need a database, and the race detector wasn't used because it needs a C compiler.
- It hasn't been tried with a disk that really hangs or is full, or on a server with real players.

## Known limits

- The server can't end a write that hangs in the operating system. It only stops waiting for it. What is then only in memory is lost when the process ends.
- A file that begins to fail is tried again after 0.1 seconds, and then ever later, up to about every 30 seconds.
