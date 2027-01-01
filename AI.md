# CoreLight: everything an AI assistant needs to build plugins and servers

> **For users:** Give this file to your AI assistant (Claude, ChatGPT, Gemini, etc.) and describe your request, for example: "Use this guide to write a plugin that awards 10 coins when a player breaks diamond ore."
> If the AI cannot access the project files and needs more detail, provide the relevant file it names in the docs directory.
> Do not share corelight.yml because it contains database passwords.

You are helping somebody who runs a Minecraft **Bedrock** server on CoreLight. Read this file completely before you write code.
Answer in the user's language, in simple words: many users aren't programmers. Give whole files, say in which folder each file goes,
and which command to run.

## 1. What CoreLight is

- A server for Minecraft Bedrock, written in Go (module `corelight`, Go 1.26 or newer). Clients from 1.20.0 to 1.26.70 can join the same server;
  the server translates blocks, items and recipes for each version, so plugins never deal with versions.
- **There are two kinds of plugins.** This file is about Go packages that are compiled into the server: they have no `plugin.yml`, reach
  everything, and after a change the server is built again and restarted. The other kind uses the **plugin API**: Go or Rust, compiled to one
  `.wasm` file with a `plugin.yml`, isolated, and with a stable API. It lacks databases, web requests and packets. If the user doesn't say which, use
  the plugin API when it has what the plugin needs. Don't mix them up: the names differ. For the plugin API read
  [docs/api/guide.md](docs/api/guide.md), [go.md](docs/api/go.md) or [rust.md](docs/api/rust.md), and look up every function in
  [reference.md](docs/api/reference.md) and every event in [events.md](docs/api/events.md). Complete plugins are in `examples/plugins`.
- There is no hot reload for either kind: restart the server.
- Plugins of other server software (PHP, Java, JavaScript) don't run here and must be rewritten.
- **Every world runs in its own loop, at the same time as the others, on different CPU cores.** Section 4 is the part that matters most.
- It's young: mobs have no AI and don't walk by themselves; redstone wire and pistons don't work; there is no weather.
  Don't promise these.

**Never invent API.** If something isn't in this file, look into the files of section 13 or the source (`server/*.go`; `go doc corelight/server.Player`
lists all methods of a player). If you can't look, tell the user which file you need, or that you aren't sure.

## 2. Folders and commands

| Path | What it is |
|---|---|
| `run/` | the server's folder: settings, worlds, players, `plugin_data/<Plugin>/`. On a rented server it's the folder with the program `corelight`. |
| `run/plugins/<name>/<name>.go` | the user's plugins; one folder each. The server builds itself with them when it starts; Go must be installed there. |
| `plugins/local/<name>/<name>.go` | another place for plugins, in the source. `go vet` can check them there. Not part of the project's git. |
| `run/server.properties`, `run/corelight.yml` | settings |
| `examples/` | five complete plugins to learn from |
| `docs/` | a guide for every part, with code |

Build and run on Windows: double-click `start.bat`. Or by hand, in the project's folder:

```
go run ./tools/plugins                          # finds the folders in plugins/local; needed when one was added or removed
go vet ./plugins/...                            # checks the code in plugins/local
go run ./tools/bundle -o bin/corelight.exe      # the server together with its source, so that it can build run/plugins
./bin/corelight.exe run
```

The program alone is enough to use plugins: the user puts the folder into `plugins` of the server, restarts it, and the console says `Enabled <Plugin>` or shows the file and line of a mistake. After a mistake the server runs with the last plugins that worked, so look at the console before you test. A plugin imports another one as `corelight/plugins/local/<name>` in both places. Modules other than CoreLight's and Go's own can't be used.

## 3. A complete plugin

`run/plugins/diamonds/diamonds.go`. The folder's name is lower case, without spaces or hyphens, and equals the package's name.

