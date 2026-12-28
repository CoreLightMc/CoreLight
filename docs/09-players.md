<div dir="rtl">

# ۹. بازیکن

[فهرست راهنما](../GUIDE.md)

همه‌ی این‌ها در حلقه‌ی دنیای بازیکن استفاده شوند، جز آن‌هایی که در [صفحه‌ی حلقه‌ها](04-loops.md) گفته شده است.

## پیدا کردن

`s.Players()` همه، `s.Player("Steve")` اسم کامل، `s.FindPlayer("ste")` اول اسم، `w.Players()` بازیکن‌های یک دنیا. اگر نباشد `nil` است.

اسم می‌تواند عوض شود؛ برای ذخیره‌ی بلندمدت `p.XUID()` بهتر است (بدون `xbox-auth` و پراکسی خالی است).

## پیام و صفحه

</div>

```go
p.SendMessage("§aHello")
p.Messagef("You have %d coins", 5)
p.SendTip("over the hotbar")
p.SendActionBar("action bar")
p.SendTitle("§6Title", "subtitle", 10, 40, 10) // تیک: آمدن، ماندن، رفتن
p.SendToast("Quest", "Finished!")
p.SetSidebar("§lMy server", "Coins: 5", "", "example.com") // بدون خط، پاک می‌شود
p.SendBossBar(server.BossBar{Text: "Boss", Full: 0.5, Color: server.BarRed})
p.RemoveBossBar()
p.PlaySound("random.levelup", 1, 1)
```

<div dir="rtl">

## جان، غذا، تجربه، افکت

</div>

```go
p.SetMaxHealth(40)
p.SetHealth(40)
p.Heal(4, server.HealCustom)
p.Damage(2, server.ByCustom)
p.SetHunger(20)
p.SetLevel(5)
p.AddXP(30)
p.AddEffect(effect.Effect{Type: effect.Speed, Duration: 10 * 20, Amplifier: 1}) // سرعت ۲ برای ۱۰ ثانیه
p.ClearEffects()
```

<div dir="rtl">

دو جان یک قلب است. `effect.Forever` افکت بدون پایان است.

## جا و حرکت

</div>

```go
l := p.Location() // l.World، l.Pos، l.Yaw، l.Pitch
p.Teleport(server.Location{World: w, Pos: server.Vec3{X: 0.5, Y: 65, Z: 0.5}, Yaw: 90})
p.SetMotion(server.Vec3{Y: 1}) // پرتاب به بالا، بلاک در تیک
p.SetSpeed(0.15)               // معمولی 0.1
p.SetGameMode(server.Creative)
p.SetAllowFlight(true)
p.SetImmobile(true)
p.LockInput(server.LockWalking, server.LockCamera) // بدون ورودی، باز می‌شود
p.SetSpawn(&l)
```

<div dir="rtl">

## اسم و دیده شدن

`p.SetNameTag` اسم بالای سر، `p.SetDisplayName` اسم در چت، `p.SetScoreTag` خط زیر اسم. `p.ViewPlayer(o, server.View{NameTag: "§aFriend"})` اسم `o` را فقط برای `p` عوض می‌کند. `p.HidePlayer(o)` و `p.ShowPlayer(o)` بازیکن را برای یک نفر مخفی می‌کنند.

## صفحه‌ی بازی

`p.HideHUD(server.HUDFood, server.HUDHealth)` و `p.ShowHUD()`؛ `p.ShowCoordinates(true)`؛ `p.InstantRespawn(true)`. `p.Sleeping()` می‌گوید خوابیده است و `p.WakeUp()` بیدارش می‌کند.

## آیتم‌ها

`p.Give(…)` در اینونتوری می‌گذارد و هرچه جا نشد جلوی بازیکن می‌افتد. بقیه در [آیتم](10-items.md).

## کول‌داون

</div>

```go
if left := p.Cooldown("myserver:dash"); left > 0 {
	p.SendTip(fmt.Sprintf("Wait %.1f s", float64(left)/20))
	return nil
}
p.SetCooldown("myserver:dash", 5*20)
```

<div dir="rtl">

## بیرون کردن و فرستادن

`p.Kick("reason")`، `p.Disconnect("message")`، `p.Transfer("play.example.com", 19132)`.

</div>
