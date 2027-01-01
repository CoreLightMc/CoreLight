# CoreLight v0.8.8

Date: 2027-01-01

This version only fixes mistakes. Most of them lost or doubled items.

## Fixed

- A changed client could double the contents of a shulker box: it exchanged a full box for an empty one in the middle of the request that dyes it. Now what is made must have the data of the box that was used up.
- A straw bed that was broken with silk touch dropped two beds.
- A furnace or a brewing stand made something out of an item that a plugin had taken out during `FurnaceBurnEvent`, `FurnaceSmeltEvent` or `BrewItemEvent`.
- Items of a plugin that isn't loaded at the moment were deleted when a player tried to take them out of an item frame, a jukebox, a lectern or a chiseled bookshelf, or put something else into their slot of a chest. Now they stay there until the plugin is back.
- Stacks of more than 255 items, which only plugins can make, were cut when they were saved.
- Dyeing or washing a stack of leather armour in a cauldron gave the whole stack again for each item. Only plugins can make such stacks.

## Validation

- New test `TestChaos`: two players with changed clients send random requests, click, break, place, drop, die, leave and come back, and after every step all items are counted, also those within other items. 60 runs of 20,000 steps each found no difference. The same test finds the doubled shulker box in v0.8.7.
- New test `TestBlocksComeBackOnce`: 1,225 kinds of blocks were placed and removed in eight ways. It found the straw bed.
- New test `TestTravellingWithThings`: eight players go between three worlds, leave and come back with open chests and things in their hands, all at the same time. After one minute and a restart all items were there, twice.
- Each fix has a test that fails without it, except the one for the chiseled bookshelf.
- A crash in the work of a test now fails the test. Three old tests had stopped halfway without anybody noticing; they are repaired and pass.
- All 16 other packages and `go vet` pass. Of the 167 server tests 164 passed and the two for MySQL were skipped, because they need a database. `TestSystemsShareTheTick`, which measures time, failed while the computer was busy with other tests, and passed three times when it ran alone.
- The race detector wasn't used because it needs a C compiler, and nothing was tried with real clients.

## Known limits

- If a chest with items of a missing plugin is broken, those items are lost.
- The random test doesn't use anvils, enchanting tables, looms, smithing tables and cartography tables. Their code was only read again.
