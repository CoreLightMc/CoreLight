# CoreLight v0.7.8

Date: 2026-12-31

## Changed

- Chat and console now share status colours and thresholds. Chat uses native Bedrock formatting.
- Version commands distinguish supported Bedrock versions from the active protocol selection and report the runtime, platform and clean source revision when available.
- The core sends standard yellow join and leave messages. Plugins can still replace or suppress them through events. Removed the bundled Welcome plugin, including its greeting, title and info menu. Existing plugin data is left alone.
- Added distinct console categories for logins, joins, departures, chat, commands, version information and shutdown. The final goodbye is purple on colour terminals.

## Fixed

- Joining and leaving no longer duplicate chat announcements in the console. A disconnect before joining is logged separately.

## Validation

- Regression coverage checks chat packets for simulated players, event replacement and suppression, version aliases, restricted protocol selection, terminal colours and plain output.
