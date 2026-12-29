# CoreLight v0.6.0

Date: 2026-12-29

## Changed

- Updated BedrockData to embed the 208 vanilla files directly. The same data is available without an archive or generation step. The Windows AMD64 executable is about 62 MiB larger.
- Moved the packets, their types, and NBT to the module `github.com/CoreLightMc/BedrockProtocol`, with one file for each packet and type.
- Moved block palettes, item lists, recipes, and all other game data to the module `github.com/CoreLightMc/BedrockData`.
- Replaced three separate tables of game versions (blocks, items, and block properties) with the one in BedrockData.
- `corelight/protocol` and `corelight/nbt` remain for plugins. They contain every name they had before and use the types of the new module.
- Renamed files of `server`, `block`, `item`, and `tools/bot` after what they contain.
- The version of a client's packet format is now chosen by `protocol.Format`.

## Fixed

- Block items had the block numbers of 1.20.30 for players of 1.20.40.
- Nine items that had several numbers in versions up to 1.21.20, such as chipped anvils and ferns, were sent with a number chosen at random at each start.

## Verification

- All 254 packets were read and written in all 33 versions before and after the move, with the same result (`TestGolden` in BedrockProtocol).
- The block numbers of all versions are the same as before, and the item numbers differ only for the two fixes above.
- All Go tests and `go vet` pass with the pinned modules, except the MySQL test, which was not run.
- Bots of 24 game versions passed the scenarios for blocks, fighting, crafting, inventories, world features, small features, and plugins over RakNet, and the block scenario over NetherNet. Bots of 1.20.60 fail because of their library.
- Encoding and decoding a movement packet takes no longer than before.
- No real client was used for this version yet.
