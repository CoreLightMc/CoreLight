# CoreLight v0.8.9

Date: 2027-01-01

This version finishes the search for mistakes of v0.8.8: the tables, chests with items of a missing plugin, and broken packets.

## Fixed

- A changed client could use what an enchanting table offers for one item on another one: it exchanged them in the middle of the request. So things got enchantments that the table never offers for them, also things that can't be enchanted or already were. Now an offer is only good for the item it was made for.
- Items of a plugin that isn't loaded at the moment were lost when the chest, furnace, jukebox, lectern or item frame they were in was broken, burned or blown up. Now they stay in the world's files at that place, where nobody sees them, and lie there as dropped items when the chunk is loaded with the plugin again. They don't disappear after five minutes.

## Validation

- New test `TestChaosTables`: a player with a changed client works at an anvil, enchanting table, grindstone, smithing table, loom, cartography table and stonecutter, with right requests and with right ones that have something else in the middle. After each request everything is counted. 12 runs of 30,000 requests found nothing that became more. Mistakes that were put into the anvil, the smithing table and the loom on purpose were found.
- New test `TestChaosPackets`: a player sends strange and broken packets of every kind that the server acts on. About 360,000 of them for six versions of the game, from 1.20.0 on, caused no crash, no packet took longer than two seconds, and no diamonds appeared.
- `TestOfferIsForOneItem` and `TestUnknownItemsOutliveTheirBlock` fail without the fixes.
- Of the 171 server tests 169 passed and the two for MySQL were skipped, because they need a database. `go vet` passes.
- All 16 other packages pass, except that `TestLandscape` of the simulated players failed once while the computer was busy with all other tests: they were counted inside a wall 43 times, where 20 are allowed. Afterwards it passed eight times with this version and eight times with the code of v0.8.8.
- The race detector wasn't used because it needs a C compiler, and nothing was tried with real clients.
