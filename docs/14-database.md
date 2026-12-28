<div dir="rtl">

# ۱۴. دیتابیس: MySQL و Redis

[فهرست راهنما](../GUIDE.md)

اگر چیز کمی ذخیره می‌کنید، یک فایل YAML با `ctx.Config` و `ctx.SaveConfig` بس است. دیتابیس وقتی خوب است که داده زیاد باشد یا چند سرور آن را مشترک داشته باشند.

مشخصات در `run/server.yml` است و همه‌ی پلاگین‌ها از همان استفاده می‌کنند:

</div>

```yaml
mysql:
  host: 127.0.0.1
  port: 3306
  user: myserver
  password: "..."
  database: myserver
redis:
  host: 127.0.0.1
```

<div dir="rtl">

این فایل رمز دارد؛ آن را به کسی یا هوش مصنوعی ندهید.

## MySQL

نمونه‌ی کامل: [examples/homes](../examples/homes/homes.go). **بعد از `Enable`، هر کار با دیتابیس باید داخل `server.AsyncFor` یا `server.Async` باشد**؛ اگر فراموش کنید سرور در لاگ هشدار می‌دهد.

</div>

```go
db, err := ctx.MySQL()
if err != nil {
	return err // پلاگین خاموش می‌ماند
}
if _, err = db.Exec("CREATE TABLE IF NOT EXISTS coins (player VARCHAR(16) PRIMARY KEY, amount BIGINT NOT NULL)"); err != nil {
	return err
}
server.On(ctx, server.Normal, func(e *server.PlayerJoinEvent) {
	p, name := e.Player, e.Player.Name()
	server.AsyncFor(ctx, p, func() (int64, error) {
		type row struct{ Amount int64 }
		r, _, err := server.Row[row](db, "SELECT amount FROM coins WHERE player = ?", name)
		return r.Amount, err
	}, func(amount int64, err error) {
		if err != nil {
			ctx.Log.Error("coins", "err", err)
			return
		}
		p.Messagef("You have %d coins", amount)
	})
})
```

<div dir="rtl">

- `server.Row[T]` یک ردیف و `server.Rows[T]` همه را می‌خواند. ستون‌ها با اسم فیلدهای `T` جور می‌شوند.
- مقدارها همیشه با `?`، **هرگز** با چسباندن متن به SQL.
- کم و زیاد کردن پول را به خود دیتابیس بدهید تا دو کار هم‌زمان هم را پاک نکنند، و چند تغییر وابسته را در یک `Transaction`:

</div>

```go
func pay(db *server.DB, from, to string, amount int64) error {
	return db.Transaction(func(tx *sql.Tx) error {
		r, err := tx.Exec("UPDATE coins SET amount = amount - ? WHERE player = ? AND amount >= ?", amount, from, amount)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return errors.New("not enough coins") // همه‌چیز برمی‌گردد
		}
		_, err = tx.Exec("INSERT INTO coins (player, amount) VALUES (?, ?) ON DUPLICATE KEY UPDATE amount = amount + VALUES(amount)", to, amount)
		return err
	})
}
```

<div dir="rtl">

اتصال دیگر: `ctx.MySQL(server.MySQLConfig{Host: …})`. برای دیتابیس‌های دیگر (مثلاً SQLite) درایور `database/sql` آن را به پروژه اضافه کنید و `ctx.SQL("driver", "dsn")` بزنید؛ خود CoreLight فقط MySQL را همراه دارد.

## Redis

</div>

```go
r, err := ctx.Redis()
if err != nil {
	return err
}
// پیام بین چند سرور؛ در حلقه‌ی سرور می‌رسد
ctx.Subscribe(r, func(channel, message string) { s.Broadcast("§d" + message) }, "staff")

name := p.Name()
server.AsyncFor(ctx, p, func() (int64, error) {
	if err := r.Set("last:"+name, time.Now().Unix(), 24*time.Hour); err != nil {
		return 0, err
	}
	if _, err := r.Publish("staff", name+" is here"); err != nil {
		return 0, err
	}
	return r.Add("visits:"+name, 1)
}, func(visits int64, err error) {
	if err == nil {
		p.Messagef("Visit number %d", visits)
	}
})
```

<div dir="rtl">

دستورهای دیگر: `Get`، `Delete`، `SetNew`، `Expire`، `HashSet`، `HashGet`، `HashAll`، `Pipeline`، `Transaction`، و هر چیز دیگر با `r.Do("ZADD", …)`.

</div>
