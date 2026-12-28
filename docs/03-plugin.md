<div dir="rtl">

# ۳. ساختن پلاگین

[فهرست راهنما](../GUIDE.md)

پلاگین یک پوشه‌ی Go در `plugins/local/` است. اسم پوشه باید انگلیسی و کوچک باشد، مثل `plugins/local/greeter`.

کوچک‌ترین پلاگین کامل، در فایل `plugins/local/greeter/greeter.go`:

</div>

```go
package greeter

import "corelight/server"

func init() {
	server.Register(server.Plugin{Name: "Greeter", Version: "1.0.0", Enable: enable})
}

func enable(ctx *server.Context) error {
	server.On(ctx, server.Normal, func(e *server.PlayerJoinEvent) {
		e.Player.SendMessage("§aسلام " + e.Player.Name())
	})
	return nil
}
```

<div dir="rtl">

بعد `start.bat` را اجرا کنید؛ سرور با پلاگین ساخته می‌شود. اگر کد اشتباه داشته باشد، ساخته نمی‌شود و شماره‌ی خط اشتباه را می‌نویسد.

## server.Plugin

| فیلد | معنی |
|---|---|
| `Name`، `Version` | اسم و نسخه |
| `Depend` | اسم پلاگین‌هایی که باید قبل از این روشن شوند |
| `Enable` | شروع پلاگین. اگر `error` برگرداند، پلاگین خاموش می‌ماند و دلیل در لاگ نوشته می‌شود. |
| `Disable` | موقع خاموش شدن سرور، بعد از رفتن همه‌ی بازیکن‌ها. جای ذخیره‌ی آخر است. می‌تواند نباشد. |

## server.Context

`ctx` به همان پلاگین تعلق دارد و همه‌چیز با آن ثبت می‌شود.

| | |
|---|---|
| `ctx.Server` | سرور |
| `ctx.Log` | لاگ، مثل `ctx.Log.Info("saved", "count", 5)` |
| `ctx.Folder()` | پوشه‌ی فایل‌های پلاگین: `run/plugin_data/<اسم>` |
| `ctx.Config(…)`، `ctx.SaveConfig(…)` | تنظیمات |
| `ctx.AddCommand(…)` | [دستور](06-commands.md) |
| `ctx.Every`، `ctx.Later`، `ctx.EveryFor`، `ctx.LaterFor` | [زمان‌بند](13-tasks.md) |
| `ctx.MySQL`، `ctx.SQL`، `ctx.Redis`، `ctx.Subscribe` | [دیتابیس](14-database.md) |

## تنظیمات

فایل بار اول با متن پیش‌فرض ساخته می‌شود و بعد همان که کاربر نوشته خوانده می‌شود.

</div>

```go
type config struct {
	Prefix string         `yaml:"prefix"`
	Prices map[string]int `yaml:"prices"`
}

const defaults = `prefix: "§7[shop]"
prices:
  diamond: 100
`

func enable(ctx *server.Context) error {
	var c config
	if err := ctx.Config("config.yml", defaults, &c); err != nil {
		return err
	}
	ctx.Log.Info("loaded", "prices", len(c.Prices))
	c.Prices["emerald"] = 50
	return ctx.SaveConfig("config.yml", c) // نوشتن دوباره؛ توضیح‌های داخل فایل پاک می‌شوند
}
```

<div dir="rtl">

## چند پلاگین با هم

پلاگین‌ها package معمولی Go هستند. تابع‌های با حرف بزرگ یک پلاگین را پلاگین دیگر با `import "corelight/plugins/local/money"` صدا می‌زند. اسم آن پلاگین را در `Depend` بنویسید. دو پلاگین نمی‌توانند هم‌زمان هم را import کنند.

## اگر پلاگین خطا داد

خطای وسط اجرا (panic) سرور را خاموش نمی‌کند؛ با محل دقیقش در لاگ نوشته می‌شود و بقیه ادامه می‌دهند. ولی اگر `goroutine` خودتان را با `go` بسازید این محافظت را ندارد؛ از `server.Async` استفاده کنید.

قدم بعد، و مهم‌ترین بخش: [کد کجا اجرا می‌شود](04-loops.md).

</div>