```go
package diamonds

import (
	"errors"
	"sync"

	"corelight/block"
	"corelight/server"
)

type config struct {
	Reward  int    `yaml:"reward"`
	Message string `yaml:"message"`
}

const defaults = `# Coins for each diamond ore.
reward: 10
message: "§a+%d coins"
`

func init() {
	server.Register(server.Plugin{Name: "Diamonds", Version: "1.0.0", Enable: enable})
}

func enable(ctx *server.Context) error {
	var c config
	// Creates run/plugin_data/Diamonds/config.yml with the defaults, or reads what the user has written there.
	if err := ctx.Config("config.yml", defaults, &c); err != nil {
		return err // the plugin stays off and the log says why
	}
	coins := &purse{coins: map[string]int{}}

	server.On(ctx, server.Monitor, func(e *server.BlockBreakEvent) {
		if e.Block.Is(block.Of("diamond_ore")) || e.Block.Is(block.Of("deepslate_diamond_ore")) {
			coins.add(e.Player.Name(), c.Reward)
			e.Player.Messagef(c.Message, c.Reward)
		}
	})

	ctx.AddCommand(server.Command{Name: "coins", Description: "Shows your coins", Run: func(by server.CommandSender, args []string) error {
		p, ok := by.(*server.Player)
		if !ok {
			return errors.New("only players can do this")
		}
		p.Messagef("You have %d coins", coins.add(p.Name(), 0))
		return nil
	}})
	return nil
}

// purse is shared by all worlds, which run at the same time: it needs a lock.
type purse struct {
	mu    sync.Mutex
	coins map[string]int
}

func (b *purse) add(name string, n int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.coins[name] += n
	return b.coins[name]
}
```

`ctx *server.Context` belongs to the plugin: `ctx.Server`, `ctx.Log` (slog), `ctx.Folder()`, `ctx.Config`, `ctx.SaveConfig(name, v)`.
`Plugin.Depend` lists plugins to enable first; other plugins are used by importing them (`corelight/plugins/local/money`).
`Plugin.Disable func(*server.Context)` runs when the server stops.

In the shorter samples below these variables exist: `ctx`, `s *server.Server` (= `ctx.Server`), `p, o *server.Player`, `w *server.World`,
`pos server.Vec3`, `at world.BlockPos`, `loc server.Location`, `args []string`. They would be inside a function that returns `error`.

## 4. Loops: where code runs (the most important rules)

A *loop* does one thing after another, 20 ticks a second. Each world has one; the server has one more.

| Code | Runs in the loop of |
|---|---|
| events, commands, forms and menus of a player | the world where the player is |
| events of blocks, mobs, projectiles | their world |
| `Enable`, `Disable`, `ctx.Every`, `ctx.Later`, the result of `server.Async`, console commands | the server |
| `ctx.EveryFor(p, …)`, `ctx.LaterFor(p, …)`, the result of `server.AsyncFor(ctx, p, …)` | the player's world at that time (a `*World` or `*Server` works as well) |

1. **Use a player, world, entity or inventory only in its own loop.** From anywhere else go there with `Do`:

```go
for _, o := range s.Players() { // they may be in other worlds
	o.Do(func() { o.SetHealth(o.MaxHealth()) })
}
w.Do(func() { w.SetBlock(at, block.Of("stone")) })
```

2. `Do` doesn't wait; it returns at once (`false` if the player has left). Use results inside the function. `Wait` panics in a world's loop: don't use it in plugins.
3. **Nothing slow in a loop**: no database, web, big files or `time.Sleep`. Use `server.AsyncFor` (section 10), or `server.Compute` for long calculations. One callback is never interrupted: 200 ms in it are 200 ms without ticks.
4. **Variables that several events share need a `sync.Mutex`**: two worlds really run at the same time, and an unprotected `map` crashes the server.
   Don't call the server while you hold the lock.
5. Don't start goroutines with `go`: a panic there ends the server. `server.Async` catches it.
6. Allowed from everywhere: `Name`, `Online`, `Do`, `SendMessage`, `Messagef`, `SendTip`, `SendTitle`, `SendActionBar`, `SendForm`, `SetSidebar`, `SendBossBar`;
   `s.Players()`, `s.Player(name)`, `s.World(name)`, `s.Broadcast(text)`.
7. `p.Teleport` to another world happens after the current event or command. To go on there: `p.TeleportThen(to, func() { … })`. The client then shows a loading screen for a moment. Forms, titles and toasts sent meanwhile wait until it's gone; `OpenMenu` returns false until then, and the player can't be hurt.

Two players in one action: read what you need from the first, then go to the second.

```go
from, target := p.Name(), s.Player("Steve")
if target == nil {
	return server.ErrNoPlayer
}
target.Do(func() {
	target.Give(item.Must("diamond", 1))
	target.SendMessage("§aA diamond from " + from)
})
```

## 5. Events

