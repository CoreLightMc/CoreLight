<div dir="rtl">

# ۱۶. بلاک سفارشی

[فهرست راهنما](../GUIDE.md)

قانون‌های ثبت و عکس مثل [آیتم سفارشی](15-custom-items.md) است. نمونه‌ی کامل: [examples/ruby](../examples/ruby/ruby.go).

</div>

```go
//go:embed images/ruby_ore.png
var oreImage []byte

var Ore = block.Register(block.Custom{
	Name: "myserver:ruby_ore", Title: "Ruby Ore", Texture: block.Image(oreImage), Sound: "stone",
	Hardness: 3, Tool: block.Pickaxe, Level: block.IronLevel,
	Drops: []block.Drop{{Item: "myserver:ruby", Min: 1, Max: 3}},
})
```

<div dir="rtl">

در کد مثل بلاک‌های دیگر است: `w.SetBlock(at, Ore)` و `e.Block.Is(Ore)`.

| فیلد | معنی |
|---|---|
| `Texture`، `Textures` | عکس همه‌ی طرف‌ها، یا جدا: `up`، `down`، `north` (جلو)، `south`، `east`، `west`، `side` |
| `Render` | `block.Opaque`، `block.Cutout` (سوراخ‌دار مثل برگ)، `block.Blend` (شیشه‌ای) |
| `Model`، `Geometry` | مدل Blockbench (فایل JSON هندسه‌ی بدراک) |
| `Box`، `WalkThrough`، `SeeThrough` | اندازه‌ی برخورد، رد شدن از داخلش، رد شدن نور |
| `Turns` | جلوی بلاک به طرف کسی که می‌گذارد بچرخد |
| `Looks` | شکل‌های دیگر همان بلاک (تا ۱۵ تا) |
| `Hardness` | زمان شکستن؛ سنگ ۱.۵ و ۱- یعنی نشکن |
| `Tool`، `Level` | ابزار مناسب و کمترین جنسش |
| `Drops`، `NoDrops` | چه بیفتد؛ پیش‌فرض خود بلاک |
| `Light`، `Friction`، `Burns`، `BlastResistance`، `Sound` | نور، لیزی، سوختن، مقاومت در انفجار، صدا |

## شکل عوض کردن

لامپی که با کلیک روشن می‌شود:

</div>

```go
func lamps(ctx *server.Context, lamp block.ID) {
	server.On(ctx, server.Normal, func(e *server.PlayerInteractEvent) {
		if e.Left || !e.Block.Is(lamp) || e.Player.Sneaking() {
			return
		}
		e.Cancel()
		e.World.SetBlock(e.Pos, e.Block.WithLook(1-e.Block.Look()))
	})
}
```

<div dir="rtl">

`Looks: []block.Look{{Texture: …, Light: 15}}` شکل شماره‌ی ۱ را می‌سازد؛ شکل ۰ خود بلاک است.

اگر پلاگین یک بلاک را بردارید، بلاک‌هایش در مپ حفظ می‌شوند ولی بازیکن آن‌ها را به شکل یک بلاک ناشناخته می‌بیند، و با برگشتن پلاگین درست می‌شوند.

</div>
