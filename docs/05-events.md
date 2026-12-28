<div dir="rtl">

# ۵. رویدادها

[فهرست راهنما](../GUIDE.md)

</div>

```go
server.On(ctx, server.Normal, func(e *server.BlockBreakEvent) {
	if e.World.Name() == "lobby" {
		e.Cancel()
	}
})
```

<div dir="rtl">

- نوع ورودی تابع می‌گوید کدام رویداد را می‌خواهید.
- ترتیب: `Lowest`، `Low`، `Normal`، `High`، `Highest`، `Monitor`. آخری فقط برای دیدن است و نباید چیزی را عوض کند.
- `e.Cancel()` جلوی کار را می‌گیرد، در رویدادهایی که ✔ دارند. اگر پلاگین دیگری قبلاً لغو کرده باشد، تابع شما صدا نمی‌شود؛ برای دیدن آن‌ها هم `server.OnAll`.
- رویداد قبل از انجام کار می‌آید. برای کاری که باید بعدش باشد: `ctx.LaterFor(e.Player, 1, …)`.
- کد رویداد در حلقه‌ی همان دنیا اجرا می‌شود؛ [حلقه‌ها](04-loops.md). کار کند داخلش نگذارید.
- چیزهایی که نوشته شده «قابل تغییر»، با عوض کردن فیلد اثر می‌گذارند.

## ورود، خروج، چت

| رویداد | لغو | فیلدها |
|---|---|---|
| `PlayerPreLoginEvent` | با `Refuse` | `Login`؛ قبل از ورود، هنوز بازیکنی نیست. متن در `Refuse` ورود را رد می‌کند. |
| `PlayerLoginEvent` | با `Refuse` | `Player` |
| `PlayerJoinEvent` | | `Player`، `Message` (قابل تغییر، خالی یعنی هیچ) |
| `PlayerQuitEvent` | | `Player`، `Message` (قابل تغییر)، `Reason` |
| `PlayerKickEvent` | ✔ | `Player`، `Reason` |
| `PlayerChatEvent` | ✔ | `Player`، `Message`، `Format`، `Recipients` (قابل تغییر) |
| `CommandEvent` | ✔ | `Sender`، `Line` |

شکل چت:

</div>

```go
server.On(ctx, server.Normal, func(e *server.PlayerChatEvent) {
	e.Format = func(p *server.Player, message string) string { return "§7[Member] §f" + p.DisplayName() + "§7: " + message }
})
```

<div dir="rtl">

## حرکت و حالت

| رویداد | لغو | فیلدها |
|---|---|---|
| `PlayerMoveEvent` | ✔ | `Player`، `From`، `To`؛ خیلی زیاد صدا می‌شود، سبک نگهش دارید |
| `PlayerTeleportEvent` | ✔ | `Player`، `From`، `To` |
| `PlayerChangeWorldEvent` | | `Player`، `From`، `To`؛ در دنیای تازه |
| `PlayerMotionEvent` | ✔ | `Player`، `Motion` |
| `PlayerJumpEvent` | | `Player` |
| `PlayerToggleSneakEvent`، `PlayerToggleSprintEvent` | | `Player`، `On` |
| `PlayerToggleFlightEvent` | ✔ | `Player`، `On` |
| `PlayerGameModeChangeEvent` | ✔ | `Player`، `Mode` |

## جان و جنگ

| رویداد | لغو | فیلدها |
|---|---|---|
| `PlayerDamageEvent` | ✔ | `Player`، `Cause`، `Attacker` (یا `nil`)، `Projectile`، `Base` (قابل تغییر)، `Modifiers`، `Knockback`، `Cooldown`؛ مقدار آخر `e.Final()` |
| `PlayerDeathEvent` | | `Player`، `Killer` (یا `nil`)، `Cause`، `Drops`، `KeepInventory`، `KeepXP`، `XP`، `Message`، `ScreenMessage` (قابل تغییر) |
| `PlayerRespawnEvent` | | `Player`، `To` (قابل تغییر) |
| `PlayerHealEvent` | ✔ | `Player`، `Amount`، `Cause` |
| `PlayerExhaustEvent` | ✔ | `Player`، `Amount`، `Cause`؛ گرسنه شدن |
| `PlayerExperienceChangeEvent` | ✔ | `Player`، `Level`، `Progress` |
| `PlayerEffectAddEvent`، `PlayerEffectRemoveEvent` | ✔ | `Player`، `Effect` |
| `PlayerIgniteEvent` | ✔ | `Player`، `Seconds` |

