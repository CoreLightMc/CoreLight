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

## Plugin API

The [plugin API](docs/api/guide.md) is a promise to people who have built plugins with it. [Its design](docs/api/design.md) explains the reasons for these rules.

- `pluginapi/v1.api` is the only definition. Never edit what `tools/sdkgen` makes from it (`pluginhost/api_gen.go`, `sdk/go/*_gen.go`, `sdk/rust/src/api.rs`, `docs/api/reference.md`, `docs/api/events.md`): change the definition or the generator, and run `go run ./tools/sdkgen`.
- Within a major version nothing may be removed, renamed, reordered or given another meaning. New functions, events and constants are marked with `since` and raise the minor version of the API; new fields only go to the end of a `record`. What needs more than that belongs in a new major version next to the old one.
- Both SDKs get every change at the same time. Extend `probe-go` and `probe-rust` in `pluginhost/testdata` so that the test compares their results.
- `pluginhost/testdata/probe-rust/plugin.wasm` stands for plugins that were built earlier. It must keep working. Only build it again after an intentional break before the first release, or to add coverage for a new API version.
- Nothing internal may show through: no packets, protocol numbers as a condition, pointers, or numbers that are only good for one version of the game.
- Every function that takes something from a plugin checks it. A plugin must never be able to stop the server, reach files outside its folder, or act outside the loop that owns the data.
- Starting the server and loading plugins must work without internet. Never add a download there. A missing connection must not turn off a check of logins.
- **A change of the API, an SDK, the manifest, `gameplay.yml` or any other public behaviour updates its documentation and the changelog in the same commit.** Samples in the documentation are compiled by the tests.
- Parts of the game that owners may not want are registered with `RegisterGameplay`, are off unless there's a reason, and cost nothing when they are off.
- Names, samples and public documents speak about CoreLight itself, not about other server software. Attributions in `NOTICE.md` stay.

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