`server.On(ctx, priority, func(e *server.XxxEvent) { … })`. Priorities: `Lowest, Low, Normal, High, Highest, Monitor` (Monitor only watches).
`e.Cancel()` prevents what is about to happen. Handlers don't see events that were cancelled before, unless added with `server.OnAll`.
(C) = can be cancelled. Fields after "→" can be changed.

- Joining: `PlayerPreLoginEvent` (Login → Refuse), `PlayerLoginEvent` (Player → Refuse), `PlayerJoinEvent` (Player → Message), `PlayerQuitEvent` (Player, Reason → Message), `PlayerKickEvent` (C), `PlayerChatEvent` (C: Player → Message, Format, Recipients), `CommandEvent` (C: Sender → Line)
- Moving: `PlayerMoveEvent` (C: From, To), `PlayerTeleportEvent` (C), `PlayerChangeWorldEvent` (From, To *World), `PlayerMotionEvent` (C), `PlayerJumpEvent`, `PlayerToggleSneakEvent`, `PlayerToggleSprintEvent` (On), `PlayerToggleFlightEvent` (C), `PlayerGameModeChangeEvent` (C: Mode)
- Fighting: `PlayerDamageEvent` (C: Player, Cause, Attacker or nil, Projectile → Base, Modifiers, Knockback, Cooldown; `e.Final()`), `PlayerDeathEvent` (Player, Killer or nil, Cause → Drops, KeepInventory, KeepXP, XP, Message, ScreenMessage), `PlayerRespawnEvent` (→ To), `PlayerHealEvent` (C), `PlayerExhaustEvent` (C), `PlayerExperienceChangeEvent` (C), `PlayerEffectAddEvent` (C), `PlayerEffectRemoveEvent` (C), `PlayerIgniteEvent` (C)
- Clicks and items: `PlayerInteractEvent` (C: World, Pos, Block, Face, Left, Item; a click on a block), `PlayerItemUseEvent` (C: Item; a click into the air), `PlayerInteractPlayerEvent` (Player, Target, Item), `PlayerClickEntityEvent` (C: Entity, Attack, Item), `PlayerItemHeldEvent` (C: Slot, Item), `PlayerItemConsumeEvent` (C), `PlayerDropItemEvent` (C: Item), `PlayerPickupItemEvent` (C: Item *DroppedItem), `PlayerPickupProjectileEvent` (C), `PlayerBlockPickEvent` (C), `PlayerBucketEmptyEvent` (C), `PlayerBucketFillEvent` (C), `InventoryOpenEvent` (C), `InventoryCloseEvent`, `InventoryTransactionEvent` (C: Changes, Dropped, Destroyed)
- Making: `CraftItemEvent` (C: Station, Recipe or nil, Times, Input, Output), `PlayerEnchantOptionsEvent` (→ Options), `PlayerUseAnvilEvent` (C → Result, Cost), `FurnaceBurnEvent` (C → Time), `FurnaceSmeltEvent` (C → Result), `BrewItemEvent` (C → Result)
- Blocks: `BlockBreakEvent` (C: Player, World, Pos, Block, Item → Drops, XP), `BlockPlaceEvent` (C: Player, World, Pos, Item, Against → Block), `SignChangeEvent` (C: Player, World, Pos, Back → Lines, Color, Glowing; writing, dyes and ink sacs), `BlockGrowEvent`, `BlockSpreadEvent`, `BlockFormEvent`, `BlockMeltEvent`, `BlockDeathEvent` (all C: World, Pos, Old → New), `StructureGrowEvent` (C), `LeavesDecayEvent` (C), `BlockBurnEvent` (C), `FarmlandHydrationEvent` (C), `FarmlandTrampleEvent` (C), `PressurePlateUpdateEvent` (C), `BeaconActivateEvent` (C: Level, Effects → Range; every four seconds), `BellRingEvent` (C: Player or nil), `SpongeAbsorbEvent` (C → Water), `BlockTeleportEvent` (C → To; a dragon egg)
- Sleep, books, cauldrons: `PlayerBedEnterEvent` (C), `PlayerBedLeaveEvent`, `NightSkipEvent` (C: World; all sleep), `PlayerRespawnAnchorUseEvent` (C → Explodes), `PlayerEditBookEvent` (C: Old, Signed → New), `LecternPageChangeEvent` (C: Page, from 0), `CauldronUseEvent` (C: Item, Level → Result)
- Entities: `MobSpawnEvent` (C), `MobDamageEvent` (C: Mob, Cause, Attacker → Amount, Knockback), `MobDeathEvent` (Mob, Killer or nil → Drops, XP), `PlayerShootBowEvent` (C), `ProjectileLaunchEvent` (C), `ProjectileHitEvent` (Projectile, Player, Mob, Block, At), `ItemSpawnEvent`, `ItemDespawnEvent` (C), `EntityBlockChangeEvent` (C), `EntityPreExplodeEvent` (C → Radius, Blocks), `ExplodeEvent` (C → Blocks, Yield), `FireworkExplodeEvent` (C: Rocket)
- Other: `WorldLoadEvent`, `WorldUnloadEvent` (C), `PacketReceiveEvent` (C), `PacketSendEvent` (C; slow with hundreds of players)

