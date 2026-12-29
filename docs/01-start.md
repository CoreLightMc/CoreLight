# 1. Installation and startup

[Guide index](GUIDE.md)

## I just want to run the server

Download an appropriate binary artifact from a successful manual build in the [Actions](https://github.com/CoreLightMc/CoreLight/actions) tab, extract it, and run the binary with the server directory as its argument. Development builds are temporary; no new GitHub Releases are published until the project is ready.

To add plugins, a prebuilt binary is not enough; see the next section.

## I want to use plugins

Plugins are compiled together with the server. You need the project source and Go (version 1.26 or later, from `go.dev/dl`).

1. Obtain the CoreLight source directory.
2. Place your plugin directory in `plugins/local/`.
3. Run `start.bat`. It discovers plugins, builds the server and launches it.

Without `start.bat`, run these commands in the project directory:

```powershell
go run ./tools/plugins
```

```powershell
go build -o bin/corelight.exe .
```

```powershell
./bin/corelight.exe run
```

`run` is the server directory. It is created if it does not exist.

## Connecting

- The address on this computer is `127.0.0.1`; the port is the value of `server-port` in `run/server.properties`.
- Enter `op YourName` in the server console to become an operator.
- Enter `stop` to shut down. Do not close the window directly, since recent changes may not be saved.

## Trying the examples

There are five example plugins in the `examples` directory:

| Directory | What it demonstrates |
|---|---|
| `examples/hello` | Configuration, events, commands, forms, repeating tasks |
| `examples/shop` | Chest menu and item-based purchases |
| `examples/homes` | MySQL database |
| `examples/ruby` | Custom items, armor, food and blocks with textures |
| `examples/furniture` | Custom blocks with Blockbench models |

Copy one example directory into `plugins/local/`, or build all examples together:

```powershell
go build -tags examples -o bin/corelight.exe .
```

## Using your own worlds

Put the world directory in `run/worlds` and enter `/world tp name` in game. A world saved by this server might no longer open in its previous software; always work with a **copy**.

## Updating CoreLight

The `plugins/local` and `run` directories are not tracked by the project and are unaffected by updates. Back up `run` before every update.
