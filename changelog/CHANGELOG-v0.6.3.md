# CoreLight v0.6.3

Date: 2026-12-30

## Changed

- Chunks, `level.dat`, maps, and the files of players are written in the background. The writes of a world keep their order, and only the newest content of a player's file is written if several are waiting.
- Players' files are read before the login goes on, outside the server's loop. A player who comes back before their file is written gets the new content from memory.
- Saving a world uses at most 10 ms of a tick; what is left follows in the next ticks. Worlds no longer save in the same tick at intervals.
- If the disk is slow, at most 512 chunks of a world wait for it. The others stay in the world until it's their turn.
- Several chunks are read or made at the same time, for one world as well.

## Fixed

- A world no longer waits for the disk when many reads or writes are queued.
- A chunk that several players needed was read or made once for each of them.
- A crash while a chunk was read or made stopped the whole server. It's now shown as an empty chunk and never saved over the old one.

## Performance

Before and after, on Windows with an i3-1315U:

- Saving 50 players and 2025 changed chunks held up the world for 152 ms with 1 CPU and 121 ms with 8, and now for 6 and 7 ms.
- 24 players who come to the same new land have all chunks after 2.4 s instead of 3.6 s (1 CPU), and those who each come to other land after 2.5 s instead of 5.1 s (8 CPUs).

## Verification

- All Go tests of `server` and `world` pass, except the MySQL test, which was not run. New tests cover a disk that hangs, content that changes while it's being saved, and players who leave and come back at once.
