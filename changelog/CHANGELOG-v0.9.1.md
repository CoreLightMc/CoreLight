# CoreLight v0.9.1

Date: 2027-01-02

## Fixed

- End crystals now explode from their centre so the pedestal no longer shields nearby players and blocks from the entire blast.
- Teleports use the client movement tick and reject stale input before it changes player state. For unloaded destinations, the server prioritises the surrounding chunks and waits up to 60 ticks before sending the position. World transfers keep early dimension replies and avoid intermediate position resets.
- Placing a block keeps the remaining stack's ID. Correctly predicted consumption needs no slot refresh. A count correction can update a known stack without first showing an empty hand.
- A completed mining action survives a stop notification through the next tick. The final prediction must still match the block and pass reach, progress, game mode and plugin checks. Aborting discards the action.
- Repeated simulation ticks while holding a crossbow can complete a draw without firing or starting another one.

## Validation

- Regression tests cover crystals on obsidian and bedrock, placement counts and IDs, reordered mining input, held crossbow use, stale movement and early dimension replies.
- Local RakNet bot sessions on protocol 2259 passed blocks, items, combat and respawn, entities including ender pearls, and multi-world travel. The bot used the core's pinned compression dependency in a temporary module file.
- Built Windows and Linux amd64 executables. No graphical Bedrock client or Linux runtime was used. Race testing was unavailable because the Windows environment lacked a C compiler.