Causes of damage: `ByCustom, ByContact, ByAttack, ByProjectile, BySuffocation, ByFall, ByFire, ByFireTick, ByLava, ByDrowning, ByExplosion, ByVoid, BySuicide, ByMagic, ByStarvation, ByFallingBlock`.

Events come before the thing happens. For what must come after it: `ctx.LaterFor(e.Player, 1, func() { … })`.

## 6. Commands, permissions, forms

```go
s.AddPermission("heal.use", server.ForOps) // or ForEveryone, ForNobody
ctx.AddCommand(server.Command{
	Name: "heal", Aliases: []string{"h"}, Description: "Heals a player", Usage: "/heal <player>", Permission: "heal.use",
	Params: [][]server.Param{{{Name: "player", Type: server.Target}}}, // only suggestions; check args yourself
	Run: func(by server.CommandSender, args []string) error {
		if len(args) != 1 {
			return server.ErrUsage
		}
		target := s.FindPlayer(args[0])
		if target == nil {
			return server.ErrNoPlayer
		}
		return s.With(by, target, func() error { // goes to the target's loop if needed
			target.SetHealth(target.MaxHealth())
			by.SendMessage("Healed " + target.Name())
			return nil
		})
	},
})
```

`by` is a `*server.Player` or the console. A returned error is shown to the sender in red. Param types: `Text` (the rest of the line), `Word`, `Integer`,
`Number`, `Target`, `Position`; or `Options: []string{…}`; `Optional: true`. An empty `Permission` lets everyone use the command.
`p.HasPermission("a.b")`; `p.SetPermission("a.*", true)` lasts until the player leaves. Server owners use `/permission` and `permissions.yml`, which last.
CoreLight's own commands have `corelight.command.<name>`, and `corelight.command.<name>.other` for using them on other players.

```go
p.SendForm(&server.Menu{Title: "Warps", Content: "Where to?", Buttons: []server.Button{
	{Text: "Spawn", OnClick: func(p *server.Player) { p.Teleport(p.Server().DefaultWorld().SpawnLocation()) }},
}})
p.SendForm(&server.Dialog{Title: "Sure?", Content: "Delete it?", Yes: "Yes", No: "No", OnAnswer: func(p *server.Player, yes bool) {}})
p.SendForm(&server.CustomForm{Title: "Settings", Fields: []server.Field{
	server.Label{Text: "Settings"},                               // 0: labels count too
	server.Input{Text: "Nickname", Hint: "Steve"},                // 1
	server.Toggle{Text: "Music", Default: true},                  // 2
	server.Slider{Text: "Volume", Min: 0, Max: 100, Step: 5},     // 3
	server.Dropdown{Text: "Team", Options: []string{"Red", "Blue"}}, // 4
}, OnSubmit: func(p *server.Player, a server.Answers) {
	p.Messagef("%s %t %.0f %d", a.Text(1), a.On(2), a.Number(3), a.Choice(4))
}})
```

Check money, items and permissions again in the answer: things may have changed while the form was open.

## 7. Players, items, inventories

```go
p.SendTitle("§6Title", "subtitle", 10, 40, 10) // ticks
p.SendTip("tip")
p.SendActionBar("action bar")
p.SetSidebar("§lMy server", "Coins: 5", "Online: 3") // without lines it goes away
p.SendBossBar(server.BossBar{Text: "Boss", Full: 0.5, Color: server.BarRed})
p.PlaySound("random.levelup", 1, 1)
p.SetHealth(20)
p.Damage(4, server.ByCustom)
p.SetHunger(20)
p.AddXP(30)
p.AddEffect(effect.Effect{Type: effect.Speed, Duration: 200, Amplifier: 1})
p.SetGameMode(server.Adventure) // Survival, Creative, Adventure, Spectator
p.SetAllowFlight(true)
p.SetMotion(server.Vec3{Y: 1})
p.Teleport(server.Location{World: w, Pos: server.Vec3{X: 0.5, Y: 65, Z: 0.5}})
p.SetNameTag("§aName over the head")
p.SetCooldown("myserver:dash", 100)
```

