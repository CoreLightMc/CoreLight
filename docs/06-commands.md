<div dir="rtl">

# ۶. دستور و دسترسی

[فهرست راهنما](../GUIDE.md)

</div>

```go
s.AddPermission("heal.others", server.ForOps)
ctx.AddCommand(server.Command{
	Name:        "heal",
	Aliases:     []string{"h"},
	Description: "Heals a player",
	Usage:       "/heal <player>",
	Permission:  "heal.others",
	Params:      [][]server.Param{{{Name: "player", Type: server.Target}}},
	Run: func(by server.CommandSender, args []string) error {
		if len(args) != 1 {
			return server.ErrUsage // متن Usage را نشان می‌دهد
		}
		target := s.FindPlayer(args[0])
		if target == nil {
			return server.ErrNoPlayer
		}
		return s.With(by, target, func() error { // شاید در دنیای دیگری باشد
			target.SetHealth(target.MaxHealth())
			by.SendMessage("Healed " + target.Name())
			return nil
		})
	},
})
```

<div dir="rtl">

- `by` بازیکن یا کنسول است. اگر فقط بازیکن می‌تواند بزند:

</div>

```go
ctx.AddCommand(server.Command{Name: "fly", Description: "Turns flying on or off", Permission: "fly.use", Run: func(by server.CommandSender, _ []string) error {
	p, ok := by.(*server.Player)
	if !ok {
		return errors.New("only players can do this")
	}
	p.SetAllowFlight(!p.AllowFlight())
	return nil
}})
```

<div dir="rtl">

- `error`ی که برگردانید قرمز به فرستنده نشان داده می‌شود.
- `args` کلمه‌های بعد از دستور است. اسم‌های با فاصله در `"…"` یک کلمه حساب می‌شوند.

## Params: پیشنهادهای بازی

هر لیست یک شکل استفاده از دستور است. `Type`ها: `server.Text` (تا آخر خط)، `Word`، `Integer`، `Number`، `Target` (بازیکن)، `Position`. با `Options` کلمه‌های ثابت پیشنهاد می‌شود و با `Optional: true` می‌شود ننوشتش. این فقط پیشنهاد است؛ خودتان `args` را بررسی کنید.

</div>

```go
params := [][]server.Param{
	{{Name: "action", Options: []string{"create", "delete"}}, {Name: "name", Type: server.Word}},
	{{Name: "list", Options: []string{"list"}}},
}
ctx.AddCommand(server.Command{Name: "clan", Description: "Clans", Params: params, Run: func(by server.CommandSender, args []string) error {
	return server.ErrUsage
}})
```

<div dir="rtl">

## دسترسی

- `Permission` خالی یعنی همه می‌توانند.
- `s.AddPermission(name, server.ForOps | server.ForEveryone | server.ForNobody)` پیش‌فرض را می‌گوید. اسمی که اضافه نشده باشد برای اپراتورهاست.
- `p.HasPermission("shop.buy")`، `p.SetPermission("shop.*", true)`، `p.UnsetPermission(…)`. تا رفتن بازیکن می‌ماند؛ پلاگین رنک باید در هر `PlayerJoinEvent` دوباره بدهد.
- `s.Execute(p, "list")` دستوری را به‌جای بازیکن اجرا می‌کند و `s.Execute(s.Console(), "save-all")` به‌جای کنسول (از حلقه‌ی سرور).

</div>
