# CoreLight v0.7.7

Date: 2026-12-31

## Fixed

- Doors, trapdoors and fence gates now send the block runtime ID for each viewer's protocol with their open and close sounds. Buttons use the block-specific press and release sounds.
- Firing a bow or trident and using a firework in creative mode no longer clear and refill every inventory. Corrections cover the hand and applicable ammunition slot, including offhand arrows and interrupted shots. Other hand-only corrections during item use also keep unrelated stack IDs intact.
- Successful block placement no longer resends unchanged neighbours that may overlap the next predicted block of a bridge. Rejected single-block placements correct the clicked and adjacent positions. Multi-block items keep wider corrections. A retry after a refusal can pass the duplicate filter and must still pass the usual placement checks.

## Validation

- Regression tests cover sound event data and inventory packets on protocols 589, 748 and 2259. Bridge tests cover both inventory transactions and player auth input, including cancellation, retry, duplicate clicks and missing support.
- Local RakNet bots on 1.26.70 passed the blocks, entities, small items and creative inventory scenarios. The test bot used the cached compression library v1.19.0 in a temporary module file. The server used its pinned dependencies.
- In a local five-block burst, the bot received 75 normal-layer block updates on v0.7.6 and 5 on v0.7.7. Updates to the position beyond the burst fell from one to zero. Both runs consumed five blocks.
- Playback, inventory rendering and bridging under real network latency still need a Bedrock client.
