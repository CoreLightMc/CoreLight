# CoreLight v0.7.6

Date: 2026-12-30

## Performance

- Taking timings with `/timings` hardly slows the server down any more when plugins do much. For every event and task of a plugin the server had to find out in which loop it was, and that took longer than most of the work that it measured. Now it knows. With 600 fake players in one world and two CPUs, the server's own loop was busy for 28.0% of the time while timings were taken, and now for 1.0%; the world for 99.0%, and now for 56.6%. Without timings it was between 49% and 84% in all of these runs. Timings from before this version show too much in the parts "other" if plugins have many tasks or events.
- Calling a plugin's event or task makes no text for the log any more unless it crashes.

## Validation

- The numbers are from an i3-1315U under Windows, limited to two CPUs, one run of each version; the load without timings varied that much from one moment to the next.
- New tests make sure that the events of worlds and players and the tasks of plugins go into the timings without looking for the loop, and that a plugin's crash is in the log with its name. All tests check that the loop is the right one.
- All tests pass, except the one for MySQL, which was skipped because it needs a database.
- Bots of 24 versions over a real connection played with blocks and items as before. As before, the bot of 1.20.60 doesn't get the list of commands.
