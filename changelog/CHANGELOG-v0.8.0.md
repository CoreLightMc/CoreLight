# CoreLight v0.8.0

Date: 2026-12-31

## Performance

- In `tools/fakeplayers`, the search for a way takes a fraction of the time and 4 allocations instead of about 170. It finds the same ways: 3000 of them were compared.
- When a player begins to run, sneak, swim or eat, those who see it are told only what has changed, not all of about 20 properties. Such packets were about 60% of the small data that is compressed for each player alone. Players who begin to see somebody still get everything, and a player's own client does so every time, because it changes some of it by itself and must be corrected.
- What a player who joins needs to know about the others, which is mostly their skins, is prepared once for each game version instead of once for everyone who joins. It's kept only until the next garbage collection.
- Connections don't keep their buffers for writing any more, which could be up to 2 MB each after joining. They take one while they write.

| Without → with these changes, two CPUs | 250 fake players | 495 fake players |
|---|---|---|
| Memory in use | 442–490 → 190–226 MB | 934–946 → 334–336 MB |
| CPU time while all join | 15.8–18.3 → 12.0–13.7 s | 46.5–48.0 → 26.8–29.6 s |
| Memory allocated while all join | 7.1–7.4 → 3.3–3.7 GB | 22.2–22.4 → 6.9–7.0 GB |

Sending only changes, switched on and off in turns within the same run: with 250 players 89% → 81% and 93% → 77% of one CPU and 18.7 → 15.3 and 19.1 → 15.5 MB/s; with 400 players 159% → 142% and 163% → 142% and 41.1 → 35.4 and 37.8 → 37.1 MB/s.

## Changed

- For plugins with `PacketSendEvent`: a player who joins gets one `PlayerListPacket` for each player instead of one with all of them, and `SetActorDataPacket` may have only some of a player's properties when it goes to others.

## Fixed

- The plugin `tools/fakeplayers` 1.1.0 no longer leaves a block behind when a fake player goes while it breaks one that another fake player has placed. Blocks of real players stay. The server itself isn't changed by this.

## Validation

- For the fix of `tools/fakeplayers`, a new test interrupts the breaking. It fails without the fix. The test of all behaviours, which had failed now and then, passed eight times out of eight.
- The numbers were measured when the changes were made on top of v0.7.6, and not again on top of v0.7.9. They are from an i3-1315U under Windows, limited to two CPUs, with fake players in one normal world and other programs open. With 495 players both versions used nearly all of the two CPUs, so the load of these runs says nothing about the CPU use. The network itself isn't part of it.
- A new test changes a player at random 3000 times while others come, go and have their own names for the player, and compares what each client was told with what is true. Others make sure that the own client is corrected and that the entry of the list is prepared once, follows a new name and doesn't stay in memory.
- Leaving small parts uncompressed was tried as well. Together with the first change it didn't reliably save CPU and took slightly more bandwidth, so it isn't in this version.
- Behind a WaterdogPE proxy, also on top of v0.7.6: 32 bots ran, sneaked, left, came back and changed servers, and in 992 pairs nobody saw a wrong property, name, list entry or skin. Two servers behind one proxy at the same time needed 1.31 → 1.16 s and 3.28 → 2.56 s of CPU time in 20 s. Bots of ten versions from 1.21.90 to 1.26.30 played through the proxy.
- All tests pass, except the one for MySQL, which was skipped because it needs a database.
- Bots of 24 versions over a real connection played with blocks and items as before. As before, the bot of 1.20.60 doesn't get the list of commands. No real client has tried this version yet.
