# Roadmap

Goal: A standalone Bedrock game server.

## Implemented

- Protocol support for all versions from 1.20.0 to 1.26.70 (254 packets).
- Blocks and items for all supported versions, including conversion of older maps and items.
- LevelDB world loading and saving, multiple worlds, and normal, nether, flat, and void worlds.
- Xbox authentication or access through WaterdogPE, encryption, and resource packs (including encrypted packs with keys).
- Two connection methods: RakNet and NetherNet (disabled by default).
- Movement, teleportation, visibility of other players, game modes, and flight.
- Block placement with correct orientation and support; fences, glass panes, walls, and stairs connect to adjacent blocks.
- Block breaking with correct tool-specific timing, drops, Efficiency, Silk Touch, Fortune, and Unbreaking enchantments, and tool durability.
- Doors, trapdoors, gates, buttons, levers, signs, banners, and shovel, hoe, and axe interactions with soil and wood.
- Single and double chests, barrels, shulker boxes, ender chests, hoppers, dispensers, and droppers (item storage only).
- Inventory: item transfers, creative menu, armor, offhand, middle-click block picking, and player-file persistence.
- Dropped items: dropping, pickup, merging, despawning after 5 minutes, and world persistence.
- Health, damage and PvP, critical hits, knockback, armor, combat enchantments (Sharpness, Protection, Thorns, Fire Aspect, Knockback, and others), and totems.
- Falling, fire, lava, drowning, suffocation, cactus damage, and the void; death, death screen, and respawning.
- Hunger, food, milk, drinkable potions, all status effects, experience and experience orbs, and Mending.
- Bows and arrows (Power, Punch, Flame, Infinity), tridents, snowballs, eggs, ender pearls, splash and lingering potions, and experience bottles.
- NPCs with skins, armor and held items that face players; floating text. Slapper NPCs from imported worlds can be loaded and saved intact (click interactions require a plugin).
- Mobs spawned via spawn eggs or `/summon`: health, damage, gravity, fire, drops and experience. Like NetherGames, they have no AI and do not walk.
- Inventory and crafting table crafting, recipe book, and all recipes recognized by each version; shulker box dyeing, tool repair, book and banner copying, and decorated pots.
- Furnaces, blast furnaces, smokers, and brewing stands; they operate when someone is nearby, persist their state in the world, and award furnace experience.
- Anvils, enchanting tables (with bookshelves), grindstones, smithing tables (netherite and armor trims), stonecutters, looms, and cartography tables (map expansion, copying, and locking).
- Sleeping and advancing to morning, respawn points via beds and respawn anchors.
- Beacons, maps, fireworks (including with elytra), books and lecterns, paintings, and end crystals.
- Sponges, dyeing and washing in cauldrons, bells, note blocks, composters, dragon eggs, and waxing and scraping copper.
- Buckets, water and lava flow, stone and obsidian formation, and concrete powder hardening.
- Lighting, growth of all plants and trees, bone meal, grass spreading and decay, leaf decay, and melting ice; enabled separately for each world.
- Visible falling sand, gravel, and anvils; fire and fire spread; TNT and explosions.
- Flower pots, item frames, jukeboxes, cakes, candles, campfires (including cooking food), and water cauldrons.
- Redstone support at the same level as NetherGames: pressure plates, buttons, levers, and daylight sensors. Redstone dust, pistons, and hoppers do not function, as in NetherGames.
- Chat, commands, bans, and allowlists. Permissions for single players, operators or everyone with `/permission` or `permissions.yml`.
- Causes of every sudden end in the log: crashes, no memory left, a server or world that is stuck, a full disk, wrong settings; with reports in `crashes`.
- [Plugin API](api/guide.md) for isolated plugins in Go and Rust, with official SDKs, versions, manifests and dependencies. It works without internet.
- Plugins that are built into the server: events, commands, scheduling, forms, configuration, scoreboards, titles, and sounds.
- `gameplay.yml`: parts of the game that worlds can do without.
- MySQL and Redis for plugins, outside the game loop.
- Chest-style menus (5, 9, 27, and 54 slots) that prevent players from taking menu items.
- Custom items, tools, armor, food, and blocks, with a resource pack automatically generated from images by the server.
- Guides for each subsystem in `docs/` and a comprehensive [AI.md](../AI.md) for AI agents; the code in the guides is compiled during tests.
- **Multi-core:** each world has its own loop, with safe player transfers between worlds.
- **One CPU budget:** ticks, chunks and calculations share the CPUs, with 1 CPU as well; files are read and written outside the loops, and `/status` shows the real number of ticks.
- **Timings:** `/timings` measures how much time each world, plugin, event, entity and packet needs.
- Ideas from Dragonfly: read-only worlds, scheduling that follows players, per-viewer names, boss bars, hiding parts of the HUD, movement locking, item cooldowns, and named particles and sounds.

## Remaining work, in order

Gameplay behavior is based on NetherGames. Dragonfly's code is also consulted for arrows and projectiles, explosions, water, sleeping, weather, and redstone.

1. **Testing with the actual game client**, step by step using [TEST.md](TEST.md).
2. **Running a real, low-risk server** for several days.

The following features are intentionally unimplemented: mob AI, redstone dust, pistons and functional hoppers, crossbows, shields, fishing rods, spyglasses, automatic copper oxidation, and End portals.

## Not yet tested

- 500 real players in one world. This was only simulated, without a network.
- The movements of distant players at a lower rate, and the message for versions that are not allowed, with a real game client.
- CPU and memory limits in a real container; their detection has only been tested with sample files.
- NetherNet with a real game client, an Xbox account, and an Internet connection; only bots on the same computer have connected through it.
- Authentication with a real Xbox account; only version 1.21.40 has connected using the real game client.
- Custom items, blocks, and chest-style menus with a real game client: bots for 24 versions have tested them, but bots cannot see textures, models, or equipped armor.
- A real Redis instance; the client has only been tested against a mock server. MySQL has been tested against a real version 8.0 instance.
- Versions 1.20.0 through 1.20.50 and 1.26.40 through 1.26.50: implementations exist, but no bots are available for them.
- Actual player files from another server (the format was implemented from NetherGames code).
- More than 150 concurrent players: with 200 bots, worlds maintained 20 TPS, but the bots and server ran on the same computer, and some bots fell behind or disconnected.
- Terrain continuity across imported normal and nether worlds still needs side-by-side testing.
- With the actual game client: water and lava, plants, fire and TNT, flower pots and item frames, blocks, health and PvP, NPCs, arrows and mobs, crafting and furnaces and workstations, world transfers on the new multi-core engine, and sleeping, beacons, maps, fireworks, and books.
