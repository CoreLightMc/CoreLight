<div dir="rtl">

# ۱۳. زمان‌بند و کار کند

[فهرست راهنما](../GUIDE.md)

۲۰ تیک یک ثانیه است.

| | |
|---|---|
| `ctx.Later(ticks, f)` | یک بار، در حلقه‌ی سرور |
| `ctx.Every(ticks, f)` | تکراری، در حلقه‌ی سرور |
| `ctx.LaterFor(p, ticks, f)`، `ctx.EveryFor(p, ticks, f)` | در حلقه‌ی بازیکن یا دنیا. دنبال بازیکن به دنیای دیگر می‌رود و با رفتنش از سرور تمام می‌شود. |

همه یک `*server.Task` می‌دهند که `Cancel()` دارد.

</div>

```go
left := 5
var task *server.Task
task = ctx.EveryFor(p, 20, func() {
	if left == 0 {
		p.SendTitle("§aGo!", "", 0, 20, 5)
		task.Cancel()
		return
	}
	p.SendTitle(strconv.Itoa(left), "", 0, 20, 0)
	left--
})
```

<div dir="rtl">

## کار کند: وب، دیتابیس، فایل بزرگ

`server.AsyncFor` کار را بیرون از بازی انجام می‌دهد و نتیجه را در حلقه‌ی درست تحویل می‌دهد. داخل قسمت اول به بازیکن، دنیا و اینونتوری دست نزنید؛ هرچه لازم دارید قبلش بخوانید.

</div>

```go
name := p.Name() // قبل از کار، در حلقه
client := &http.Client{Timeout: 5 * time.Second}
server.AsyncFor(ctx, p, func() (string, error) {
	r, err := client.Get("https://example.com/news.txt")
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	return string(b), err
}, func(news string, err error) {
	if err != nil {
		ctx.Log.Error("no news", "player", name, "err", err)
		return
	}
	p.SendMessage(news)
})
```

<div dir="rtl">

- اگر بازیکن رفته باشد، قسمت دوم اجرا نمی‌شود. چیزی که باید حتماً انجام شود (مثل ذخیره) را در قسمت اول بگذارید.
- `server.Async(ctx, کار, نتیجه)` همان است برای کل سرور؛ نتیجه در حلقه‌ی سرور می‌آید و می‌تواند `nil` باشد.
- موقع خاموش شدن، سرور تا ۱۵ ثانیه منتظر کارهای مانده می‌ماند.
- ترتیب دو کار هم‌زمان معلوم نیست. اگر ترتیب مهم است، دومی را در نتیجه‌ی اولی شروع کنید.

</div>
