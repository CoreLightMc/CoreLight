# 18. Migrating from PHP servers

[Guide Contents](GUIDE.md)

PHP plugins cannot run directly and must be rewritten in Go. The main difference is that **worlds run concurrently**; read [the loops chapter](04-loops.md) first. Equivalent APIs for familiar operations:

| In PHP | Here |
|---|---|
| Putting a plugin into `plugins` and restarting | The same, but it must be a folder with Go code and Go must be installed ([installation](01-start.md)) |
| `PluginBase::onEnable` | `Plugin.Enable` |
| `Listener` and `@priority` | `server.On(ctx, server.High, func(e *server.…Event) {…})` |
| `$event->cancel()` | `e.Cancel()` |
| `scheduleRepeatingTask`, `scheduleDelayedTask` | For a player or world: `ctx.EveryFor(p, 20, …)`, `ctx.LaterFor(w, 20, …)`; for the entire server: `ctx.Every`, `ctx.Later`. |
| `AsyncTask` | `server.AsyncFor(ctx, p, work, result)`, `server.Async(…)`; `server.Compute(…)` for long calculations |
| `Config` | `ctx.Config("config.yml", defaults, &value)` |
| `$player->getInventory()`, `getArmorInventory()` | `p.Inventory()`, `p.Armor()`, `p.OffHand()`, `p.EnderChest()` |
| `VanillaItems::DIAMOND()->setCount(5)` | `item.Must("diamond", 5)` |
| `$inventory->addItem()`, `removeItem()` | `inv.Add(…)`, `inv.Remove(…)`; returns items that did not fit or were missing. |
| `$world->dropItem()` | `w.DropItem(pos, stack, nil)` |
| `BlockPlaceEvent`, `BlockBreakEvent::setDrops()` | `server.BlockPlaceEvent`, `server.BlockBreakEvent` and `e.Drops` |
| `$world->getTile($pos)->getInventory()` | `w.Container(pos)` |
| `$player->setHealth()`, `heal()`, `attack()` | `p.SetHealth(20)`, `p.Heal(4, server.HealCustom)`, `p.Damage(4, server.ByCustom)` |
| `EntityDamageEvent`, `EntityDamageByEntityEvent` | `server.PlayerDamageEvent`; attacker in `e.Attacker` (or `nil`), final damage in `e.Final()`. |
| `PlayerDeathEvent`, `PlayerRespawnEvent` | `server.PlayerDeathEvent` with `e.Drops` and `e.KeepInventory`, and `server.PlayerRespawnEvent` with `e.To`. |
| `$player->getEffects()->add()` | `p.AddEffect(effect.Effect{Type: effect.Speed, Duration: 200, Amplifier: 1})` |
| `getHungerManager()`, `getXpManager()` | `p.SetHunger(20)`, `p.SetLevel(5)`, `p.AddXP(30)` |
| `$world->setBlock()`, `getBlock()` | `w.SetBlock(pos, block.Of("stone"))`, `w.Block(pos)` |
| `SimpleForm`, `ModalForm`, `CustomForm` | `server.Menu`, `server.Dialog`, `server.CustomForm` |
| `EntityTeleportEvent` to another world | `server.PlayerChangeWorldEvent` with `e.From` and `e.To`. |
| Boss bar | `p.SendBossBar(server.BossBar{Text: "…", Full: 0.5, Color: server.BarRed})`, `p.RemoveBossBar()` |
| Hiding HUD elements | `p.HideHUD(server.HUDFood)`, `p.ShowHUD()` |
| Locking movement, camera, or jumping | `p.LockInput(server.LockWalking, server.LockCamera)`; call with no arguments to unlock. |
| Coordinates, respawn without the death screen | `p.ShowCoordinates(true)`, `p.InstantRespawn(true)` |
| Name tag visible only to one viewer | `p.ViewPlayer(o, server.View{NameTag: "§aFriend"})` |
| `resetItemCooldown()`, `hasItemCooldown()` | `p.SetCooldown("minecraft:golden_apple", 100)`, `p.Cooldown(…)` |
| `$world->addParticle()`, `addSound()` | `w.Particle(pos, "minecraft:heart_particle")`, `w.PlaySound(pos, "random.levelup", 1, 1)` |
| NPC (`Human`) | `n := w.SpawnNPC(loc, "§aShop", skin)`, `n.OnClick = func(p *server.Player) {…}`, `n.Watches = 8` (look toward players), `n.Keep()` (persist in world). |
| Skin | `p.Skin()`, `server.LoadSkin("skin.png")`, `server.NewSkin(…)` |
| Floating text (`FloatingTextParticle`) | `t := w.SpawnText(pos, "Line 1\nLine 2")`, `t.SetText(…)`; per-viewer text: `p.ViewEntity(t, server.View{NameTag: "…"})`. |
| Mob | `m := w.SpawnMob("zombie", loc)`, `m.SetMaxHealth(100)`, `m.Drops`, `m.XP` |
| `$world->getEntities()`, `getNearbyEntities()` | `w.Entities()`, `w.EntitiesNear(pos, 10)` |
| `$world->dropExperience()` | `w.DropXP(pos, 30)` |
| Arrows and projectiles | `w.Launch(server.ArrowProjectile, p, pos, motion, stack)`, `server.PlayerShootBowEvent`, `server.ProjectileHitEvent` |
| `PlayerEntityInteractEvent`, entity damage | `server.PlayerClickEntityEvent`, `server.MobDamageEvent`, `server.MobDeathEvent` |
| `getCraftingManager()->registerShapedRecipe()` | `s.AddRecipe(&item.Recipe{Station: item.CraftingTable, Width: 2, Input: …, Output: …})`, `s.RemoveRecipes(…)`; players already online see the changes immediately. |
| `CraftItemEvent`, `FurnaceSmeltEvent`, `FurnaceBurnEvent`, `BrewItemEvent` | Same names in `server`. |
| `PlayerUseAnvilEvent`, `PlayerEnchantingOptionsRequestEvent` | `server.PlayerUseAnvilEvent`, `server.PlayerEnchantOptionsEvent` |
| Explosion (`Explosion`), TNT | `w.Explode(pos, 4, true)` (last argument enables block destruction), `w.SpawnTNT(pos, 80)`, `server.EntityPreExplodeEvent`, `server.ExplodeEvent` with `e.Blocks`. |
| `BlockGrowEvent`, `StructureGrowEvent`, `BlockSpreadEvent`, `BlockFormEvent`, `BlockMeltEvent`, `LeavesDecayEvent`, `BlockBurnEvent` | Same names in `server`. |
| `$world->scheduleDelayedBlockUpdate()` | `w.Schedule(pos, 20)` |
| `getFullLightAt()`, `getBlockLightAt()` | `w.Light(pos)`, `w.BlockLight(pos)`, `w.SkyLight(pos)` |
| Falling sand (`FallingBlock`) | `w.SpawnFallingBlock(pos, block.Of("sand"))` |
| `chunk-ticking` in `pocketmine.yml` | Same setting in `corelight.yml`, per world; in a plugin: `w.NothingGrows = false`. |
| World whose changes are not saved | `w.SetReadOnly(true)` or `read-only-worlds` in `corelight.yml`. |
| libasynql, `mysqli` | `ctx.MySQL()` with `server.AsyncFor`; [databases](14-database.md). |
| InvMenu | `server.NewChestMenu("Title", 27)`, `p.OpenMenu(m)`; [chest menus](08-chest-menu.md). |
| Customies | `item.Register(…)`, `block.Register(…)`; custom [items](15-custom-items.md) and [blocks](16-custom-blocks.md). |
| `/timings on`, `/timings paste` | `/timings 60`; the result is a file in `timings/` ([Performance](20-performance.md)) |
| `plugin.yml`: `depend`, `permissions`, `commands` | `Plugin.Depend`, `s.AddPermission`, `ctx.AddCommand` |
