# CoreLight v0.5.5

Date: 2026-12-29

## Fixed

- Fixed stacked falling blocks sometimes dropping as items when the upper block moved before its support landed in the same tick.
- Corrected legacy camera preset aim-assist encoding for Bedrock protocol 766 (1.21.50).

## Changed

- Made the seeded packet decoder stress test reproducible and added focused camera-preset round-trip coverage.
- Cancel superseded CI runs on the same ref and duplicate in-progress manual builds of the same commit.
- Made cactus growth verification deterministic while retaining the normal flower chance.
- Removed unreachable fallback statements emitted by the protocol generator so Go vet can check the entire module.
- Reorganized project guides and translated all documentation into English.

- Make NetherNet loopback login and RakNet malformed-client tests deterministic; preserve production networking and per-IP blocking, with a healthy-client handshake after all 40 bad clients.

## Verification

- Verified all 63 guide code blocks: no unintended snippet changes.
- The complete Go test suite passed locally after the protocol fix. The added deterministic cactus regression passed five repetitions, protocol tests passed again, and full Go vet passed.
- The complete suite and vet passed locally after the cactus/generator fixes. The NetherNet login and malformed-client regressions each passed five repetitions, with full vet passing again.
- The final full local and GitHub Actions test runs are the merge gate for this development version.
