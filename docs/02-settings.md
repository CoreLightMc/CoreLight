# 2. Configuration and commands

[Guide index](GUIDE.md)

Everything is in the server directory (`run`). Restart the server after modifying files.

| File or directory | Purpose |
|---|---|
| `server.properties` | Main settings |
| `server.yml` | Additional worlds, proxies, databases, plant growth and compression |
| `worlds/` | Worlds |
| `players/` | Player data |
| `resource_packs/` | Resource packs; encrypted packs need an adjacent `Pack.zip.key` |
| `plugin_data/` | Plugin data files |
| `ops.txt`, `white-list.txt`, `bans.json`, `banned-ips.json` | Operators, whitelist, bans and banned addresses |

## server.properties

| Key | Meaning |
|---|---|
| `motd` | Server name in the server list |
| `server-ip`, `server-port` | UDP address and port |
| `max-players` | Maximum player count |
| `white-list` | Allow only whitelisted players to join |
| `gamemode`, `force-gamemode` | Initial game mode; apply at every login with `force-gamemode=on` |
| `difficulty` | Difficulty, from 0 to 3 |
| `pvp` | Allow players to attack one another |
| `level-name`, `level-type` | Default world name and generation type if absent: `normal`, `flat`, `void` or `nether` |
| `level-seed`, `generator-settings` | World seed and terrain settings |
| `view-distance` | View distance in chunks |
| `xbox-auth` | Require Xbox accounts. Disable **only** behind a proxy or for local testing; otherwise anyone can join with any name. |

## server.yml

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
| `performance` | CPUs and workers; `auto` suits almost every server. [Performance](20-performance.md) |
| `disabled-plugins` | Names of plugins not to enable |
| `mysql`, `redis` | Databases for plugins; [Databases](14-database.md) |
| `chunk-ticking` | Plant growth and other automatic block behavior, per world |
| `debug` | More detailed logging |

Plant growth is disabled by default because unwatered farmland in built worlds turns into dirt.

```yaml
chunk-ticking:
  worlds: [survival]
```

## Commands

| Command | Purpose |
|---|---|
| `/help`, `/list`, `/version`, `/plugins`, `/status` | Information |
| `/op`, `/deop`, `/kick`, `/ban`, `/pardon`, `/banlist`, `/ban-ip`, `/pardon-ip`, `/whitelist` | Player administration |
| `/me`, `/tell`, `/say`, `/title` | Messaging |
| `/gamemode`, `/defaultgamemode`, `/spawnpoint`, `/give`, `/clear`, `/enchant`, `/effect`, `/xp`, `/kill` | Players |
| `/tp`, `/world`, `/setworldspawn`, `/time`, `/difficulty`, `/seed`, `/particle` | Worlds |
| `/summon`, `/clearentities` | Entities |
| `/transferserver`, `/save-all`, `/save-on`, `/save-off`, `/stop` | Server |

In commands, `@s` means yourself: `/give @s diamond 5`. Behind a proxy, `/ban-ip` works correctly only if the proxy address is listed in `proxies`; otherwise everyone appears to share the same address and can be banned.

Create a new world with `/world create terrain normal` (use an English name) and visit it with `/world tp terrain`. `/world grow terrain on` enables plant growth until shutdown.

`/clearentities npcs` and `texts` also remove NPCs and floating text saved in the world itself.
