# CoreLight v0.9.1

Date: 2027-01-02

## Fixed

- End crystals now explode from their centre so the pedestal no longer shields nearby players and blocks from the entire blast.
- Teleports use the client movement tick and reject stale input before it changes player state. For unloaded destinations, the server prioritises the surrounding chunks and waits up to 60 ticks before sending the position. World transfers keep early dimension replies and avoid intermediate position resets.
- Placing a block keeps the remaining stack's ID. Correctly predicted consumption needs no slot refresh. A count correction can update a known stack without first showing an empty hand.
- A completed mining action survives a stop notification through the next tick. The final prediction must still match the block and pass reach, progress, game mode and plugin checks. Aborting discards the action.
- Repeated simulation ticks while holding a crossbow can complete a draw without firing or starting another one.
- The launcher checks available memory and Linux cgroup process limits before starting the server. The crash monitor recognises thread failures and detects a stalled crash report even when Windows caches the file size.

## Changed

- Automatic CPU parallelism is capped at four logical CPUs within system and container limits. The automatic Go memory budget uses half of available memory at startup, with a 256 MiB floor and 2 GiB ceiling. Explicit settings remain available. See [Performance](../docs/20-performance.md).

## Validation

- `go test -p 3 ./...` and `go vet ./...` passed on Windows amd64 with Go 1.26.0.
- Regression tests cover crystals on obsidian and bedrock, placement counts and IDs, reordered mining input, held crossbow use, stale movement and early dimension replies.
- The Windows subprocess test simulates a thread failure while a UDP socket is bound and verifies that the same port can be bound after the monitor terminates the stalled child.
- Local RakNet bot sessions on protocol 2259 passed blocks, items, combat and respawn, entities including ender pearls, and multi-world travel. The bot used the core's pinned compression dependency in a temporary module file.
- Built Windows and Linux amd64 executables. No graphical Bedrock client or Linux runtime was used. Race testing was unavailable because the Windows environment lacked a C compiler.
