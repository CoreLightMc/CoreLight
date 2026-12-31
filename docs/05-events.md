# 5. Events

[Guide index](GUIDE.md)

CoreLight announces joins and departures in yellow using the player display name. Edit the event message to replace it or clear it to suppress it. Avoid broadcasting a second copy. The console logs the connection separately.

```go
server.On(ctx, server.Normal, func(e *server.BlockBreakEvent) {
	if e.World.Name() == "lobby" {
		e.Cancel()
	}
})
```

- The callback's parameter type determines which event you want.
- Priority order: `Lowest`, `Low`, `Normal`, `High`, `Highest`, `Monitor`. The last is for observation only and must not change anything.
- `e.Cancel()` prevents the action in events marked ✔. If another plugin has already cancelled the event, your callback is skipped; use `server.OnAll` to observe those events too.
- Events occur before the action. For work that must happen afterward, use `ctx.LaterFor(e.Player, 1, …)`.
- Event code runs on the corresponding world loop; see [Loops](04-loops.md). Do not perform slow work in it.
- Fields marked "mutable" affect the outcome when changed.

## Login, logout and chat

| Event | Cancellation | Fields |
|---|---|---|
| `PlayerPreLoginEvent` | Via `Refuse` | `Login`; before login, no player exists yet. A message in `Refuse` rejects login. |
| `PlayerLoginEvent` | Via `Refuse` | `Player` |
| `PlayerJoinEvent` | | `Player`, `Message` (mutable; empty means no message) |
| `PlayerQuitEvent` | | `Player`, `Message` (mutable; empty means no message), `Reason` |
| `PlayerKickEvent` | ✔ | `Player`, `Reason` |
| `PlayerChatEvent` | ✔ | `Player`, `Message`, `Format`, `Recipients` (mutable) |
| `CommandEvent` | ✔ | `Sender`, `Line` |

Chat formatting:

```go
server.On(ctx, server.Normal, func(e *server.PlayerChatEvent) {
	e.Format = func(p *server.Player, message string) string { return "§7[Member] §f" + p.DisplayName() + "§7: " + message }
})
```

## Movement and state

| Event | Cancellation | Fields |
|---|---|---|
| `PlayerMoveEvent` | ✔ | `Player`, `From`, `To`; called very frequently; keep it lightweight |
| `PlayerTeleportEvent` | ✔ | `Player`, `From`, `To` |
| `PlayerChangeWorldEvent` | | `Player`, `From`, `To`; in the new world |
| `PlayerMotionEvent` | ✔ | `Player`, `Motion` |
| `PlayerJumpEvent` | | `Player` |
| `PlayerToggleSneakEvent`, `PlayerToggleSprintEvent` | | `Player`, `On` |
| `PlayerToggleFlightEvent` | ✔ | `Player`, `On` |
| `PlayerGameModeChangeEvent` | ✔ | `Player`, `Mode` |

## Health and combat

| Event | Cancellation | Fields |
|---|---|---|
| `PlayerDamageEvent` | ✔ | `Player`, `Cause`, `Attacker` (or `nil`), `Projectile`, `Base` (mutable), `Modifiers`, `Knockback`, `Cooldown`; final amount: `e.Final()` |
| `PlayerDeathEvent` | | `Player`, `Killer` (or `nil`), `Cause`, `Drops`, `KeepInventory`, `KeepXP`, `XP`, `Message`, `ScreenMessage` (mutable) |
| `PlayerRespawnEvent` | | `Player`, `To` (mutable) |
| `PlayerHealEvent` | ✔ | `Player`, `Amount`, `Cause` |
| `PlayerExhaustEvent` | ✔ | `Player`, `Amount`, `Cause`; hunger exhaustion |
| `PlayerExperienceChangeEvent` | ✔ | `Player`, `Level`, `Progress` |
| `PlayerEffectAddEvent`, `PlayerEffectRemoveEvent` | ✔ | `Player`, `Effect` |
| `PlayerIgniteEvent` | ✔ | `Player`, `Seconds` |

Causes (`Cause`): `ByCustom`, `ByContact`, `ByAttack`, `ByProjectile`, `BySuffocation`, `ByFall`, `ByFire`, `ByFireTick`, `ByLava`, `ByDrowning`, `ByExplosion`, `ByVoid`, `BySuicide`, `ByMagic`, `ByStarvation`, `ByFallingBlock`.

## Interactions, items and inventory

| Event | Cancellation | Fields |
|---|---|---|
| `PlayerInteractEvent` | ✔ | `Player`, `World`, `Pos`, `Block`, `Face`, `Left` (left click), `Item`; clicking a block |
| `PlayerItemUseEvent` | ✔ | `Player`, `Item`; clicking in the air |
| `PlayerInteractPlayerEvent` | | `Player`, `Target`, `Item` |
| `PlayerClickEntityEvent` | ✔ | `Player`, `Entity`, `Attack`, `Item` |
| `PlayerItemHeldEvent` | ✔ | `Player`, `Slot`, `Item` |
| `PlayerItemConsumeEvent` | ✔ | `Player`, `Item`, `Leaves` |
| `PlayerDropItemEvent` | ✔ | `Player`, `Item` |
| `PlayerPickupItemEvent` | ✔ | `Player`, `Item` |
| `PlayerPickupProjectileEvent` | ✔ | `Player`, `Projectile`, `Item` |
| `PlayerBlockPickEvent` | ✔ | `Player`, `Item` |
| `PlayerBucketEmptyEvent`, `PlayerBucketFillEvent` | ✔ | `Player`, `World`, `Pos`, `Block`, `Bucket`, `Result` |
| `InventoryOpenEvent` | ✔ | `Player`, `World`, `Pos`, `Inventory` |
| `InventoryCloseEvent` | | same fields |
| `InventoryTransactionEvent` | ✔ | `Player`, `Changes`, `Dropped`, `Destroyed`; any item movement |

