<div dir="rtl">

# ۱۵. آیتم سفارشی

[فهرست راهنما](../GUIDE.md)

نمونه‌ی کامل با عکس: [examples/ruby](../examples/ruby/ruby.go).

</div>

```go
//go:embed images/ruby.png
var rubyImage []byte

//go:embed images/ruby_sword.png
var swordImage []byte

var (
	Ruby = item.Register(item.Custom{Name: "myserver:ruby", Title: "Ruby", Texture: block.Image(rubyImage)})

	Sword = item.Register(item.Custom{Name: "myserver:ruby_sword", Title: "Ruby Sword", Texture: block.Image(swordImage),
		Tool: block.Sword, Level: block.DiamondLevel, Damage: 10, Durability: 2000, Repair: "myserver:ruby"})
)
```

<div dir="rtl">

(در فایل باید `import _ "embed"` هم باشد.)

- عکس‌ها PNG هستند، معمولاً ۱۶ در ۱۶. **ریسورس پک را سرور خودش می‌سازد** و به بازیکن می‌فرستد؛ در `run/custom_pack.zip` هم نوشته می‌شود.
- ثبت باید در متغیر package یا `init` باشد. در `Enable` دیر است و سرور خطا می‌دهد.
- اسم باید پیشوند خودتان را داشته باشد و **هرگز عوض نشود**؛ مپ و فایل بازیکن‌ها آیتم را با آن می‌شناسند.
- آیتم در منوی creative، `/give` و دستور ساخت هم هست. در کد: `Ruby.WithCount(5)` یا `item.Must("myserver:ruby", 5)`.

| فیلد | معنی |
|---|---|
| `Max` | چند تا در یک خانه؛ پیش‌فرض ۶۴ |
| `Tool`، `Level`، `Speed` | نوع ابزار، جنس، سرعت کندن |
| `Damage`، `Durability`، `Enchantability`، `Repair` | ضربه، دوام، انچنت، آیتم تعمیر |
| `Armor` | زره: `&item.Armor{Slot: 0, Points: 4, Worn: png}` |
| `Food` | غذا: `&item.Food{Hunger: 6, Saturation: 8, Gives: …}` |
| `Cooldown`، `Fuel` | تیک صبر بعد از استفاده، تیک سوختن در کوره |
| `Glint`، `Held`، `OffHand` | درخشش، گرفتن مثل ابزار، دست چپ |
| `Category`، `Group`، `NotInMenu` | جا در منوی creative |
| `Components` | کامپوننت‌های دیگر خود بازی |

عکس آماده‌ی یک ریسورس پک: `Texture: block.Named("my_texture")`.

## کار کردن با کلیک

</div>

```go
server.On(ctx, server.Normal, func(e *server.PlayerItemUseEvent) {
	if e.Item.Name != "myserver:wand" {
		return
	}
	e.Cancel()
	e.Player.SetMotion(server.Vec3{Y: 0.8})
})
```

<div dir="rtl">

## پشت پراکسی

بعضی پراکسی‌ها پک‌ها را خودشان می‌فرستند. در آن صورت `run/custom_pack.zip` را در پوشه‌ی پک‌های پراکسی کپی کنید و با هر تغییر عکس دوباره بگذارید. آیتم‌ها و بلاک‌های همه‌ی سرورهای پشت یک پراکسی باید یکی باشند، چون بازی لیستشان را فقط موقع ورود می‌گیرد.

</div>