علت‌ها (`Cause`): `ByCustom`، `ByContact`، `ByAttack`، `ByProjectile`، `BySuffocation`، `ByFall`، `ByFire`، `ByFireTick`، `ByLava`، `ByDrowning`، `ByExplosion`، `ByVoid`، `BySuicide`، `ByMagic`، `ByStarvation`، `ByFallingBlock`.

## کلیک، آیتم، اینونتوری

| رویداد | لغو | فیلدها |
|---|---|---|
| `PlayerInteractEvent` | ✔ | `Player`، `World`، `Pos`، `Block`، `Face`، `Left` (کلیک چپ)، `Item`؛ کلیک روی بلاک |
| `PlayerItemUseEvent` | ✔ | `Player`، `Item`؛ کلیک در هوا |
| `PlayerInteractPlayerEvent` | | `Player`، `Target`، `Item` |
| `PlayerClickEntityEvent` | ✔ | `Player`، `Entity`، `Attack`، `Item` |
| `PlayerItemHeldEvent` | ✔ | `Player`، `Slot`، `Item` |
| `PlayerItemConsumeEvent` | ✔ | `Player`، `Item`، `Leaves` |
| `PlayerDropItemEvent` | ✔ | `Player`، `Item` |
| `PlayerPickupItemEvent` | ✔ | `Player`، `Item` |
| `PlayerPickupProjectileEvent` | ✔ | `Player`، `Projectile`، `Item` |
| `PlayerBlockPickEvent` | ✔ | `Player`، `Item` |
| `PlayerBucketEmptyEvent`، `PlayerBucketFillEvent` | ✔ | `Player`، `World`، `Pos`، `Block`، `Bucket`، `Result` |
| `InventoryOpenEvent` | ✔ | `Player`، `World`، `Pos`، `Inventory` |
| `InventoryCloseEvent` | | همان‌ها |
| `InventoryTransactionEvent` | ✔ | `Player`، `Changes`، `Dropped`، `Destroyed`؛ هر جابه‌جایی آیتم |

## ساختن

| رویداد | لغو | فیلدها |
|---|---|---|
| `CraftItemEvent` | ✔ | `Player`، `Station`، `Recipe` (شاید `nil`)، `Times`، `Input`، `Output` |
| `PlayerEnchantOptionsEvent` | | `Player`، `Item`، `Options` (قابل تغییر) |
| `PlayerUseAnvilEvent` | ✔ | `Player`، `Item`، `Material`، `Result`، `Cost` (قابل تغییر) |
| `FurnaceBurnEvent` | ✔ | `World`، `Pos`، `Fuel`، `Time` (قابل تغییر) |
| `FurnaceSmeltEvent` | ✔ | `World`، `Pos`، `Source`، `Result` (قابل تغییر) |
| `BrewItemEvent` | ✔ | `World`، `Pos`، `Ingredient`، `Source`، `Result` (قابل تغییر) |

## بلاک