More: `Name, XUID, UUID, Location, World, Health, MaxHealth, SetMaxHealth, Heal(n, server.HealCustom), Kill, Level, SetLevel, Effect, RemoveEffect, ClearEffects,
Sneaking, OnGround, Flying, GameMode, IsOp, Ping, HidePlayer, ShowPlayer, ViewPlayer, SetImmobile, LockInput, HideHUD, ShowHUD, SetSpeed, SetSpawn, Knock, Cooldown,
Kick, Disconnect, Transfer(address, port), CloseWindow, SendToast, RemoveBossBar, SetScoreTag, SetDisplayName, ShowCoordinates, InstantRespawn, Sleeping, WakeUp`.

`item.Stack` is a **value**: `With…` methods return a changed copy.

```go
sword := item.Must("diamond_sword", 1).WithCustomName("§bIce sword").WithLore("§7Very cold").WithEnchantment(9, 5) // 9 is sharpness
marked := item.Must("paper", 1).WithTag("ticket", nbt.String("vip")) // recognise your items by a tag, never by their name
typed, err := item.Parse("golden_apple", 3)                          // for names from users and files; item.Must panics if there is no such item
if err != nil {
	return err
}
p.Give(sword, marked, typed) // what doesn't fit falls in front of the player
if p.HeldItem().NBT.GetString("ticket") == "vip" {
	p.SetHeldItem(p.HeldItem().WithCount(p.HeldItem().Count - 1))
}
price := item.Must("emerald", 10)
if p.Inventory().Contains(price) {
	p.Inventory().Remove(price)
}
```

Enchantment numbers by name: `item.ParseEnchantment("sharpness")`. Inventories: `p.Inventory()` (0–8 is the hotbar), `p.Armor()` (0 head … 3 feet), `p.OffHand()`, `p.EnderChest()`,
`w.Container(at)` (nil if it's no chest). Methods: `Item, SetItem, Items, Add` (returns what didn't fit), `Remove` (returns what was missing), `Contains, Count, Room, First, FirstEmpty, Swap, Clear, Size, OnChange`.

Recipes: `s.AddRecipe(&item.Recipe{Station: item.CraftingTable, Width: 1, Input: []item.Ingredient{item.Any("diamond"), item.Any("stick")}, Output: …})`; `Width: 0` means that the order doesn't matter;
other stations are `"furnace"`, `"stonecutter"` and so on; `item.Tagged("minecraft:planks")` takes any planks; `item.Ingredient{}` is an empty place.

**Chest menus**: players can't take or put anything unless the code allows it.

```go
m := server.NewChestMenu("§2Shop", 27) // 27, 54, 9 or 5 slots
m.Button(13, item.Must("diamond", 1).WithLore("§75 emeralds"), func(c *server.Click) {
	price := item.Must("emerald", 5)
	if !c.Player.Inventory().Contains(price) {
		c.Player.SendMessage("§cNot enough emeralds")
		return
	}
	c.Player.Inventory().Remove(price)
	c.Player.Give(item.Must("diamond", 1))
})
m.OnClick = func(c *server.Click) {} // slots without a button; c.Allow() lets the items move, c.New is what would be there
m.OnClose = func(p *server.Player) {}
p.OpenMenu(m) // make a new menu for each player; m.Reset() clears it for another page; p.CloseWindow() closes it
```

## 8. Worlds, blocks, entities

```go
at = world.BlockPos{X: 10, Y: 64, Z: 10} // whole numbers; players have server.Vec3 with fractions; loc.Block() converts
if w.Block(at).Is(block.Of("stone")) {    // Is: the same kind, whatever its state
	w.SetBlock(at, block.Of("oak_stairs").WithFacing(block.North))
	w.Update(at) // lets the neighbours react
}
w.DropItem(pos, item.Must("diamond", 1), nil)
w.Particle(pos, "minecraft:heart_particle")
w.PlaySound(pos, "random.explode", 1, 1)
w.Explode(pos, 4, false) // false: blocks stay
```