## Crafting

| Event | Cancellation | Fields |
|---|---|---|
| `CraftItemEvent` | ✔ | `Player`, `Station`, `Recipe` (possibly `nil`), `Times`, `Input`, `Output` |
| `PlayerEnchantOptionsEvent` | | `Player`, `Item`, `Options` (mutable) |
| `PlayerUseAnvilEvent` | ✔ | `Player`, `Item`, `Material`, `Result`, `Cost` (mutable) |
| `FurnaceBurnEvent` | ✔ | `World`, `Pos`, `Fuel`, `Time` (mutable) |
| `FurnaceSmeltEvent` | ✔ | `World`, `Pos`, `Source`, `Result` (mutable) |
| `BrewItemEvent` | ✔ | `World`, `Pos`, `Ingredient`, `Source`, `Result` (mutable) |

## Blocks

| Event | Cancellation | Fields |
|---|---|---|
| `BlockBreakEvent` | ✔ | `Player`, `World`, `Pos`, `Block`, `Item`, `Drops`, `XP` (mutable) |
| `BlockPlaceEvent` | ✔ | `Player`, `World`, `Pos`, `Block` (mutable), `Item`, `Against` |
| `SignChangeEvent` | ✔ | `Player`, `World`, `Pos`, `Back`, `Lines`, `Color`, `Glowing` (last three mutable); writing, coloring or making a sign glow |
| `BlockGrowEvent`, `BlockSpreadEvent`, `BlockFormEvent`, `BlockMeltEvent`, `BlockDeathEvent` | ✔ | `World`, `Pos`, `Old`, `New` (mutable) |
| `StructureGrowEvent` | ✔ | `World`, `Pos`, `Blocks`, `Player`; tree |
| `LeavesDecayEvent` | ✔ | `World`, `Pos`, `Block` |
| `BlockBurnEvent` | ✔ | `World`, `Pos`, `Block`, `Fire` |
| `FarmlandHydrationEvent`, `FarmlandTrampleEvent` | ✔ | `World`, `Pos` |
| `PressurePlateUpdateEvent` | ✔ | `World`, `Pos`, `On`, `By` |
| `BeaconActivateEvent` | ✔ | `World`, `Pos`, `Level`, `Range` (mutable), `Effects`; every four seconds |
| `BellRingEvent` | ✔ | `World`, `Pos`, `Player` (or `nil` if struck by a projectile) |
| `SpongeAbsorbEvent` | ✔ | `World`, `Pos`, `Water` (mutable) |
| `BlockTeleportEvent` | ✔ | `World`, `Pos`, `To` (mutable), `Teleport`; dragon egg |

## Sleep, books and cauldrons

| Event | Cancellation | Fields |
|---|---|---|
| `PlayerBedEnterEvent` | ✔ | `Player`, `World`, `Pos` |
| `PlayerBedLeaveEvent` | | `Player`, `World`, `Pos` |
| `NightSkipEvent` | ✔ | `World`; all players are asleep and night is skipped |
| `PlayerRespawnAnchorUseEvent` | ✔ | `Player`, `World`, `Pos`, `Explodes` (mutable) |
| `PlayerEditBookEvent` | ✔ | `Player`, `Old`, `New` (mutable), `Signed` |
| `LecternPageChangeEvent` | ✔ | `Player`, `World`, `Pos`, `Page` (first page is 0) |
| `CauldronUseEvent` | ✔ | `Player`, `World`, `Pos`, `Item`, `Result` (mutable), `Level` |

## Entities and explosions

| Event | Cancellation | Fields |
|---|---|---|
| `MobSpawnEvent` | ✔ | `Mob`, `World` |
| `MobDamageEvent` | ✔ | `Mob`, `Cause`, `Attacker`, `Projectile`, `Amount`, `Knockback` |
| `MobDeathEvent` | | `Mob`, `Killer`, `Cause`, `Drops`, `XP` (mutable) |
| `PlayerShootBowEvent` | ✔ | `Player`, `Bow`, `Arrow` |
| `ProjectileLaunchEvent` | ✔ | `Projectile`, `Player` |
| `ProjectileHitEvent` | | `Projectile`, `Player`, `Mob`, `Block`, `At` |
| `ItemSpawnEvent` | | `Item` |
| `ItemDespawnEvent` | ✔ | `Item` |
| `EntityBlockChangeEvent` | ✔ | `Entity`, `World`, `Pos`, `Old`, `New` |
| `EntityPreExplodeEvent` | ✔ | `Entity`, `Radius`, `Blocks` (mutable) |
| `FireworkExplodeEvent` | ✔ | `Rocket`; cancelling makes it disappear silently |
| `ExplodeEvent` | ✔ | `World`, `Entity`, `At`, `Blocks`, `Yield` (mutable) |

## Worlds and network

| Event | Cancellation | Fields |
|---|---|---|
| `WorldLoadEvent` | | `World` |
| `WorldUnloadEvent` | ✔ | `World` |
| `PacketReceiveEvent`, `PacketSendEvent` | ✔ | `Player`, `Packet`; [Networking](17-network.md) |

## Your own events

A plugin can define an event so other plugins can cancel its action:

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
