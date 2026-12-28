<div dir="rtl">

# ۱۸. اگر از PocketMine می‌آیید

[فهرست راهنما](../GUIDE.md)

پلاگین‌های PHP اجرا نمی‌شوند و باید با Go بازنویسی شوند. فرق اصلی این است که **دنیاها هم‌زمان اجرا می‌شوند**؛ اول [صفحه‌ی حلقه‌ها](04-loops.md) را بخوانید. معادل چیزهای آشنا:

| در PHP | اینجا |
|---|---|
| `PluginBase::onEnable` | `Plugin.Enable` |
| `Listener` و `@priority` | `server.On(ctx, server.High, func(e *server.…Event) {…})` |
| `$event->cancel()` | `e.Cancel()` |
| `scheduleRepeatingTask`، `scheduleDelayedTask` | برای بازیکن یا دنیا `ctx.EveryFor(p, 20, …)`، `ctx.LaterFor(w, 20, …)`؛ برای کل سرور `ctx.Every`، `ctx.Later` |
| `AsyncTask` | `server.AsyncFor(ctx, p, کارِ کند, نتیجه)`، `server.Async(…)` |
| `Config` | `ctx.Config("config.yml", پیش‌فرض, &متغیر)` |
| `$player->getInventory()`، `getArmorInventory()` | `p.Inventory()`، `p.Armor()`، `p.OffHand()`، `p.EnderChest()` |
| `VanillaItems::DIAMOND()->setCount(5)` | `item.Must("diamond", 5)` |
| `$inventory->addItem()`، `removeItem()` | `inv.Add(…)`، `inv.Remove(…)`؛ هرچه جا نشد یا نبود برمی‌گردد |
| `$world->dropItem()` | `w.DropItem(pos, stack, nil)` |
| `BlockPlaceEvent`، `BlockBreakEvent::setDrops()` | `server.BlockPlaceEvent`، `server.BlockBreakEvent` و `e.Drops` |
| `$world->getTile($pos)->getInventory()` | `w.Container(pos)` |
| `$player->setHealth()`، `heal()`، `attack()` | `p.SetHealth(20)`، `p.Heal(4, server.HealCustom)`، `p.Damage(4, server.ByCustom)` |
| `EntityDamageEvent`، `EntityDamageByEntityEvent` | `server.PlayerDamageEvent`؛ زننده در `e.Attacker` (یا `nil`) و مقدار نهایی `e.Final()` |
| `PlayerDeathEvent`، `PlayerRespawnEvent` | `server.PlayerDeathEvent` با `e.Drops` و `e.KeepInventory`، و `server.PlayerRespawnEvent` با `e.To` |
| `$player->getEffects()->add()` | `p.AddEffect(effect.Effect{Type: effect.Speed, Duration: 200, Amplifier: 1})` |
| `getHungerManager()`، `getXpManager()` | `p.SetHunger(20)`، `p.SetLevel(5)`، `p.AddXP(30)` |
| `$world->setBlock()`، `getBlock()` | `w.SetBlock(pos, block.Of("stone"))`، `w.Block(pos)` |
| `SimpleForm`، `ModalForm`، `CustomForm` | `server.Menu`، `server.Dialog`، `server.CustomForm` |
| `EntityTeleportEvent` به دنیای دیگر | `server.PlayerChangeWorldEvent` با `e.From` و `e.To` |
| باس‌بار | `p.SendBossBar(server.BossBar{Text: "…", Full: 0.5, Color: server.BarRed})`، `p.RemoveBossBar()` |
| مخفی کردن بخش‌های صفحه | `p.HideHUD(server.HUDFood)`، `p.ShowHUD()` |
| قفل حرکت، دوربین، پرش | `p.LockInput(server.LockWalking, server.LockCamera)`، و بدون ورودی برای باز کردن |
| مختصات، برگشت بدون صفحه‌ی مرگ | `p.ShowCoordinates(true)`، `p.InstantRespawn(true)` |
| اسم بالای سر، فقط برای یک بیننده | `p.ViewPlayer(o, server.View{NameTag: "§aدوست"})` |
| `resetItemCooldown()`، `hasItemCooldown()` | `p.SetCooldown("minecraft:golden_apple", 100)`، `p.Cooldown(…)` |
| `$world->addParticle()`، `addSound()` | `w.Particle(pos, "minecraft:heart_particle")`، `w.PlaySound(pos, "random.levelup", 1, 1)` |
| NPC (`Human`) | `n := w.SpawnNPC(loc, "§aفروشگاه", skin)`، `n.OnClick = func(p *server.Player) {…}`، `n.Watches = 8` (نگاه کردن به بازیکن)، `n.Keep()` (ذخیره در مپ) |
| اسکین | `p.Skin()`، `server.LoadSkin("skin.png")`، `server.NewSkin(…)` |
| متن شناور (`FloatingTextParticle`) | `t := w.SpawnText(pos, "خط ۱\nخط ۲")`، `t.SetText(…)`، متن جدا برای یک نفر: `p.ViewEntity(t, server.View{NameTag: "…"})` |
| موب | `m := w.SpawnMob("zombie", loc)`، `m.SetMaxHealth(100)`، `m.Drops`، `m.XP` |
| `$world->getEntities()`، `getNearbyEntities()` | `w.Entities()`، `w.EntitiesNear(pos, 10)` |
| `$world->dropExperience()` | `w.DropXP(pos, 30)` |
| تیر و پرتابی | `w.Launch(server.ArrowProjectile, p, pos, motion, stack)`، `server.PlayerShootBowEvent`، `server.ProjectileHitEvent` |
| `PlayerEntityInteractEvent`، ضربه به موجودات | `server.PlayerClickEntityEvent`، `server.MobDamageEvent`، `server.MobDeathEvent` |
| `getCraftingManager()->registerShapedRecipe()` | `s.AddRecipe(&item.Recipe{Station: item.CraftingTable, Width: 2, Input: …, Output: …})`، `s.RemoveRecipes(…)`؛ بازیکن‌های داخل بازی هم همان لحظه می‌بینند |
| `CraftItemEvent`، `FurnaceSmeltEvent`، `FurnaceBurnEvent`، `BrewItemEvent` | با همان نام‌ها در `server` |
| `PlayerUseAnvilEvent`، `PlayerEnchantingOptionsRequestEvent` | `server.PlayerUseAnvilEvent`، `server.PlayerEnchantOptionsEvent` |
| انفجار (`Explosion`)، TNT | `w.Explode(pos, 4, true)` (آخری: بلاک‌ها هم خراب شوند)، `w.SpawnTNT(pos, 80)`، `server.EntityPreExplodeEvent`، `server.ExplodeEvent` با `e.Blocks` |
| `BlockGrowEvent`، `StructureGrowEvent`، `BlockSpreadEvent`، `BlockFormEvent`، `BlockMeltEvent`، `LeavesDecayEvent`، `BlockBurnEvent` | با همان نام‌ها در `server` |
| `$world->scheduleDelayedBlockUpdate()` | `w.Schedule(pos, 20)` |
| `getFullLightAt()`، `getBlockLightAt()` | `w.Light(pos)`، `w.BlockLight(pos)`، `w.SkyLight(pos)` |
| شن در حال افتادن (`FallingBlock`) | `w.SpawnFallingBlock(pos, block.Of("sand"))` |
| `chunk-ticking` در `pocketmine.yml` | همان در `server.yml`، برای هر دنیا جدا؛ در پلاگین `w.NothingGrows = false` |
| مپی که تغییرش ذخیره نشود | `w.SetReadOnly(true)` یا `read-only-worlds` در `server.yml` |
| libasynql، `mysqli` | `ctx.MySQL()` با `server.AsyncFor`؛ [دیتابیس](14-database.md) |
| InvMenu | `server.NewChestMenu("عنوان", 27)`، `p.OpenMenu(m)`؛ [منوی صندوقی](08-chest-menu.md) |
| Customies | `item.Register(…)`، `block.Register(…)`؛ [آیتم](15-custom-items.md) و [بلاک](16-custom-blocks.md) سفارشی |
| `plugin.yml`: `depend`، `permissions`، `commands` | `Plugin.Depend`، `s.AddPermission`، `ctx.AddCommand` |

</div>