`block.Of` panics if there is no such block; for users' text use `block.Lookup(name)`. States: `id.Int("growth")`, `id.Text("…")`, `id.Bit("open_bit")`, `WithInt`, `WithText`, `WithBit`. `block.Air()`.
Worlds: `s.World(name)` (nil if not loaded), `s.DefaultWorld()`, `s.Worlds()`; from the server's loop `s.LoadWorld(name)`, `s.CreateWorld(name, "flat", "", seed)`, `s.UnloadWorld(w, done)`.
`w.SetReadOnly(true)` forgets changes when the world is closed (maps of small games). `w.SetTime`, `w.TimeStopped`, `w.NothingGrows`, `w.VoidY`, `w.Spawn()`, `w.SpawnLocation()`, `w.Players()`, `w.EntitiesNear(pos, 10)`.
Spread very large changes over several ticks with `ctx.EveryFor(w, 1, …)`.

```go
skin, err := server.LoadSkin(filepath.Join(ctx.Folder(), "shop.png")) // or p.Skin()
if err != nil {
	return err
}
w.Do(func() { // Enable is in the server's loop
	if n := w.SpawnNPC(w.SpawnLocation(), "§aShop", skin); n != nil {
		n.Watches = 8 // looks at players
		n.OnClick = func(p *server.Player) { p.Server().Execute(p, "shop") }
	}
	if t := w.SpawnText(pos, "§lWelcome\n§7second line"); t != nil {
		t.SetText("changed")
	}
	if m := w.SpawnMob("zombie", w.SpawnLocation()); m != nil {
		m.SetMaxHealth(100)
		m.SetHealth(100)
		m.Drops = []item.Stack{item.Must("diamond", 3)}
	}
})
```

Fireworks, paintings, maps and books:

```go
star := nbt.NewCompound().SetTag("FireworkColor", nbt.ByteArray{1}).SetTag("FireworkFade", nbt.ByteArray{}).SetByte("FireworkType", 1) // 1 is red; types 0 to 4
show := nbt.NewCompound().SetByte("Flight", 1).SetTag("Explosions", nbt.NewList(star))
w.LaunchFirework(pos, item.Must("firework_rocket", 1).WithTag("Fireworks", show), nil)
w.SpawnPainting("Kebab", at, block.South) // server.Paintings() has the names
m := w.NewMap(pos, 0)                     // a map that belongs to the world; scale 0 to 4
m.Draw(func(x, y int) color.RGBA { return color.RGBA{R: uint8(x * 2), G: uint8(y * 2), A: 255} }) // 128 x 128 points, e.g. a picture
p.Give(m.Item(), server.NewBook("Rules", "Staff", "Be nice.", "Page two"))
```

NPCs and texts are gone after a restart: spawn them in `Enable`. (`Keep()` saves them with the world instead, but without `OnClick`.) Mobs stand still; a plugin can move them.

## 9. Time

20 ticks are one second. `ctx.Later(ticks, f)`, `ctx.Every(ticks, f)` run in the server's loop. `ctx.LaterFor(p, ticks, f)`, `ctx.EveryFor(p, ticks, f)` follow the player from world to world and end
when the player leaves; they take a `*World` too. All return a `*server.Task` with `Cancel()`.

```go
left := 5
var task *server.Task
task = ctx.EveryFor(p, 20, func() {
	if left == 0 {
		p.SendTitle("§aGo!", "", 0, 20, 5)
		task.Cancel()
		return
	}
	p.SendTitle(strconv.Itoa(left), "", 0, 20, 0)
	left--
})
```

## 10. Slow work, MySQL, Redis

The connections are configured by the user in `run/corelight.yml` (`mysql:` and `redis:`); never ask for passwords or put them into code. For little data, a YAML file with `ctx.Config` and `ctx.SaveConfig` is enough.

```go
db, err := ctx.MySQL() // in Enable; there, queries may be made directly
if err != nil {
	return err
}
if _, err = db.Exec("CREATE TABLE IF NOT EXISTS coins (player VARCHAR(16) PRIMARY KEY, amount BIGINT NOT NULL)"); err != nil {
	return err
}
server.On(ctx, server.Normal, func(e *server.PlayerJoinEvent) {
	p, name := e.Player, e.Player.Name() // read what the work needs first
	server.AsyncFor(ctx, p, func() (int64, error) {
		// Beside the game. It may wait, but must not touch players, worlds, entities or inventories.
		type row struct{ Amount int64 }
		r, _, err := server.Row[row](db, "SELECT amount FROM coins WHERE player = ?", name) // value, found, error; server.Rows gives all
		return r.Amount, err
	}, func(amount int64, err error) {
		// In the loop of the player's world again. It isn't called if the player has left.
		if err != nil {
			ctx.Log.Error("coins", "err", err)
			return
		}
		p.Messagef("You have %d coins", amount)
	})
})
```