| رویداد | لغو | فیلدها |
|---|---|---|
| `BlockBreakEvent` | ✔ | `Player`، `World`، `Pos`، `Block`، `Item`، `Drops`، `XP` (قابل تغییر) |
| `BlockPlaceEvent` | ✔ | `Player`، `World`، `Pos`، `Block` (قابل تغییر)، `Item`، `Against` |
| `SignChangeEvent` | ✔ | `Player`، `World`، `Pos`، `Back`، `Lines`، `Color`، `Glowing` (سه‌تای آخر قابل تغییر)؛ نوشتن، رنگ زدن یا درخشان کردن تابلو |
| `BlockGrowEvent`، `BlockSpreadEvent`، `BlockFormEvent`، `BlockMeltEvent`، `BlockDeathEvent` | ✔ | `World`، `Pos`، `Old`، `New` (قابل تغییر) |
| `StructureGrowEvent` | ✔ | `World`، `Pos`، `Blocks`، `Player`؛ درخت |
| `LeavesDecayEvent` | ✔ | `World`، `Pos`، `Block` |
| `BlockBurnEvent` | ✔ | `World`، `Pos`، `Block`، `Fire` |
| `FarmlandHydrationEvent`، `FarmlandTrampleEvent` | ✔ | `World`، `Pos` |
| `PressurePlateUpdateEvent` | ✔ | `World`، `Pos`، `On`، `By` |
| `BeaconActivateEvent` | ✔ | `World`، `Pos`، `Level`، `Range` (قابل تغییر)، `Effects`؛ هر چهار ثانیه |
| `BellRingEvent` | ✔ | `World`، `Pos`، `Player` (یا `nil` اگر تیر خورده باشد) |
| `SpongeAbsorbEvent` | ✔ | `World`، `Pos`، `Water` (قابل تغییر) |
| `BlockTeleportEvent` | ✔ | `World`، `Pos`، `To` (قابل تغییر)، `Teleport`؛ تخم اژدها |

## خواب، کتاب، دیگ

| رویداد | لغو | فیلدها |
|---|---|---|
| `PlayerBedEnterEvent` | ✔ | `Player`، `World`، `Pos` |
| `PlayerBedLeaveEvent` | | `Player`، `World`، `Pos` |
| `NightSkipEvent` | ✔ | `World`؛ همه خوابیده‌اند و صبح می‌شود |
| `PlayerRespawnAnchorUseEvent` | ✔ | `Player`، `World`، `Pos`، `Explodes` (قابل تغییر) |
| `PlayerEditBookEvent` | ✔ | `Player`، `Old`، `New` (قابل تغییر)، `Signed` |
| `LecternPageChangeEvent` | ✔ | `Player`، `World`، `Pos`، `Page` (اولین صفحه ۰ است) |
| `CauldronUseEvent` | ✔ | `Player`، `World`، `Pos`، `Item`، `Result` (قابل تغییر)، `Level` |

## موجودات و انفجار

| رویداد | لغو | فیلدها |
|---|---|---|
| `MobSpawnEvent` | ✔ | `Mob`، `World` |
| `MobDamageEvent` | ✔ | `Mob`، `Cause`، `Attacker`، `Projectile`، `Amount`، `Knockback` |
| `MobDeathEvent` | | `Mob`، `Killer`، `Cause`، `Drops`، `XP` (قابل تغییر) |
| `PlayerShootBowEvent` | ✔ | `Player`، `Bow`، `Arrow` |
| `ProjectileLaunchEvent` | ✔ | `Projectile`، `Player` |
| `ProjectileHitEvent` | | `Projectile`، `Player`، `Mob`، `Block`، `At` |
| `ItemSpawnEvent` | | `Item` |
| `ItemDespawnEvent` | ✔ | `Item` |
| `EntityBlockChangeEvent` | ✔ | `Entity`، `World`، `Pos`، `Old`، `New` |
| `EntityPreExplodeEvent` | ✔ | `Entity`، `Radius`، `Blocks` (قابل تغییر) |
| `FireworkExplodeEvent` | ✔ | `Rocket`؛ لغو یعنی بی‌صدا ناپدید شود |
| `ExplodeEvent` | ✔ | `World`، `Entity`، `At`، `Blocks`، `Yield` (قابل تغییر) |

## دنیا و شبکه

| رویداد | لغو | فیلدها |
|---|---|---|
| `WorldLoadEvent` | | `World` |
| `WorldUnloadEvent` | ✔ | `World` |
| `PacketReceiveEvent`، `PacketSendEvent` | ✔ | `Player`، `Packet`؛ [شبکه](17-network.md) |

## رویداد خودتان

یک پلاگین می‌تواند رویداد بسازد تا پلاگین‌های دیگر جلویش را بگیرند:

</div>

```go
type LevelUpEvent struct {
	server.Cancellable
	Player *server.Player
	Level  int
}

func levelUp(s *server.Server, p *server.Player, level int) {
	if server.Call(s, &LevelUpEvent{Player: p, Level: level}).Cancelled() {
		return
	}
	p.Messagef("Level %d!", level)
}
```
