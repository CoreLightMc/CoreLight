# CoreLight v0.6.8

Date: 2026-12-30

## Added

- `sub-motd` in `server.properties`: the second line of the server list.
- `protocol` in `server.properties`: which versions of Minecraft may join. `all` is the default; a protocol number, a range such as `766-975`, `766-` for everything newer, and lists are possible. It applies to RakNet and NetherNet. Other versions see a message with the allowed ones, and the server list shows the newest allowed version.
- `performance.memory`: how much memory the server should get along with. `auto` is 90% of a container's limit or 75% of all memory. When it becomes tight, chunks that nobody sees are dropped sooner, then players see less far, and at last nobody can join until there is enough again.
- `performance.workers` has separate numbers for `chunks`, `calculations` and `files`.
- `performance.queues`: how much `Async` work runs at the same time, how many chunks wait for the disk, and how much may wait for slow players.
- `Server.Memory`, and the memory that is really in use in `/status`.
- A warning in the log for settings that don't exist, such as misspelled ones.

## Changed

- `server.yml` is `corelight.yml` now. An existing `server.yml` is taken over at the first start: all values and comments stay, new settings are added, and the old file is kept as `server.yml.old`. If the merged file did not mean exactly the same, the old content would be used as it is.
- `sub-motd` and `protocol` are added at the end of an existing `server.properties`.
- A single number for `performance.workers` still works and means `chunks`.
- `performance.cpu` can no longer be more than a container's limit allows.
- The limits for slow players are lower than 64 MB and 512 MB if there is less than 4 GB of memory.
- `/status` showed what the program had ever taken from the system. Now it shows what is in use.

## Fixed

- `TestGate` waited forever if the computer was too busy.

## Verification

- All Go tests pass, except the MySQL test, which was not run.
- With `protocol=766-860`, bots of the 10 versions in this range joined over RakNet, and 15 others were refused with the message. Over NetherNet, 1.26.60 was refused as well; an allowed version was not tried there.
- The limits of containers are tested with copies of the files that Linux uses for them, not in a real container.
- No real game client was used.
