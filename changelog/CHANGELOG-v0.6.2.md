# CoreLight v0.6.2

Date: 2026-12-30

## Added

- `performance.cpu` in `server.yml` sets how many logical CPUs the server uses. `auto`, the default, takes all that the system allows: the affinity of the process and the quotas of all containers around it. Each start logs the number and where it comes from.

## Changed

- With a container quota of 1 CPU or less, the server uses 1 CPU. Go alone would use 2 and then be stopped by the container for part of the time.
- When more worlds are busy than there are CPUs, the world whose tick is due the longest goes first. A world that keeps its place for more than 20 ms while others wait goes on, but no longer keeps them out, so worlds can't block each other.

## Performance

- 16 worlds that need far more than there is (24000 mobs each), before and after, on Windows with an i3-1315U: the longest gaps between ticks (99th percentile) went from 495 to 290 ms with 1 CPU and from 321 to 147 ms with 2 CPUs. The average number of ticks stayed the same.

## Verification

- All Go tests of `server` and `cpus` pass, except the MySQL test, which was not run.
- The quota detection was tested with sample files for cgroup v1 and v2, not in a real container.
