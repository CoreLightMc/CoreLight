# CoreLight contributor and agent rules

These rules apply throughout this repository, including code, tests, documentation and releases. For plugin API usage, read [AI.md](AI.md) and the [concurrency guide](docs/04-loops.md).

## Engineering

- Write clean, idiomatic, maintainable Go. Use meaningful English identifiers, comments, diagnostics and log messages. Keep existing user-facing translations where supported.
- Prefer simple, efficient code and small, focused changes. Avoid unnecessary allocations, copying, reflection, polling and per-tick work; bound queues, caches and task lifetimes. Measure hot-path improvements instead of making unsupported performance claims.
- Preserve existing features and public API compatibility. Do not remove functionality or change behavior outside the task. Document intentional breaking changes.
- Preserve the native multi-version protocol range. Test affected older and newer clients; use version-aware serializers and mappings. Packets live in the BedrockProtocol module and game data in BedrockData; change them there and pin the new commit in `go.mod`. Never hand-edit generated code or data (`protocol/protocol.go`, `nbt/nbt.go`, the generated files of both modules); update their generators and regenerate.
- Maintain the multi-threaded per-world architecture. Access world, player, entity and inventory state only from its owning loop; dispatch through `World.Do`, `Player.Do`, or `Server.Do`. Do not block one loop waiting for another. Protect shared state and release locks before invoking server APIs.
- Run slow I/O, database calls and HTTP work outside game loops with `Async` or `AsyncFor`. Clean up tasks, goroutines, references and connections on disconnect, world unload and shutdown.
- Treat client input as untrusted; validate packets and inventory transactions. Never weaken authentication or permissions to fix a bug. Never commit credentials, keys, player data or production configuration.

## Verification

- Format modified Go files with `gofmt`. Run `go test ./...`, `go vet ./...`, and relevant `go test -race` checks when supported by the environment.
- Add focused regression tests for bug fixes and changed behavior. Exercise applicable bot scenarios and verify real-client behavior where possible; report tests that could not be run.
- Keep documentation, examples and tests in sync with the actual implementation. Never invent API methods or claim an unverified feature or benchmark.

## Versioning and releases

CoreLight uses three numeric components: `MAJOR.MINOR.PATCH`, with MINOR and PATCH each limited to 0–9. Increment PATCH for the next ordinary versioned code change; carry to MINOR after 9 and reset PATCH to 0. After MINOR 9 and PATCH 9, carry to MAJOR and reset both.

Examples: `0.0.8 -> 0.0.9 -> 0.1.0`; `0.5.9 -> 0.6.0`; `0.9.9 -> 1.0.0`. Never create `0.0.10` or `0.10.0`. An intentionally planned major/minor version may advance that component early and reset the lower components.

- For each versioned code change, update the `Version` constant in `server/server.go` and maintain the corresponding changelog. Build artifact names must reflect that exact software version.
- Maintain exactly one English changelog file for each distinct software version (including development versions): `changelog/CHANGELOG-vX.Y.Z.md`. Include the version date, Added/Changed/Fixed/Performance sections as applicable, and meaningful validation notes. Record actual changes only; do not leave empty sections or claim tests that were not performed.
- Documentation-only maintenance does not automatically bump the software version or create a new release.
- Until the repository owner explicitly declares CoreLight ready for release, do not create any new GitHub Release (including drafts or prereleases) or Git tag. Preserve historical releases, tags, binaries and release notes untouched.
- Development binaries are distributed only through the manually dispatched GitHub Actions Build workflow (`workflow_dispatch`). Do not add automatic build triggers or release/tag publication steps. Linux and Windows AMD64 artifacts must have a one-day retention (`retention-days: 1`).
- The Test workflow must run automatically on every branch push and pull request; do not gate it on a manual build or release. Workflows use read-only repository permissions unless the owner explicitly authorizes a different policy.

## Logging and commits

- All new or revised log messages, errors intended for developers, commit subjects and bodies, pull request titles/descriptions and changelogs must be in English.
- Use structured logging via the existing logger; choose appropriate severity and include useful context without secrets or noisy per-tick/per-packet logging.
- Prefer concise, descriptive commit messages (for example, `fix(network): preserve legacy protocol compatibility` and `perf(world): reduce chunk allocation`). Keep each commit focused; never bundle unrelated edits.
- Keep `LICENSE` and `NOTICE.md` intact, respect upstream attribution, and follow the repository owner's instructions before publishing or deploying.
