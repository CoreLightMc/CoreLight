# CoreLight Guide

**Want to build a plugin with AI?** Give your AI assistant [AI.md](../AI.md) and describe what you want. It contains the information needed to get started, and points to the files below for further details.

| | File | Topic |
|---|---|---|
| 1 | [01-start](01-start.md) | Installation, building, connecting and updating |
| 2 | [02-settings](02-settings.md) | Configuration and commands |
| **API** | [**Plugin API**](api/guide.md) | **Plugins in Go and Rust as WebAssembly: guide, SDKs, reference, events, versions** |
| 3 | [03-plugin](03-plugin.md) | The two kinds of plugins; first plugin that is built into the server |
| 4 | [04-loops](04-loops.md) | **Multicore execution: where code runs** (most important page) |
| 5 | [05-events](05-events.md) | All events and their fields |
| 6 | [06-commands](06-commands.md) | Commands and permissions |
| 7 | [07-forms](07-forms.md) | Forms |
| 8 | [08-chest-menu](08-chest-menu.md) | Chest menus |
| 9 | [09-players](09-players.md) | Players: messages, health, effects, movement and HUD |
| 10 | [10-items](10-items.md) | Items, inventory and crafting recipes |
| 11 | [11-worlds](11-worlds.md) | Worlds, blocks and region protection |
| 12 | [12-entities](12-entities.md) | NPCs, floating text, mobs and projectiles |
| 13 | [13-tasks](13-tasks.md) | Scheduling and slow work (web requests, files) |
| 14 | [14-database](14-database.md) | MySQL and Redis |
| 15 | [15-custom-items](15-custom-items.md) | Custom items, tools, armor and food |
| 16 | [16-custom-blocks](16-custom-blocks.md) | Custom blocks |
| 17 | [17-network](17-network.md) | Proxies, NetherNet and resource packs |
| 18 | [18-from-php](18-from-php.md) | Migrating from PHP servers |
| 19 | [19-develop](19-develop.md) | CoreLight development and tests |
| 20 | [20-performance](20-performance.md) | CPUs, reading `/status`, finding what is slow with `/timings`, and measurements |
| 21 | [21-architecture](21-architecture.md) | For CoreLight developers: data ownership, systems, and where new parts belong |

Pages 4 to 16 are about plugins that are built into the server. Example plugins of both kinds are in [examples](../examples); those for the plugin API in [examples/plugins](../examples/plugins). See [README.md](../README.md) for the project overview and [ROADMAP.md](ROADMAP.md) for implemented and missing features. Follow [TEST.md](TEST.md) step by step to test the server with a real game client.
