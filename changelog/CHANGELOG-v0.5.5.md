# CoreLight v0.5.5

Date: 2026-12-29

## Fixed

- Corrected legacy camera preset aim-assist encoding for Bedrock protocol 766 (1.21.50).

## Changed

- Made the seeded packet decoder stress test reproducible and added focused camera-preset round-trip coverage.
- Cancel superseded CI runs on the same ref and duplicate in-progress manual builds of the same commit.
- Made cactus growth verification deterministic while retaining the normal flower chance.
- Removed unreachable fallback statements emitted by the protocol generator so Go vet can check the entire module.
- Reorganized project guides and translated all documentation into English.

## Verification

- Verified all 63 guide code blocks: no unintended snippet changes.
- The complete Go test suite passed locally after the protocol fix. The added deterministic cactus regression passed five repetitions, protocol tests passed again, and full Go vet passed.
- The final full local and GitHub Actions test runs are the merge gate for this development version.
