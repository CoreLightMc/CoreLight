# CoreLight v0.7.4

Date: 2026-12-30

## Performance

- New chunks of `normal` and `nether` worlds are made much faster. In the benchmark a chunk of a normal world took 0.7 ms instead of 5.4 ms. The land is the same as before, block for block.
- Making a chunk ready for players takes about half the time (0.10 ms instead of 0.21 ms), because its kinds of blocks are counted faster.
- Making, encoding and saving new chunks together needed 6.3 s instead of 11.9 to 13.3 s of CPU time for 3000 chunks. Most of what is left is the database, which was not changed.
- Chunks that nobody sees any more leave the memory spread over the ticks of a second, not all in one tick.

## Validation

- Fingerprints of all blocks and biomes in 486 chunks of each of five worlds (three normal, two Nether) are the same as with v0.7.3. A smaller version of this comparison is a test now.
- All tests pass, except the one for MySQL, which was skipped because it needs a database.
- Bots of 24 versions played in a flat and in a new normal world. As before, the bot of 1.20.60 doesn't get the list of commands.
- The times are from an i3-1315U under Windows that was also doing other things. Not tested: the real game client, and the time of the Nether by itself.
