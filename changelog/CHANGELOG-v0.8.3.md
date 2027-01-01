# CoreLight v0.8.3

Date: 2027-01-01

## Added

- `/timings` shows how long a world stood still because another world was using the same WebAssembly plugin. Such a plugin does one thing at a time, so worlds take turns in it. Each world has a line `waiting: for plugin …`, and a list near the end of the file says for each plugin how long all worlds waited, and which world waited for which when it took the longest. Waits of a millisecond or more are also in the short report.
- `server.Spot.Waits` and `server.Spot.Name` for packages that run plugins.

## Changed

- Waiting for another world no longer counts as time of the plugin in the timings. Before, a plugin that was slow in one world also looked slow in the worlds that waited for it.

## Validation

- `TestWaiting` runs a server with two worlds and a plugin that is busy for 150 ms in one of them, and looks for the waits of the other one in the report. `TestTryEnter` checks that the right world is named, also if it's in another plugin that the first one waits for.
- All tests and `go vet` pass. `TestCalls` of the package `wasm` passed the limit of one second for a call once, while all packages were tested at the same time; alone it passed every time, like in the version before. The tests for MySQL were skipped because they need a database, and the race detector wasn't used because it needs a C compiler.
- A call into a plugin that is free costs the same as before: 2.7 to 2.9 µs for a call to a plugin's own function through the server, and 0.35 to 0.37 µs for a small question, on an i3-1315U.
- It hasn't been tried on a server with real players yet.
