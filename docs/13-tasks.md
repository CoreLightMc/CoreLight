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
- Up to 1024 pieces of work run at the same time, and more wait for their turn. While all CPUs are busy, new work may start later. Always set a timeout for web requests, because work that never ends keeps its place forever.
- On shutdown, the server waits up to 15 seconds for remaining work.
- The order of concurrent tasks is not guaranteed. If order matters, start the second task in the first task's result callback.

## Long Calculations

Use `server.Compute` for work that keeps a CPU busy instead of waiting, such as generating an arena or finding a path. It has the same form as `AsyncFor`. Only as many calculations run at once as the CPUs allow, and world ticks go first.

```go
radius := 40
server.Compute(ctx, w, func() ([]world.BlockPos, error) {
	var ring []world.BlockPos // No worlds or players in here
	for x := -radius; x <= radius; x++ {
		for z := -radius; z <= radius; z++ {
			if d := x*x + z*z; d <= radius*radius && d > (radius-1)*(radius-1) {
				ring = append(ring, world.BlockPos{X: int32(x), Y: 80, Z: int32(z)})
			}
		}
	}
	return ring, nil
}, func(ring []world.BlockPos, err error) {
	for _, at := range ring { // In the world's loop again
		w.SetBlock(at, block.Of("glowstone"))
	}
})
```

The work must not touch the world. To look at blocks in it, take a picture of an area before; it never changes:

```go
from := world.BlockPos{X: 0, Y: 64, Z: 0}
to := world.BlockPos{X: 60, Y: 64, Z: 60}
area := w.Area(from, to) // At most 512 blocks on each side; places that aren't loaded are block.Missing
server.Compute(ctx, w, func() (int, error) {
	free := 0
	for x := from.X; x <= to.X; x++ {
		for z := from.Z; z <= to.Z; z++ {
			if area.Block(world.BlockPos{X: x, Y: 64, Z: z}) == block.Air() {
				free++
			}
		}
	}
	return free, nil
}, func(free int, err error) {
	ctx.Log.Info("counted", "free", free) // The world may have changed meanwhile
})
```

| The work | Use |
|---|---|
| Waits: database, web, files | `Async`, `AsyncFor` |
| Calculates for more than about a millisecond | `Compute` |
| Is short | Nothing; do it in the loop |
