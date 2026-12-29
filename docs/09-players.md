# 9. Players

[Guide index](GUIDE.md)

Use all these methods on the player's world loop, except those listed on the [Loops page](04-loops.md).

## Finding players

`s.Players()` returns all players, `s.Player("Steve")` matches a full name, `s.FindPlayer("ste")` matches a prefix, and `w.Players()` lists players in a world. A missing player returns `nil`.

Names may change; for long-term storage `p.XUID()` is preferable (empty without `xbox-auth` and a trusted proxy).

## Messages and display

```go
p.SendMessage("§aHello")
p.Messagef("You have %d coins", 5)
p.SendTip("over the hotbar")
p.SendActionBar("action bar")
p.SendTitle("§6Title", "subtitle", 10, 40, 10) // Ticks: fade in, stay, fade out.
p.SendToast("Quest", "Finished!")
p.SetSidebar("§lMy server", "Coins: 5", "", "example.com") // Omit lines to clear.
p.SendBossBar(server.BossBar{Text: "Boss", Full: 0.5, Color: server.BarRed})
p.RemoveBossBar()
p.PlaySound("random.levelup", 1, 1)
```

## Health, hunger, experience and effects

```go
p.SetMaxHealth(40)
p.SetHealth(40)
p.Heal(4, server.HealCustom)
p.Damage(2, server.ByCustom)
p.SetHunger(20)
p.SetLevel(5)
p.AddXP(30)
p.AddEffect(effect.Effect{Type: effect.Speed, Duration: 10 * 20, Amplifier: 1}) // Speed II for 10 seconds.
p.ClearEffects()
```

Two health points equal one heart. `effect.Forever` is an effect with no expiry.

## Location and movement

```go
l := p.Location() // l.World, l.Pos, l.Yaw, l.Pitch
p.Teleport(server.Location{World: w, Pos: server.Vec3{X: 0.5, Y: 65, Z: 0.5}, Yaw: 90})
p.SetMotion(server.Vec3{Y: 1}) // Launch upward, in blocks per tick.
p.SetSpeed(0.15)               // Normal speed is 0.1.
p.SetGameMode(server.Creative)
p.SetAllowFlight(true)
p.SetImmobile(true)
p.LockInput(server.LockWalking, server.LockCamera) // No arguments unlocks input.
p.SetSpawn(&l)
```

## Names and visibility

`p.SetNameTag` sets the overhead name, `p.SetDisplayName` sets the chat name, and `p.SetScoreTag` sets the line below the name. `p.ViewPlayer(o, server.View{NameTag: "§aFriend"})` changes `o`'s name only for `p`. `p.HidePlayer(o)` and `p.ShowPlayer(o)` hide or show a player for one viewer.

## Game HUD

`p.HideHUD(server.HUDFood, server.HUDHealth)` and `p.ShowHUD()`; `p.ShowCoordinates(true)`; `p.InstantRespawn(true)`; `p.Sleeping()` checks whether the player is asleep and `p.WakeUp()` wakes them.

## Items

`p.Give(…)` places items in the inventory and drops anything that does not fit in front of the player. See [Items](10-items.md) for more.

## Cooldowns

```go
if left := p.Cooldown("myserver:dash"); left > 0 {
	p.SendTip(fmt.Sprintf("Wait %.1f s", float64(left)/20))
	return nil
}
p.SetCooldown("myserver:dash", 5*20)
```

## Kicking and transferring players

`p.Kick("reason")`, `p.Disconnect("message")`, `p.Transfer("play.example.com", 19132)`.
