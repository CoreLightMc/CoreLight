<div dir="rtl">

# ۱۲. موجودات: NPC، متن شناور، موب و تیر

[فهرست راهنما](../GUIDE.md)

همه در حلقه‌ی دنیای خودشان ساخته و استفاده شوند. اگر ساختن ممکن نباشد `nil` برمی‌گردد.

## NPC

</div>

```go
skin, err := server.LoadSkin(filepath.Join(ctx.Folder(), "shop.png")) // یا p.Skin()
if err != nil {
	return err
}
w.Do(func() {
	n := w.SpawnNPC(w.SpawnLocation(), "§aShop", skin)
	if n == nil {
		return
	}
	n.Watches = 8 // از ۸ بلاکی به بازیکن نگاه می‌کند
	n.OnClick = func(p *server.Player) { p.Server().Execute(p, "shop") }
	n.SetHeldItem(item.Must("emerald", 1))
})
```

<div dir="rtl">

NPC با خاموش شدن سرور از بین می‌رود و در `Enable` دوباره ساخته می‌شود. با `n.Keep()` در مپ ذخیره می‌شود، ولی `OnClick` ذخیره نمی‌شود.

## متن شناور

</div>

```go
t := w.SpawnText(pos, "§lWelcome\n§7line two")
if t != nil {
	t.SetText("§lNew text")
	p.ViewEntity(t, server.View{NameTag: "§aOnly you can read this"})
}
```

<div dir="rtl">

## موب

</div>

```go
m := w.SpawnMob("zombie", loc) // همه‌ی نوع‌ها: server.MobKinds()
if m != nil {
	m.SetNameTag("§cBoss")
	m.SetMaxHealth(200)
	m.SetHealth(200)
	m.Drops = []item.Stack{item.Must("diamond", 5)}
	m.XP = 100
}
```

<div dir="rtl">

موب‌ها هوش ندارند و راه نمی‌روند. حرکت را پلاگین می‌دهد: `m.LookAt(pos)`، `m.SetMotion(…)`، `m.Teleport(…)` در یک `ctx.EveryFor(w, …)`.

## تیر و پرتابی

</div>

```go
dir := p.Location().Direction()
eyes := p.Location().Pos
eyes.Y += 1.6
a := w.Launch(server.ArrowProjectile, p, eyes, server.Vec3{X: dir.X * 3, Y: dir.Y * 3, Z: dir.Z * 3}, item.Must("arrow", 1))
if a != nil {
	a.Damage = 5
}
```

<div dir="rtl">

## پیدا کردن و پاک کردن

</div>

```go
for _, e := range w.EntitiesNear(pos, 10) {
	if m, ok := e.(*server.Mob); ok {
		m.Kill()
	}
}
```

<div dir="rtl">

نوع‌ها: `*server.Mob`، `*server.NPC`، `*server.FloatingText`، `*server.DroppedItem`، `*server.Orb`، `*server.Projectile`، `*server.TNT`، `*server.FallingBlock`، `*server.Cloud`، `*server.Rocket`، `*server.Painting`، `*server.EndCrystal`. بازیکن‌ها موجود حساب نمی‌شوند؛ `w.Players()` را ببینید.

رویدادها: `MobDamageEvent`، `MobDeathEvent`، `MobSpawnEvent`، `PlayerClickEntityEvent`، `ProjectileHitEvent`، `PlayerShootBowEvent`.

## آتش‌بازی، نقاشی، کریستال

</div>

```go
star := nbt.NewCompound().SetTag("FireworkColor", nbt.ByteArray{1}).SetTag("FireworkFade", nbt.ByteArray{}).SetByte("FireworkType", 1) // ۱ قرمز است؛ شکل از ۰ تا ۴
show := nbt.NewCompound().SetByte("Flight", 1).SetTag("Explosions", nbt.NewList(star))
w.LaunchFirework(pos, item.Must("firework_rocket", 1).WithTag("Fireworks", show), nil)
w.SpawnPainting("Kebab", at, block.South) // اسم‌ها: server.Paintings()؛ at بلاکی است که رویش آویزان می‌شود
w.SpawnEndCrystal(pos)
```
