# 11. Worlds and Blocks

[Guide Contents](GUIDE.md)

## Worlds

`s.DefaultWorld()`, `s.World("mine")` (`nil` if not loaded), and `s.Worlds()`.

```go
arena, err := s.LoadWorld("arena") // From the worlds directory; in the server loop.
if err != nil {
	return err
}
arena.SetReadOnly(true) // Changes are not saved; reopening restores the original world.
arena.Do(func() {
	arena.SetTime(6000)
	arena.TimeStopped = true
	arena.NothingGrows = true
	arena.VoidY = 0
})
```

`s.CreateWorld(name, "flat", "", seed)` creates a new world (`normal`, `flat`, `void`, or `nether`). `s.UnloadWorld(w, done)` saves and unloads it, moving its players to the default world. `done` gets an error if something couldn't be saved, even after trying again for 10 seconds. If the disk didn't answer at all in that time, the error says that it didn't finish in time; the world can be loaded again when its files are closed. These operations access files; do not call them in a player event. Use `s.Do(…)` instead.

## Blocks

A block position is `world.BlockPos{X, Y, Z}` with integer coordinates; a player's position is `server.Vec3` with floating-point coordinates. `loc.Block()` returns the block position of a location.

```go
at = world.BlockPos{X: 10, Y: 64, Z: 10}
if w.Block(at).Is(block.Of("stone")) { // Is: same type, regardless of state.
	w.SetBlock(at, block.Of("oak_stairs").WithFacing(block.North))
	w.Update(at) // Notify neighboring blocks so they can react.
}
w.SetBlock(at, block.Air())
```

- `block.Of` panics on an invalid name; for user input use `block.Lookup(name)`.
- Block states: `id.Text("wood_type")`, `id.Int("growth")`, `id.Bit("open_bit")`; modify them with `WithText`, `WithInt`, and `WithBit`.
- `w.Block` is fast only for loaded chunks; spread very large operations (hundreds of thousands of blocks) across multiple ticks with `ctx.EveryFor(w, 1, …)`.
- `w.Break(at)` breaks a block and spawns its drops.
- Block entity data (signs, chests): `w.Tile(at)` returns a copy, and `w.SetTile(at, t)` sets it.

## Other Operations

```go
w.DropItem(pos, item.Must("diamond", 1), nil)
w.DropXP(pos, 30)
w.PlaySound(pos, "random.explode", 1, 1)
w.Particle(pos, "minecraft:heart_particle")
w.Explode(pos, 4, false) // false: do not destroy blocks.
if hit, ok := w.RayBlock(pos, server.Vec3{X: pos.X, Y: pos.Y - 10, Z: pos.Z}); ok {
	p.Messagef("Below you: %s", hit.ID.Name())
}
```

## Protecting an Area

```go
inside := func(at world.BlockPos) bool { return at.X >= -50 && at.X <= 50 && at.Z >= -50 && at.Z <= 50 }
server.On(ctx, server.High, func(e *server.BlockBreakEvent) {
	if inside(e.Pos) && !e.Player.HasPermission("spawn.build") {
		e.Cancel()
	}
})
server.On(ctx, server.High, func(e *server.BlockPlaceEvent) {
	if inside(e.Pos) && !e.Player.HasPermission("spawn.build") {
		e.Cancel()
	}
})
```

For complete protection, also handle `PlayerInteractEvent`, `PlayerBucketEmptyEvent`, `PlayerBucketFillEvent`, `ExplodeEvent`, and `BlockBurnEvent`.
