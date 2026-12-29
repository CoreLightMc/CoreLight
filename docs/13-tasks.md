# 13. Scheduling and Slow Operations

[Guide Contents](GUIDE.md)

20 ticks equal one second.

| | |
|---|---|
| `ctx.Later(ticks, f)` | Once, in the server loop. |
| `ctx.Every(ticks, f)` | Repeatedly, in the server loop. |
| `ctx.LaterFor(p, ticks, f)`, `ctx.EveryFor(p, ticks, f)` | In the player or world loop. Follows the player between worlds and ends when the player leaves the server. |

All methods return a `*server.Task` with a `Cancel()` method.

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

## Slow Operations: Web Requests, Databases, and Large Files

`server.AsyncFor` performs work outside the game loop and delivers the result in the correct loop. Do not access players, worlds, or inventories in the first callback; read all required data before starting work.

```go
name := p.Name() // Read before starting work, inside the loop.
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

- If the player has left, the second callback does not run. Put work that must finish (such as saving) in the first callback.
- `server.Async(ctx, work, result)` is the server-wide equivalent; the result callback runs in the server loop and may be `nil`.
- On shutdown, the server waits up to 15 seconds for remaining work.
- The order of concurrent tasks is not guaranteed. If order matters, start the second task in the first task's result callback.
