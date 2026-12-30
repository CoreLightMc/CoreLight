# CoreLight v0.7.1

Date: 2026-12-30

## Added

- Startup reports the supported versions, default game mode, loaded worlds, plugins, bound RakNet endpoints, NetherNet configuration, Query availability and resident process memory.
- The status command shows five-second and one-minute tick rates, tick load and durations, process and heap memory, CPU usage, network rates, threads, goroutines and world counts.

## Changed

- Console records use a compact time and category on every line. ANSI colours are optional. The file log keeps the date and millisecond precision without colours.

## Fixed

- The Windows launcher no longer prints a hard-coded connection port. Readiness is logged from the running server loop after listener setup.

## Performance

- Process and transport samples are published once per second outside the tick loops. Each loop retains a bounded history of completion times and durations. Percentiles are calculated on demand outside the meter lock.

## Validation

- Built and ran the Windows server on loopback with RakNet alone and with NetherNet enabled. Checked startup, status, file timestamps and graceful shutdown.
- Ran the Go test suite, compatibility check and vet. The Windows race detector could not run without a C compiler.
