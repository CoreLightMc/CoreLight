<div dir="rtl">

# ۴. چند هسته‌ای: کد کجا اجرا می‌شود

[فهرست راهنما](../GUIDE.md)

**این مهم‌ترین صفحه‌ی راهنماست.** بیشتر باگ‌های سخت از رعایت نکردن همین‌ها می‌آید.

هر دنیا یک «حلقه» دارد که ۲۰ بار در ثانیه می‌چرخد، و دنیاها هم‌زمان روی هسته‌های مختلف CPU اجرا می‌شوند. خود سرور هم یک حلقه دارد.

## چه کدی در کدام حلقه است

| کد | حلقه |
|---|---|
| رویداد، دستور، فرم و منوی یک بازیکن | دنیای همان بازیکن |
| رویداد بلاک، موب و پرتابی | دنیای خودشان |
| `Enable`، `Disable`، `ctx.Every`، `ctx.Later`، نتیجه‌ی `server.Async` | سرور |
| `ctx.EveryFor(p, …)`، `ctx.LaterFor(p, …)`، نتیجه‌ی `server.AsyncFor(ctx, p, …)` | دنیای `p`، هر جا که الان باشد |
| دستوری که از کنسول آمده | سرور |

## قانون‌ها

1. **بازیکن، دنیا، موجود و اینونتوری را فقط در حلقه‌ی خودش استفاده کنید.** برای بازیکن یا دنیای دیگر: `Do`.

</div>

```go
// همه‌ی بازیکن‌های سرور را شفا بده
for _, o := range s.Players() {
	o.Do(func() { o.SetHealth(o.MaxHealth()) })
}
w.Do(func() { w.SetBlock(at, block.Of("stone")) })
```

<div dir="rtl">

2. **`Do` منتظر نمی‌ماند.** کار کمی بعد انجام می‌شود. نتیجه را داخل همان تابع استفاده کنید، نه در خط بعدش.

3. **کار کند هرگز در حلقه نباشد:** دیتابیس، وب، فایل بزرگ، `time.Sleep`. از [`server.Async` و `server.AsyncFor`](13-tasks.md) استفاده کنید.

4. **متغیر مشترک قفل می‌خواهد.** رویدادهای دو دنیا واقعاً هم‌زمان اجرا می‌شوند. `map` بدون قفل سرور را خاموش می‌کند.

</div>

```go
type kills struct {
	mu sync.Mutex
	n  map[string]int
}

func (k *kills) add(name string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.n[name]++
	return k.n[name]
}
```

<div dir="rtl">

5. **وقتی قفل دست شماست، سرور را صدا نزنید** (`Broadcast`، `Teleport`، …). اول مقدار را بردارید، قفل را باز کنید، بعد کار کنید.

6. **`Wait` را در رویداد به کار نبرید.** در حلقه‌ی یک دنیا panic می‌دهد. `Do` بزنید.

## از همه‌جا مجاز

`p.Name()`، `p.Online()`، `p.SendMessage()` و بقیه‌ی پیام‌ها، `SendTitle`، `SendForm`، `SetSidebar`، `SendBossBar`، `s.Players()`، `s.Player(name)`، `s.World(name)`، `s.Broadcast()`، و `Do`.

## دو بازیکن در یک کار

بازیکن دیگر شاید در دنیای دیگری باشد. اول چیزهای خودتان را بخوانید، بعد به حلقه‌ی او بروید:

</div>

```go
name, target := p.Name(), s.Player("Steve")
if target == nil {
	return errors.New("this player isn't online")
}
target.Do(func() {
	target.Give(item.Must("diamond", 1))
	target.SendMessage("§aیک الماس از " + name)
})
```

<div dir="rtl">

در دستورها `s.With(by, target, func() error {…})` همین کار را می‌کند و خطا را هم به فرستنده نشان می‌دهد.

## رفتن به دنیای دیگر

`p.Teleport` به دنیای دیگر بعد از تمام شدن همین رویداد یا دستور انجام می‌شود. ادامه‌ی کار در دنیای تازه:

</div>

```go
arena := s.World("arena")
if arena == nil {
	return errors.New("the arena isn't loaded")
}
p.TeleportThen(arena.SpawnLocation(), func() { // در حلقه‌ی arena
	p.SetGameMode(server.Adventure)
	p.SendTitle("§cبجنگ!", "", 5, 30, 5)
})
```

<div dir="rtl">

موقع رفتن به دنیای دیگر، بازی یک لحظه صفحه‌ی بارگذاری نشان می‌دهد تا چیزی از دنیای قبلی روی صفحه نماند. فرم، عنوان (`SendTitle`) و اعلانی (`SendToast`) که در این لحظه بفرستید صبر می‌کند و بعد از آن نشان داده می‌شود. `OpenMenu` تا آن موقع `false` برمی‌گرداند. در این مدت کسی نمی‌تواند به بازیکن آسیب بزند.

</div>
