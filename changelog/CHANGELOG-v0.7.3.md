# CoreLight v0.7.3

Date: 2026-12-30

## Added

- Plugins can be put into the folder `plugins` of the server. After a restart the server builds itself with them; Go must be installed for that, but neither the project's source nor an Internet connection is needed. When nothing has changed, nothing is built. See [Installation](../docs/01-start.md).
- When a plugin can't be built or loaded, the console names it with the file and the line, and the server starts with the plugins as they were the last time that all of them worked, or else without the broken ones.
- `tools/bundle` builds the program with its source at the end. `start.bat` and the Build workflow use it. The program gets about 9 MB larger.

## Changed

- Every start creates the folder `plugins` in the server's folder if it doesn't exist. Plugins in `plugins/local` of the source work as before.

## Validation

- All tests pass, except the one for MySQL, which was skipped because it needs a database. New tests build a small stand-in server with plugins that are new, changed, broken, crashing, dependent on each other and removed.
- On Windows, a plugin was put into the folder of a real server: the first start took 26 seconds longer, the next one was as fast as without plugins. Bots of 1.21.50 and 1.26.20 used its command.
- Not tested: a start with plugins on Linux, where only the build was checked, the Build workflow, and the real game client.