- Always `?` for values, never text put together. Let the database do the sums (`amount = amount + ?`), and check with a condition (`AND amount >= ?`) plus `RowsAffected()`.
  Changes that belong together: `db.Transaction(func(tx *sql.Tx) error { … })`.
- Things that must be done even if the player leaves belong into the first function.
- `server.Async(ctx, work, done)` is the same for the server's loop; `done` may be nil. Web requests go the same way, with a timeout.
- `server.Compute(ctx, at, work, done)` has the form of `AsyncFor` and is for work that calculates instead of waiting (making an arena, finding a path). As many run at the
  same time as the CPUs allow, and ticks go first. Never wait in it. `at` is a player, a world or the server.
- `w.Area(a, b)` is a picture of the blocks between two points (at most 512 blocks apart) that may be used in `Compute`: `area.Block(pos)`. Take it in the world's loop.
- `r, err := ctx.Redis()`: `Get, Set(key, value, ttl), SetNew, Delete, Add, Expire, HashGet, HashSet, HashAll, Publish, Do("ZADD", …)`; `ctx.Subscribe(r, func(channel, message string) { … }, "channel")` calls back in the server's loop.
  That's how several servers talk to each other.

## 11. Custom items and blocks

The server makes the resource pack itself from the pictures (PNG, usually 16×16, next to the Go file).

```go
package ruby

import (
	_ "embed"

	"corelight/block"
	"corelight/item"
	"corelight/server"
)

//go:embed ruby.png
var rubyImage []byte

//go:embed ruby_ore.png
var oreImage []byte

// Registered in variables of the package (or in init): in Enable it's too late.
var (
	Ruby = item.Register(item.Custom{Name: "myserver:ruby", Title: "Ruby", Texture: block.Image(rubyImage)})

	Ore = block.Register(block.Custom{Name: "myserver:ruby_ore", Title: "Ruby Ore", Texture: block.Image(oreImage), Sound: "stone",
		Hardness: 3, Tool: block.Pickaxe, Level: block.IronLevel, Drops: []block.Drop{{Item: "myserver:ruby", Min: 1, Max: 3}}})
)

func init() {
	server.Register(server.Plugin{Name: "Ruby", Version: "1.0.0", Enable: func(ctx *server.Context) error {
		return ctx.Server.AddRecipe(&item.Recipe{Station: "furnace", Input: []item.Ingredient{item.Any("myserver:ruby_ore")}, Output: []item.Stack{Ruby}})
	}})
}
```

- `item.Custom`: Name, Title, Texture, Max, Tool (`block.Sword, Pickaxe, Axe, Shovel, Hoe, Shears`), Level (`block.WoodLevel` … `NetheriteLevel`), Speed, Damage, Durability, Enchantability, Repair,
  Armor (`&item.Armor{Slot, Points, Worn}`), Food (`&item.Food{Hunger, Saturation, Always, Drink, Leaves, Gives}`), Cooldown, Fuel, Glint, Held, OffHand, Category, Group, NotInMenu, Components.
- `block.Custom`: Name, Title, Texture, Textures (`up, down, north, south, east, west, side`), Render (`block.Opaque, Cutout, Blend`), Model and Geometry (Blockbench), Looks, Box, WalkThrough, SeeThrough, Turns, Hardness, BlastResistance,
  Tool, Level, Drops, NoDrops, Light, Friction, Burns, Sound, Category, Group, NotInMenu.
- Names need a prefix of one's own and must never change: worlds and players' files use them.
- Behind a proxy that sends the packs itself, `run/custom_pack.zip` must be copied to the proxy after each change of a picture.
- `Looks` with `id.WithLook(1)` and `id.Look()` switch how a block looks (a lamp that is on). You can't draw PNG files as text: tell the user which pictures are needed, or give a small script that draws them.

## 12. Before you hand over code

