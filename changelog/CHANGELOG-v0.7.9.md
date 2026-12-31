# CoreLight v0.7.9

Date: 2026-12-31

## Added

- Crossbows load plain arrows or offhand firework rockets. Charged items survive inventory changes and saves. Quick Charge, Piercing and Multishot are supported.
- Wind charges apply knockback, interact with supported blocks and protect the thrower from the extra height of a wind jump.
- Mace smash attacks use fall distance. Density, Breach and Wind Burst modify combat.
- Added player potion effects for Wind Charged, Weaving, Oozing, Infested and Freezing.

## Compatibility

- Boat and raft items retain their existing registry entries without new vehicle mechanics. Arrow variants retain their protocol data without new potion effects, cauldron conversion or crossbow loading.
- Legacy clients receive a substitute actor and sound for wind charges.

## Validation

- Regression coverage includes ammunition selection, charging, cancellation, firework impact, wind jumps, mace damage and excluded mechanics.
