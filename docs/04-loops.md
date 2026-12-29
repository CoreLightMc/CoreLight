# 4. Multicore execution: where code runs

[Guide index](GUIDE.md)

**This is the most important page in the guide.** Most difficult bugs come from breaking these rules.

Each world has a loop that ticks 20 times per second, and worlds run concurrently on different CPU cores. The server also has its own loop.

## Which code runs on which loop

| Code | Loop |
|---|---|
| Player events, commands, forms and menus | That player's world |
| Block, mob and projectile events | Their own world |
| `Enable`, `Disable`, `ctx.Every`, `ctx.Later`, results of `server.Async` | Server |
| `ctx.EveryFor(p, …)`, `ctx.LaterFor(p, …)`, results of `server.AsyncFor(ctx, p, …)` | Current world of `p` |
| Console commands | Server |

## Rules

1. **Use players, worlds, entities and inventories only on their own loop.** To work with another player or world, use `Do`.

```go
// Heal all players on the server.
for _, o := range s.Players() {
	o.Do(func() { o.SetHealth(o.MaxHealth()) })
}
w.Do(func() { w.SetBlock(at, block.Of("stone")) })
```

2. **`Do` does not wait.** Work runs later. Use the result inside the callback, not on the next line.

3. **Never perform slow work on a loop:** databases, web requests, large files or `time.Sleep`. Use [`server.Async` and `server.AsyncFor`](13-tasks.md), and `server.Compute` for long calculations.

4. **Shared variables need locking.** Events in two worlds really run concurrently. An unlocked shared `map` can crash the server.

```go
type kills struct {
	mu sync.Mutex
	n  map[string]int
}

func (k *kills) add(name string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.n[name]++
	return k.n[name]
}
```

5. **Do not call the server while holding a lock** (`Broadcast`, `Teleport`, etc.). Read the value, release the lock, then do the work.

6. **Do not use `Wait` in an event.** It panics on a world loop. Use `Do`.

7. **Many small pieces are better than one big one.** Ticks and the work given to `Do` take turns, but a single callback is never interrupted: if it takes 200 ms, the world stands still for 200 ms.

## Order of execution

- Work given to one world with `Do` runs in the order in which it was given. There is no order between different worlds.
- A tick may run between two pieces of work, but never in the middle of one.
- Work for a player who moves to another world follows the player and keeps its order.

## Safe to call from anywhere

`p.Name()`, `p.Online()`, `p.SendMessage()` and other messaging methods, `SendTitle`, `SendForm`, `SetSidebar`, `SendBossBar`, `s.Players()`, `s.Player(name)`, `s.World(name)`, `s.Broadcast()`, and `Do`.

## Working with two players

The other player may be in another world. Read your own player's data first, then switch to the other player's loop:

```go
name, target := p.Name(), s.Player("Steve")
if target == nil {
	return errors.New("this player isn't online")
}
target.Do(func() {
	target.Give(item.Must("diamond", 1))
	target.SendMessage("§aA diamond from " + name)
})
```

In commands, `s.With(by, target, func() error {…})` does the same and shows errors to the sender.

## Moving to another world

`p.Teleport` to another world takes effect after the current event or command ends. Continue the work in the new world:

```go
arena := s.World("arena")
if arena == nil {
	return errors.New("the arena isn't loaded")
}
p.TeleportThen(arena.SpawnLocation(), func() { // On the arena loop
	p.SetGameMode(server.Adventure)
	p.SendTitle("§cFight!", "", 5, 30, 5)
})
```

When moving to another world, the client briefly displays a loading screen to prevent remnants of the previous world. Forms, titles (`SendTitle`) and toasts (`SendToast`) sent at this time wait until the transition completes. Until then, `OpenMenu` returns `false`, and the player cannot be damaged.
