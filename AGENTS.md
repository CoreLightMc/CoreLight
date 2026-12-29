# CoreLight contributor and agent rules

These rules apply throughout this repository, including code, tests, documentation and releases. For plugin API usage, read [AI.md](AI.md) and the [concurrency guide](docs/04-loops.md).

## Engineering

- Write clean, idiomatic, maintainable Go. Use meaningful English identifiers, comments, diagnostics and log messages. Keep existing user-facing translations where supported.
- Prefer simple, efficient code and small, focused changes. Avoid unnecessary allocations, copying, reflection, polling and per-tick work; bound queues, caches and task lifetimes. Measure hot-path improvements instead of making unsupported performance claims.
- Preserve existing features and public API compatibility. Do not remove functionality or change behavior outside the task. Document intentional breaking changes.
- Preserve the native multi-version protocol range. Test affected older and newer clients; use version-aware serializers and mappings. Never hand-edit generated `protocol/*_gen.go` or `gamedata/gamedata.zip`; update their generators and regenerate.
- Maintain the multi-threaded per-world architecture. Access world, player, entity and inventory state only from its owning loop; dispatch through `World.Do`, `Player.Do`, or `Server.Do`. Do not block one loop waiting for another. Protect shared state and release locks before invoking server APIs.
- Run slow I/O, database calls and HTTP work outside game loops with `Async` or `AsyncFor`. Clean up tasks, goroutines, references and connections on disconnect, world unload and shutdown.
- Treat client input as untrusted; validate packets and inventory transactions. Never weaken authentication or permissions to fix a bug. Never commit credentials, keys, player data or production configuration.

## Verification

- Format modified Go files with `gofmt`. Run `go test ./...`, `go vet ./...`, and relevant `go test -race` checks when supported by the environment.
- Add focused regression tests for bug fixes and changed behavior. Exercise applicable bot scenarios and verify real-client behavior where possible; report tests that could not be run.
- Keep documentation, examples and tests in sync with the actual implementation. Never invent API methods or claim an unverified feature or benchmark.

## Versioning and releases

CoreLight uses three numeric components: `MAJOR.MINOR.PATCH`, with MINOR and PATCH each limited to 0–9. Increment PATCH for the next ordinary release; carry to MINOR after 9 and reset PATCH to 0. After MINOR 9 and PATCH 9, carry to MAJOR and reset both.

Examples: `0.0.8 -> 0.0.9 -> 0.1.0`; `0.5.9 -> 0.6.0`; `0.9.9 -> 1.0.0`. Never create `0.0.10` or `0.10.0`. An intentionally planned major/minor release may advance that component early and reset the lower components.

- For every authorized release, update `server/server.go` (the `Version` constant), release/tag metadata, and build artifact names consistently.
- Maintain exactly one English changelog file per released version: `changelog/CHANGELOG-vX.Y.Z.md`. Include the release date, Added/Changed/Fixed/Performance sections as applicable, and meaningful validation notes. Record actual changes only; do not leave empty sections or claim tests that were not performed.
- Documentation-only maintenance does not automatically create a new release. Do not modify historical tags, binaries or release notes without explicit authorization.

## Logging and commits

- All new or revised log messages, errors intended for developers, commit subjects and bodies, pull request titles/descriptions and changelogs must be in English.
- Use structured logging via the existing logger; choose appropriate severity and include useful context without secrets or noisy per-tick/per-packet logging.
- Prefer concise, descriptive commit messages (for example, `fix(network): preserve legacy protocol compatibility` and `perf(world): reduce chunk allocation`). Keep each commit focused; never bundle unrelated edits.
- Keep `LICENSE` and `NOTICE.md` intact, respect upstream attribution, and follow the repository owner's instructions before publishing or deploying.
