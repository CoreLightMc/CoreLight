# Building and loading plugins

[Plugin API guide](guide.md)

## The folder `plugins`

The server takes from there:

| What | Is |
|---|---|
| `name.wasm` | A finished plugin with its manifest inside, as the build tool makes it |
| `name/` with `plugin.yml` | A folder plugin: a manifest and the module `plugin.wasm`, or source with `build:` |
| `name/` with Go files but no such manifest | A [plugin that is built into the server](../03-plugin.md) |

Names that begin with `.` or `_` are left out, which is a quick way to turn a plugin off. `disabled-plugins` in `corelight.yml` does the same by the plugin's name. Changes need a restart.

## `plugin.yml`

```yaml
name: kits                # letters, digits, _ and -; also the name of the folder in plugin_data
version: 1.2.0
api: "1.0"                # the version of the plugin API that it needs
build: go                 # go or rust; leave it out if the module is finished
description: Kits for new players
authors: [Ada]
website: https://example.com
main: plugin.wasm         # the module, if it has another name
depends:                  # these must be there and are enabled first
  economy: ">=2.0, <3.0"
optional: [chat]          # these are enabled first if they are there
permissions:
  kits.admin:
    description: Change kits in the game
    default: operators    # operators, everyone or nobody
```

`name`, `version` and `api` are required. An unknown key is an error, so that a typo doesn't go unnoticed. Conditions for versions are `>=`, `>`, `<=`, `<` and `=`, separated by commas; a list of names accepts every version. Dependencies can be plugins of either kind.

If something is missing, has the wrong version or depends on itself in a circle, the plugin is left out with an error that names the reason. The others start as usual.

## Building

```sh
corelight plugin new go <name>      # a new project; or: new rust <name>
corelight plugin build [folder]     # makes plugin.wasm
corelight plugin check <file>       # whether this server can run a .wasm file
```

The tool calls the compiler, puts the manifest into the module and checks that this server has all functions that the plugin uses. You can work with two kinds of folders:

- A project from `plugin new` has `go.mod` or `Cargo.toml` and a copy of the SDK in `sdk/`. Editors understand it, and you can add libraries.
- A folder with only `plugin.yml` and the code works too: `main.go`, or `src/lib.rs`. The tool adds the rest while it builds.

The same works by hand. For Go: `GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o plugin.wasm .`; for Rust: `cargo build --release --target wasm32-unknown-unknown`. Such a module has no manifest inside and needs `plugin.yml` next to it.

If a folder in `plugins` has `build:`, the server compares the source with the one that its `plugin.wasm` was made from, and builds it again if they differ. If that fails and there is an older module, the log shows the error and the older one is used. A module that you have made by hand is never replaced.

> Building runs the compiler, and with Rust also build scripts, with the rights of the server. Only build source that you trust. A finished module can't do such things: it only reaches what the API offers.

## Servers without internet

Starting never downloads anything. The program has both SDKs inside, compilers run in offline mode when the server starts, and compiled plugins are kept in `cache/wasm`. What must be prepared while there is a connection:

| Plugin | On the server |
|---|---|
| `.wasm`, or a folder with `plugin.wasm` | nothing |
| Go source without libraries | Go, installed or unpacked into the server's folder as `go/` |
| Rust source without libraries | Rust with the target `wasm32-unknown-unknown`, installed or unpacked as `rust/` |
| Source with libraries | also the libraries: run `go mod vendor` or `cargo vendor` in the folder, or build once while online |

The simplest way is to build elsewhere and copy the `.wasm` file.

`TestOffline` in `pluginbuild` checks this: the server starts and builds plugins from source in a network that has a local address but no way out, with the check of logins on, and is found and joined there. The project's GitHub tests run it that way for every change.

Players log in with Xbox Live, for which the server needs Microsoft's public keys. It keeps the last ones on the disk. Without them it still starts and runs all plugins, but players whose login can't be checked aren't let in: a missing connection never turns the check off. See [networking](../17-network.md).

## Limits

```yaml
plugins:
  memory: 128M        # for each plugin
  call-ms: 1000       # for one event, command or task
  start-seconds: 30   # for Load, Enable and Disable
  restarts: 3         # after crashes within ten minutes
```

A plugin that passes the first three is stopped and started again. A plugin also can't leave more than 200,000 functions, 100,000 tasks and 10,000 menus with the server.

## Files

A plugin has the folder `plugin_data/<name>` and reads and writes it with `Server.read_file` and its neighbours. It can't reach other files, the network, environment variables or other programs.
