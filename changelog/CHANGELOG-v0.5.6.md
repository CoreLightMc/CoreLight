# CoreLight v0.5.6

Date: 2026-12-29

## Added

- Added the `examples/furniture` plugin: custom blocks with Blockbench models, several looks, a translucent window, a trampoline, and a present.
- Extended the `-plugins` bot scenario to place and use the furniture blocks.

## Verification

- The `-plugins` bot scenario passed over RakNet and NetherNet for every tested game version except 1.20.60, where the bot library does not receive the command list.
- With `xbox-auth=on`, bots of every tested version without an Xbox sign-in were refused.
- The models have not yet been checked in a real client.