- [ ] The folder is `plugins/<name>` of the server (or `plugins/local/<name>` of the source), the package has the same name, `init` calls `server.Register`.
- [ ] Every import is used, every variable is used (Go refuses to build otherwise).
- [ ] Other players and worlds only through `Do`; shared maps with a mutex; no database or web in a loop.
- [ ] `nil` is checked: `s.Player`, `s.World`, `Attacker`, `Killer`, `w.Container`, everything that `Spawn…` returns.
- [ ] Fixed names use `item.Must` and `block.Of`; names from users and files use `item.Parse` and `block.Lookup`.
- [ ] Items are taken before the reward is given, and the check comes right before.
- [ ] The user knows: save the file, restart the server (`stop`, then `start.bat` or the panel), look for `Enabled <Plugin>` in the console, test it in the game.

When the user has an error:

| Message | Meaning |
|---|---|
| `declared and not used`, `imported and not used` | remove it |
| `undefined: …` | wrong name; look it up instead of guessing |
| the console says nothing of the plugin | the Go file isn't right in `plugins/<name>/`, or the server wasn't restarted |
| `this program has no source to build them with` | it was made with `go build`; use `go run ./tools/bundle` |
| `Go isn't installed` | install it from `go.dev/dl`, or unpack it into the server's folder as `go` |
| `a world's loop must not wait for another loop; use Do` | `Wait` was used in an event |
| a panic that says that something is used outside its loop | rule 1 of section 4 |
| `fatal error: concurrent map writes` | rule 4 of section 4 |
| the log warns of a database used in a game loop | put it into `server.AsyncFor` |
| `a tick took very long`, `work has to wait for very long` | a plugin does too much in that loop. `/timings 60` measures which one and in which event; the report is in `timings/`. See [docs/20-performance.md](docs/20-performance.md) |
| players see "You don't have the permission to use …" | an operator can give it with `/permission give <player> <permission>`; `/permission check` says why somebody has it or not |
| the server ended by itself, or `is stuck` is in the log | the cause and the plugin are in `errors.log`, the whole report is in `crashes/` |

Ask the user for the lines of the log around the error, but never for `corelight.yml`, `nethernet.key` or passwords.

## 13. Where to find more

| File | What is in it |
|---|---|
| [docs/01-start.md](docs/01-start.md) | installing, building, joining, updating |
| [docs/02-settings.md](docs/02-settings.md) | `server.properties`, `corelight.yml`, all commands |
| [docs/03-plugin.md](docs/03-plugin.md) | plugin, context, configuration, several plugins |
| [docs/04-loops.md](docs/04-loops.md) | loops and cores |
| [docs/05-events.md](docs/05-events.md) | all events and their fields |
| [docs/06-commands.md](docs/06-commands.md) | commands and permissions |
| [docs/07-forms.md](docs/07-forms.md) | forms |
| [docs/08-chest-menu.md](docs/08-chest-menu.md) | chest menus |
| [docs/09-players.md](docs/09-players.md) | players |
| [docs/10-items.md](docs/10-items.md) | items, inventories, recipes |
| [docs/11-worlds.md](docs/11-worlds.md) | worlds, blocks, protecting an area |
| [docs/12-entities.md](docs/12-entities.md) | NPCs, floating texts, mobs, projectiles |
| [docs/13-tasks.md](docs/13-tasks.md) | timers, slow work, web requests |
| [docs/14-database.md](docs/14-database.md) | MySQL, Redis |
| [docs/15-custom-items.md](docs/15-custom-items.md), [docs/16-custom-blocks.md](docs/16-custom-blocks.md) | custom items and blocks |
| [docs/17-network.md](docs/17-network.md) | proxies, NetherNet, resource packs, packets, simulated players |
| [docs/18-from-php.md](docs/18-from-php.md) | what the parts of a PHP plugin are called here |
| [docs/19-develop.md](docs/19-develop.md) | working on CoreLight itself |
| [docs/20-performance.md](docs/20-performance.md) | CPUs, memory, `w.Stats()`, `s.Memory()`, finding what is slow with `/timings`, tests with fake players (`tools/fakeplayers`) |
| [docs/21-architecture.md](docs/21-architecture.md) | how CoreLight itself is built; not needed for plugins |
| [examples/hello](examples/hello/hello.go) | config, events, command, form, task |
| [examples/shop](examples/shop/shop.go) | a shop in a chest menu |
| [examples/homes](examples/homes/homes.go) | homes in MySQL |
| [examples/ruby](examples/ruby/ruby.go) | custom items, armour, food, blocks |
| [examples/furniture](examples/furniture/furniture.go) | custom blocks with models |
| [ROADMAP.md](docs/ROADMAP.md) | what works, what is missing, what hasn't been tried in the real game |
