# CoreLight v0.9.0

Date: 2027-01-02

When something goes wrong, the log now says what it was and what to do, even if the server was ended so suddenly that it couldn't say anything itself. And permissions can be given without a plugin.

## Added

- If the server ends without being stopped, `errors.log` and the console say why: a crash and the plugin it came from, no memory left, ended by the system for lack of memory, ended from outside, or a restart of the computer. They also say when the last sign of life was, how many players were online, and how much memory was used. The whole report is in the folder `crashes`. A second, tiny copy of the program waits for that; if it was ended as well, the next start tells.
- `errors.log`: only the warnings and errors. Common ones come with a line `What to do`, such as a full disk, a port in use, wrong settings, missing rights, a damaged world, and MySQL or Redis that can't be reached.
- When a world or the server is stuck for 10 seconds, the log says where, in which code and because of which plugin. If a plugin keeps the server from stopping, the worlds are saved meanwhile.
- When the memory is nearly used up, `crashes/memory-….txt` lists what has it. The log also warns when the computer or container has almost no memory left, or the disk almost no space.
- The command `/permission` and the file `permissions.yml`: give and take permissions for single players, operators or everyone. They outlast restarts. `/permission check` says why somebody has a permission.
- `corelight.command.<name>.other` for `gamemode`, `give`, `clear`, `tp`, `spawnpoint`, `kill`, `effect`, `enchant` and `xp`: whether a player may use the command on others too. Whoever has the command also has this, unless it's taken away.
- For plugins that are built into the server: `server.AsParent`, `Server.Permissions`, `Server.StopBecause` and `Server.Stopping`.

## Changed

- The permissions of the commands are called `corelight.command.<name>`. The old names with `pocketmine.command.` still work everywhere.
- Who lacks the permission for a command is told so, instead of `Unknown command`.
- The log says who or what stopped the server.
- A second server doesn't start in a folder where one is running.
- Crashes are written with one line for each function. A problem that repeats is written a few times and then counted, and a log file is put aside when it has 20 MB, also while the server runs.
- When the terminal is closed on Linux, the server stops properly.

## Fixed

- If a part of what a world had saved last was damaged on the disk, it was left out without a word. Now the log says so.
- The whole server could crash if a world was saved while a map, `/seed` or another world asked for its settings.
- After a power failure, `level.dat` could be empty, and the world didn't open.
- The lists of operators, white list and bans could be empty after a power failure. Now they are on the disk before the old ones are replaced, and only those that changed are written.
- Lists and settings that an editor had saved with a byte order mark weren't read correctly.
- Errors of commands that don't begin with a Latin letter, such as those of plugins in Persian, were shown with a broken first letter.
- `/op` and `/deop` said that it was done even if the file couldn't be written.

## Validation

- `go test ./...` on Windows: everything passes; two tests need MySQL and were skipped. `go vet ./...` and the compatibility check are clean.
- Race detector on Linux, for the first time: it found the crash while saving mentioned above and an old record of movements that two worlds looked at; after the fixes, the tests of the server have no data race.
- Real servers on Windows and Linux: killed, killed together with the copy that waits, ended by the system at a memory limit, stopped by a signal and by closing the terminal. On Windows also crashes and endless loops in a plugin, a port in use, wrong settings, damaged worlds, and a second server in the same folder.
- Random actions of changed clients for several minutes each: no items appeared or were lost.
- Bots on several versions in nine scenarios. The bot for 1.20.60 doesn't work, as before.
- Not tried: a real full disk and a real power failure (only simulated in tests), and the game client itself.
