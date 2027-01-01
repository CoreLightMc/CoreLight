# 2. Configuration and commands

[Guide index](GUIDE.md)

Everything is in the server directory (`run`). Restart the server after modifying files.

| File or directory | Purpose |
|---|---|
| `server.properties` | Main settings |
| `corelight.yml` | Settings that only CoreLight has: additional worlds, proxies, databases, resources, plant growth and compression |
| `worlds/` | Worlds |
| `players/` | Player data |
| `resource_packs/` | Resource packs; encrypted packs need an adjacent `Pack.zip.key` |
| `plugins/` | Plugins, one folder each; [installation](01-start.md) |
| `plugin_data/` | Plugin data files |
| `cache/` | The server built with the plugins. It may be deleted while the server is off. |
| `ops.txt`, `white-list.txt`, `bans.json`, `banned-ips.json` | Operators, whitelist, bans and banned addresses |
| `permissions.yml` | Who may do what; [below](#permissions) |
| `server.log`, `errors.log` | Everything that the console showed, and only the warnings and errors of it; [when something goes wrong](#when-something-goes-wrong) |
| `crashes/` | A report for each crash and each time the memory ran out |

## server.properties

| Key | Meaning |
|---|---|
| `motd` | Server name in the server list |
| `sub-motd` | Second line in the server list. Not every list of the game shows it. |
| `server-ip`, `server-port` | UDP address and port |
| `max-players` | Maximum player count |
| `white-list` | Allow only whitelisted players to join |
| `gamemode` | Game mode of new players: `survival`, `creative`, `adventure` or `spectator` |
| `force-gamemode` | `on`: everyone gets this mode at every login. `off`: players keep the one that they had. |
| `difficulty` | Difficulty, from 0 to 3 |
| `pvp` | Allow players to attack one another |
| `level-name`, `level-type` | Default world name and generation type if absent: `normal`, `flat`, `void` or `nether` |
| `level-seed`, `generator-settings` | World seed and terrain settings |
| `view-distance` | View distance in chunks |
| `xbox-auth` | Require Xbox accounts. Disable **only** behind a proxy or for local testing; otherwise anyone can join with any name. |
| `protocol` | Versions of Minecraft that may join; see below |

### Allowed versions

`protocol=all` lets every supported version in. To allow only some, use their protocol numbers:

| Example | Who may join |
|---|---|
| `protocol=766` | Only 1.21.50 |
| `protocol=766-975` | 1.21.50 to 1.26.20 |
| `protocol=766-` | 1.21.50 and everything newer that the software supports |
| `protocol=766,975` | 1.21.50 and 1.26.20 |

This holds for RakNet and NetherNet. Everyone else sees a message with the allowed versions. A number begins with the version in this table and also holds for the small updates after it:

| Protocol | Minecraft | Protocol | Minecraft | Protocol | Minecraft |
|---|---|---|---|---|---|
| 589 | 1.20.0 | 729 | 1.21.30 | 860 | 1.21.124 |
| 594 | 1.20.10 | 748 | 1.21.40 | 898 | 1.21.130 |
| 618 | 1.20.30 | 766 | 1.21.50 | 924 | 1.26.0 |
| 622 | 1.20.40 | 776 | 1.21.60 | 944 | 1.26.10 |
| 630 | 1.20.50 | 786 | 1.21.70 | 975 | 1.26.20 |
| 649 | 1.20.60 | 800 | 1.21.80 | 1001 | 1.26.30 |
| 662 | 1.20.70 | 818 | 1.21.90 | 2168 | 1.26.40 |
| 671 | 1.20.80 | 819 | 1.21.93 | 2169 | 1.26.45 |
| 685 | 1.21.0 | 827 | 1.21.100 | 2193 | 1.26.50 |
| 686 | 1.21.2 | 844 | 1.21.111 | 2225 | 1.26.60 |
| 712 | 1.21.20 | 859 | 1.21.120 | 2259 | 1.26.70 |

## corelight.yml

Up to v0.6.7 this file was called `server.yml`. At the first start of a newer version, `corelight.yml` is made from it with all your values and comments, and the old file is renamed to `server.yml.old`. If a key is missing, its default holds. If a key does not exist, the log says so.

| Key | Meaning |
|---|---|
| `worlds` | Worlds to load on startup, e.g. `[lobby, mine]` |
| `read-only-worlds` | Worlds whose changes are not saved (lobbies, minigames) |
| `proxies` | Proxy addresses; [Networking](17-network.md) |
| `transports`, `nethernet` | Connection methods; [Networking](17-network.md) |
| `encryption` | Connection encryption |
| `compression-level`, `compression-threshold` | Compression |
| `chunks-per-tick` | Chunks sent per player per tick |
| `moves-per-tick` | Movements per player and tick before distant ones are sent less often; [Performance](20-performance.md) |
| `autosave-minutes` | Autosave interval in minutes; 0 means save only at shutdown |
| `save-player-data` | Save player data |
| `performance` | CPUs, memory, workers and queues; `auto` suits almost every server. [Performance](20-performance.md) |
| `disabled-plugins` | Names of plugins not to enable |
| `plugins` | What each WebAssembly plugin may use: memory and time; [Building and loading](api/building.md#limits) |
| `mysql`, `redis` | Databases for plugins; [Databases](14-database.md) |
| `chunk-ticking` | How often plants grow and other blocks change by themselves. `worlds` turns it on, as `gameplay.yml` does |
| `debug` | More detailed logging |

## gameplay.yml

Parts of the game that a world can do without. What is off isn't started there and costs nothing. The file is made at the first start with everything there is and a line of explanation for each.

```yaml
default:              # for all worlds
  random-ticks: false
worlds:               # for single ones, by the name of their folder
  survival:
    random-ticks: true
```

| Name | Part of the game |
|---|---|
| `random-ticks` | Plants grow, grass spreads, leaves fall, ice melts, farmland dries out |

It's off by default because unwatered farmland in built worlds turns into dirt. Worlds under `chunk-ticking.worlds` in `corelight.yml` have it too, unless `gameplay.yml` names the world itself. `/world grow` and plugins can change it while the server runs. Plugins that are built into the server can add parts of their own with `server.RegisterGameplay`; see [Architecture](21-architecture.md#systems).

## Commands

| Command | Purpose |
|---|---|
| `/help`, `/list`, `/version`, `/plugins`, `/status` | Information |
| `/timings` | Measures which world, plugin and part of the game needs the time; [Performance](20-performance.md) |
| `/op`, `/deop`, `/permission`, `/kick`, `/ban`, `/pardon`, `/banlist`, `/ban-ip`, `/pardon-ip`, `/whitelist` | Player administration |
| `/me`, `/tell`, `/say`, `/title` | Messaging |
| `/gamemode`, `/defaultgamemode`, `/spawnpoint`, `/give`, `/clear`, `/enchant`, `/effect`, `/xp`, `/kill` | Players |
| `/tp`, `/world`, `/setworldspawn`, `/time`, `/difficulty`, `/seed`, `/particle` | Worlds |
| `/summon`, `/clearentities` | Entities |
| `/transferserver`, `/save-all`, `/save-on`, `/save-off`, `/stop` | Server |

In commands, `@s` means yourself: `/give @s diamond 5`. Behind a proxy, `/ban-ip` works correctly only if the proxy address is listed in `proxies`; otherwise everyone appears to share the same address and can be banned.

Create a new world with `/world create terrain normal` (use an English name) and visit it with `/world tp terrain`. `/world grow terrain on` enables plant growth until shutdown.

`/clearentities npcs` and `texts` also remove NPCs and floating text saved in the world itself.

## Permissions

Every command has the permission `corelight.command.<name>`, such as `corelight.command.kick`. Operators have them all; everyone has those of `/help`, `/list`, `/version`, `/plugins`, `/me` and `/tell`. Commands that work on other players as well have a second one for that: with `corelight.command.gamemode`, but without `corelight.command.gamemode.other`, a player can only change their own game mode. Whoever has the first also has the second, unless it is taken away. These are `gamemode`, `give`, `clear`, `tp`, `spawnpoint`, `kill`, `effect`, `enchant` and `xp`.

| Command | What it does |
|---|---|
| `/permission give <player> <permission>` | Gives a permission; the player needn't be online |
| `/permission take <player> <permission>` | Takes it away, even from an operator |
| `/permission reset <player> <permission>` | Back to the default |
| `/permission check <player> <permission>` | Says whether an online player has it, and why |
| `/permission list [text]` | All permissions, those of plugins too, and who has them by default |
| `/permission reload` | Reads `permissions.yml` again |

Names may end in `.*`: `corelight.command.*` stands for all commands. The same can be written into `permissions.yml`, also for everyone or for all operators:

```yaml
everyone:
  - corelight.command.seed
operators:
  - -corelight.command.stop        # the minus takes it away
players:
  Steve:
    - corelight.command.gamemode
    - -corelight.command.gamemode.other
```

What fits best counts: first what a plugin has set for the player, then the player's own lines, then those for operators or everyone, then the default. Names that begin with `pocketmine.command.`, as up to v0.8.9, still work.

## When something goes wrong

`errors.log` has all warnings and errors. Most of them come with a line `What to do`. If the same problem happens again and again, it's written a few times and then only counted.

| What happened | Where it is |
|---|---|
| The server ended by itself: a crash, no memory, or something ended it from outside | In the console and in `errors.log`, either at once or at the next start, with the cause, the plugin it came from, and the time of the last sign of life. The report is in `crashes/`. |
| The memory is nearly used up | A warning, and `crashes/memory-….txt` with the parts of the program that have it. [Memory](20-performance.md#when-memory-runs-out) |
| The server or a world doesn't react | After 10 seconds `errors.log` says which world is stuck, in which code and because of which plugin |
| A plugin crashes in an event, command or task | The server goes on; `errors.log` has the plugin and the place in its code |
| The disk is nearly full | A warning below 1 GB, and an error below 200 MB |
| A world was damaged on the disk | If it can't be opened, the server says so and doesn't start. If only a part of the last saving is missing, it starts and `errors.log` names the world. |
| The server doesn't start: port in use, wrong settings, database not reachable | The last lines in the console and in `errors.log` |
| Someone stopped it | `Stopping CoreLight:` and by whom or why |

A server that is ended from outside can't save. Stop it with `stop`. If the system ends it because the whole computer has no memory left, lower `memory` under `performance` in `corelight.yml`.
