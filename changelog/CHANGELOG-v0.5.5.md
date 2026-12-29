# CoreLight v0.5.5

Date: 2026-12-29

## Fixed

- Corrected legacy camera preset aim-assist encoding for Bedrock protocol 766 (1.21.50).

## Changed

- Made the seeded packet decoder stress test reproducible and added focused camera-preset round-trip coverage.
- Cancel superseded CI runs on the same ref and duplicate in-progress manual builds of the same commit.

- Reorganized project guides and translated all documentation into English.

## Verification

- Protocol tests passed locally with Go 1.26.0, including the deterministic garbage decoder and camera-preset regression.
- Verified all 63 guide code blocks; changes are limited to translated prose, comments and example strings.
- Full local tests were blocked by an HTTP 403 downloading a dependency; GitHub Actions is the full-suite verification gate.
