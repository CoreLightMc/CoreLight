<div dir="rtl">

# ۱۱. دنیا و بلاک

[فهرست راهنما](../GUIDE.md)

## دنیاها

`s.DefaultWorld()`، `s.World("mine")` (`nil` اگر باز نباشد)، `s.Worlds()`.

</div>

```go
arena, err := s.LoadWorld("arena") // از پوشه‌ی worlds؛ در حلقه‌ی سرور
if err != nil {
	return err
}
arena.SetReadOnly(true) // تغییرها ذخیره نمی‌شوند؛ بعد از بستن و باز کردن مثل روز اول است
arena.Do(func() {
	arena.SetTime(6000)
	arena.TimeStopped = true
	arena.NothingGrows = true
	arena.VoidY = 0
})
```

<div dir="rtl">

`s.CreateWorld(name, "flat", "", seed)` دنیای تازه می‌سازد (`normal`، `flat`، `void`، `nether`). `s.UnloadWorld(w, done)` ذخیره می‌کند و می‌بندد و بازیکن‌هایش را به دنیای اول می‌فرستد. این‌ها فایل می‌خوانند؛ در رویداد بازیکن صدایشان نزنید، `s.Do(…)` بزنید.

## بلاک

جای بلاک `world.BlockPos{X, Y, Z}` با عدد صحیح است و جای بازیکن `server.Vec3` با اعشار. `loc.Block()` بلاکِ یک جا را می‌دهد.

</div>

```go
at = world.BlockPos{X: 10, Y: 64, Z: 10}
if w.Block(at).Is(block.Of("stone")) { // Is: همان نوع، هر حالتی
	w.SetBlock(at, block.Of("oak_stairs").WithFacing(block.North))
	w.Update(at) // بلاک‌های کناری واکنش نشان بدهند
}
w.SetBlock(at, block.Air())
```

<div dir="rtl">

- `block.Of` برای اسم اشتباه panic می‌دهد؛ برای متن کاربر `block.Lookup(name)`.
- حالت بلاک: `id.Text("wood_type")`، `id.Int("growth")`، `id.Bit("open_bit")` و برای عوض کردن `WithText`، `WithInt`، `WithBit`.
- `w.Block` فقط برای چانک‌های باز سریع است؛ کارهای خیلی بزرگ (صدها هزار بلاک) را با `ctx.EveryFor(w, 1, …)` در چند تیک پخش کنید.
- `w.Break(at)` بلاک را می‌شکند و دراپ می‌اندازد.
- داده‌ی بلاک (تابلو، صندوق): `w.Tile(at)` یک کپی می‌دهد و `w.SetTile(at, t)` می‌گذارد.

## بقیه

</div>

```go
w.DropItem(pos, item.Must("diamond", 1), nil)
w.DropXP(pos, 30)
w.PlaySound(pos, "random.explode", 1, 1)
w.Particle(pos, "minecraft:heart_particle")
w.Explode(pos, 4, false) // false: بلاک‌ها خراب نشوند
if hit, ok := w.RayBlock(pos, server.Vec3{X: pos.X, Y: pos.Y - 10, Z: pos.Z}); ok {
	p.Messagef("Below you: %s", hit.ID.Name())
}
```

<div dir="rtl">

## محافظت از یک منطقه

</div>

```go
inside := func(at world.BlockPos) bool { return at.X >= -50 && at.X <= 50 && at.Z >= -50 && at.Z <= 50 }
server.On(ctx, server.High, func(e *server.BlockBreakEvent) {
	if inside(e.Pos) && !e.Player.HasPermission("spawn.build") {
		e.Cancel()
	}
})
server.On(ctx, server.High, func(e *server.BlockPlaceEvent) {
	if inside(e.Pos) && !e.Player.HasPermission("spawn.build") {
		e.Cancel()
	}
})
```

<div dir="rtl">

برای محافظت کامل `PlayerInteractEvent`، `PlayerBucketEmptyEvent`، `PlayerBucketFillEvent`، `ExplodeEvent` و `BlockBurnEvent` را هم بگیرید.

</div>
