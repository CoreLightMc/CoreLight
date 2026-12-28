<div dir="rtl">

# ۸. منوی صندوقی

[فهرست راهنما](../GUIDE.md)

منویی که شکل صندوق دارد. نمونه‌ی کامل: [examples/shop](../examples/shop/shop.go).

</div>

```go
m := server.NewChestMenu("§2Shop", 27)
m.Button(13, item.Must("diamond", 1).WithCustomName("§bDiamond").WithLore("§75 emeralds"), func(c *server.Click) {
	price := item.Must("emerald", 5)
	if !c.Player.Inventory().Contains(price) {
		c.Player.SendMessage("§cNot enough emeralds")
		return
	}
	c.Player.Inventory().Remove(price)
	c.Player.Give(item.Must("diamond", 1))
})
p.OpenMenu(m)
```

<div dir="rtl">

- اندازه: `27` (صندوق)، `54` (صندوق بزرگ)، `9` (۳ در ۳) یا `5` (هاپر). جای خانه‌ها از ۰ شروع می‌شود.
- **بازیکن هیچ‌چیز را نمی‌تواند بردارد یا بگذارد** مگر خودتان اجازه بدهید. آیتم دکمه سر جایش می‌ماند.
- عوض کردن صفحه: `m.Reset()`، بعد دوباره `Button`؛ لازم نیست پنجره بسته شود.
- `m.SetItem(slot, stack)` آیتم بدون دکمه می‌گذارد (مثلاً شیشه برای پر کردن).
- بستن: `p.CloseWindow()`.
- برای هر بازیکن یک منوی تازه بسازید. یک منوی مشترک فقط بین بازیکن‌های **یک دنیا** ممکن است؛ در غیر این صورت `OpenMenu` مقدار `false` می‌دهد.

## منویی که آیتم می‌گیرد

</div>

```go
m := server.NewChestMenu("Trash", 27)
m.OnClick = func(c *server.Click) { // خانه‌های بدون دکمه
	if !c.New.Empty() { // گذاشتن، نه برداشتن
		c.Allow()
	}
}
m.OnClose = func(p *server.Player) {
	for _, s := range m.Items() {
		if !s.Empty() {
			p.Messagef("§7Thrown away: %d x %s", s.Count, s.Name)
		}
	}
}
p.OpenMenu(m)
```

<div dir="rtl">

آیتم‌هایی که در منو می‌مانند با بسته شدنش برنمی‌گردند؛ در `OnClose` خودتان با `p.Give(…)` پسشان بدهید یا ذخیره کنید.

</div>
