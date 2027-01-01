# 1. Installation and startup

[Guide index](GUIDE.md)

## I just want to run the server

1. Download the [Public Beta 1](https://github.com/CoreLightMc/CoreLight/releases/tag/v0.9.0-beta.1) for [Windows](https://github.com/CoreLightMc/CoreLight/releases/download/v0.9.0-beta.1/CoreLight-v0.9.0-windows-amd64.zip) or [Linux](https://github.com/CoreLightMc/CoreLight/releases/download/v0.9.0-beta.1/CoreLight-v0.9.0-linux-amd64.tar.gz). Both are for 64-bit processors by Intel or AMD. [SHA256SUMS.txt](https://github.com/CoreLightMc/CoreLight/releases/download/v0.9.0-beta.1/SHA256SUMS.txt) has the checksums.
2. Extract the whole archive into an empty folder, and open a terminal in it.
3. Start the server. On Windows, in PowerShell:

   ```powershell
   .\corelight.exe run
   ```

   On Linux:

   ```sh
   ./corelight run
   ```

   If Linux says `Permission denied`, run `chmod +x ./corelight` once.

Nothing has to be installed or compiled. The server is ready when the console says `Ready in ... seconds`. `run` is the directory of the server with all its files; it is created the first time. Always start from the same place.

Next: [connecting](#connecting), [settings](02-settings.md), [permissions](02-settings.md#permissions), [when something goes wrong](02-settings.md#when-something-goes-wrong) and [backups](#updating-corelight).

This is a beta: use a new server or one that you can afford to lose. Builds of newer code are made by hand in [Actions](https://github.com/CoreLightMc/CoreLight/actions). They can be downloaded for one day, with a GitHub account.

## I want to use finished plugins

A finished plugin is a `.wasm` file. Put it into `run/plugins` and restart the server; nothing else is needed. [Building and loading plugins](api/building.md) explains more.

## I want to use plugins that come as Go source

1. Install Go (version 1.26 or later) from `go.dev/dl`, once. Where you can't install anything, such as in a panel, unpack Go for that system into the server's directory, so that `go/bin/go` exists there.
2. Put the plugin's folder into the folder `plugins` of the server's directory, for example `plugins/gift/gift.go`.
3. Restart the server.

The server sees that the plugins have changed, builds itself with them and starts. That takes up to a few minutes the first time and some seconds later. When nothing has changed, it starts as fast as without plugins. To remove a plugin, delete its folder and restart.

- **A plugin with a mistake** is named in the console, with the file and the line. The server then starts with the plugins as they were the last time that all of them could be built. If there is no such time, it starts without the broken ones.
- Building uses at most 4 CPUs and no Internet connection. The results are in the folder `cache`, which may be deleted at any time while the server is off; it needs up to 300 MB, and Go keeps its own files elsewhere.
- Plugins can use Go's own packages and those of CoreLight, but no other modules.
- PHP plugins don't work; [chapter 18](18-from-php.md) helps to rewrite them.
- Plugins are programs with all rights of the server. Only use those that you trust.

## I want to work with the source

You need the project source and Go.

1. Obtain the CoreLight source directory.
2. Put your plugin into `run/plugins/`, or into `plugins/local/` of the source; an editor for Go then knows CoreLight and finds mistakes while you write.
3. Run `start.bat`. It builds the server and launches it.

Without `start.bat`, run these commands in the project directory:

```powershell
go run ./tools/plugins
```

```powershell
go run ./tools/bundle -o bin/corelight.exe
```

```powershell
./bin/corelight.exe run
```

`run` is the server directory. It is created if it does not exist.

`tools/bundle` puts the source into the program, so that it can build the plugins of `run/plugins`. A program made with `go build` only has those of `plugins/local`. For another system, set `GOOS` and `GOARCH`:

```powershell
go build -o bin/bundle.exe ./tools/bundle
```

```powershell
$env:GOOS="linux"; $env:GOARCH="amd64"; ./bin/bundle.exe -o bin/corelight; $env:GOOS=""; $env:GOARCH=""
```

## Connecting

- The address on this computer is `127.0.0.1`; the port is the value of `server-port` in `run/server.properties`.
- Enter `op YourName` in the server console to become an operator.
- Enter `stop` to shut down. Do not close the window directly, since everything since the last autosave may be lost. Players and the chests they used are saved together, so items are not duplicated.

If the server doesn't start or ends by itself, look into `errors.log`; [chapter 2](02-settings.md#when-something-goes-wrong) explains what is there.

## Trying the examples

There are five example plugins in the `examples` directory:

| Directory | What it demonstrates |
|---|---|
| `examples/hello` | Configuration, events, commands, forms, repeating tasks |
| `examples/shop` | Chest menu and item-based purchases |
| `examples/homes` | MySQL database |
| `examples/ruby` | Custom items, armor, food and blocks with textures |
| `examples/furniture` | Custom blocks with Blockbench models |

Copy one example directory into `run/plugins/`, or build all examples together:

```powershell
go build -tags examples -o bin/corelight.exe .
```

## Using your own worlds

Put the world directory in `run/worlds` and enter `/world tp name` in game. A world saved by this server might no longer open in its previous software; always work with a **copy**.

## Updating CoreLight

The `plugins/local` and `run` directories are not tracked by the project and are unaffected by updates. Back up `run` before every update.
