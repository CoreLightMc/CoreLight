# CoreLight v0.8.2

Date: 2027-01-01

## Fixed

- Closed worlds stayed in memory until the server stopped, with their chunks and entities. Servers that open and close a world for every game needed more and more memory.
- Tasks of `ctx.LaterFor` and `ctx.EveryFor` are dropped when their player leaves or their world is closed. They already didn't run any more, but kept the player or world in memory until they were due.
- A player whose game crashed or lost its connection stood in the world for up to half a minute on RakNet, because go-raknet waits longer the more packets get no answer. Now the player leaves, with the reason `timed out`, after 10 seconds in which nothing came from the client. Every client answers twice a second, also on a loading screen.
- A player leaves the world as soon as the server closes the connection. Before, RakNet could hold this up for some seconds.
- At most 100 forms of a player wait for an answer. A client that never answers could make the server keep all of them.

## Added

- `network.Conn.WhenEnded` calls a function when a connection is closed.

## Validation

- `TestNothingIsKept` has players and worlds come and go, with tasks that are due much later, and looks whether anything of them stays in memory. Without the fixes all of them stay. `TestVanishedClient` pulls the cable of one client and lets another one only be quiet; `TestForms` also has a client that never answers.
- In a longer run, 8 rounds with a new world and 8 players each, with chests, mobs, arrows, menus and timings: the memory in use stayed at 36.3 MB and the number of goroutines was the same after each round. Without the fixes, all 8 worlds and 64 players were still there at the end.
- Over a real RakNet connection, 12 bots at a time joined and left. Those whose program had ended without a goodbye were gone after 10 seconds, where it had been 24 to 33.
- All tests and `go vet` pass. The tests for MySQL were skipped because they need a database, and the race detector wasn't used because it needs a C compiler.
- No real client has tried this version yet.
