# CoreLight v0.8.1

Date: 2026-12-31

## Added

- **Plugin API 1.0** for plugins in Go and Rust that run isolated as WebAssembly. It covers players, worlds, entities, blocks, items, inventories, events, commands, permissions, tasks, forms, chest menus, files, recipes, resource packs, custom items and custom blocks, and calls between plugins. See the [guide](../docs/api/guide.md).
- The folder `plugins` takes finished `.wasm` files and folders with a `plugin.yml`. A folder with source is built at the start if it has changed.
- Manifests with versions, required and optional plugins with conditions, and permissions. Plugins with a mistake are left out with a reason; the others start.
- Limits for memory and time per plugin, under `plugins` in `corelight.yml`. A plugin that passes them or crashes starts again with fresh memory, a limited number of times.
- `corelight plugin new`, `build` and `check`. Both SDKs are inside the program, so projects are made and built without a download.
- `gameplay.yml` turns parts of the game on and off for each world. The first one is `random-ticks`. Plugins that are built into the server can add parts with `server.RegisterGameplay` and `World.AddSystem`, and kinds of worlds with `server.RegisterGenerator`.
- `server.Plugin.After` names plugins that are enabled first if they are there. `item.Add` and `block.Add` register custom content and return an error instead of ending the program.
- Sample plugins `kits` (Go) and `gems` (Rust) in `examples/plugins`.

## Changed

- The keys for checking Xbox logins are kept in `cache/xbox-keys.json` for up to 30 days, so logins can still be checked after a restart without internet. The check itself is as strict as before.
- A login with a known key no longer waits while other logins make the server fetch keys.
- `chunk-ticking.worlds` keeps working; a world that is named in `gameplay.yml` follows that file.

## Validation

- A test starts a server with a Go and a Rust plugin that do the same with every part of the API, and compares the results. It adds broken plugins of all sorts, endless loops, exits and wrong use; none of them disturbs the server or the other plugins. It passes with Rust installed, and without it on a module in the repository that stands for plugins built earlier.
- Another test builds both sample plugins and plays with them, up to buying a kit of one plugin with a gem of the other. All code in the new guides is compiled, for both languages.
- Measured in a running server on an i3-1315U: 0.4 to 1.7 µs for a call of the server from a plugin, 2 µs for a call into a plugin and back.
- All tests of the server package pass. Bots of 24 game versions from 1.20.70 to 1.26.70 joined, built and broke blocks without an error; the bot of 1.20.60 gets no command list, as before.
- The Windows program with a built-in plugin, a Go folder, a finished Rust module and a new project of each language was tried with all downloads blocked by a dead proxy.
- Without internet: on GitHub's Linux runner, in a network that has a local address and no way out, the server started within 4 seconds with plugins built from source and a finished module, kept the check of logins on, and was found and joined over the local network (`TestOffline`). The GitHub tests repeat this for every change.
- Not tried yet: a real game client, and a real Xbox login with kept keys.
