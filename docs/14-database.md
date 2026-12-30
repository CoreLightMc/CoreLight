# 14. Databases: MySQL and Redis

[Guide Contents](GUIDE.md)

For small amounts of data, a YAML file with `ctx.Config` and `ctx.SaveConfig` is sufficient. Databases are useful for large amounts of data or data shared across multiple servers.

Connection settings are in `run/corelight.yml` and are shared across all plugins:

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

This file contains credentials; do not share it with others or with AI tools.

## MySQL

Complete example: [examples/homes](../examples/homes/homes.go). **After `Enable`, all database operations must run inside `server.AsyncFor` or `server.Async`**; otherwise the server logs a warning.

```go
db, err := ctx.MySQL()
if err != nil {
	return err // The plugin remains disabled.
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

- `server.Row[T]` reads one row, and `server.Rows[T]` reads all rows. Columns are matched to the field names in `T`.
- Always parameterize values with `?`; **never** concatenate input into SQL.
- Let the database handle balance updates atomically so concurrent operations cannot overwrite each other, and group dependent changes in a single `Transaction`:

```go
func pay(db *server.DB, from, to string, amount int64) error {
	return db.Transaction(func(tx *sql.Tx) error {
		r, err := tx.Exec("UPDATE coins SET amount = amount - ? WHERE player = ? AND amount >= ?", amount, from, amount)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return errors.New("not enough coins") // Everything is rolled back.
		}
		_, err = tx.Exec("INSERT INTO coins (player, amount) VALUES (?, ?) ON DUPLICATE KEY UPDATE amount = amount + VALUES(amount)", to, amount)
		return err
	})
}
```

Use a different connection with `ctx.MySQL(server.MySQLConfig{Host: …})`. For other databases (such as SQLite), add the corresponding `database/sql` driver to the project and call `ctx.SQL("driver", "dsn")`; CoreLight itself only bundles MySQL.

## Redis

```go
r, err := ctx.Redis()
if err != nil {
	return err
}
// Cross-server messaging; delivered in the server loop.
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

Other commands: `Get`, `Delete`, `SetNew`, `Expire`, `HashSet`, `HashGet`, `HashAll`, `Pipeline`, `Transaction`, and arbitrary commands with `r.Do("ZADD", …)`.
