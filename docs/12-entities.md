# 12. Entities: NPCs, Floating Text, Mobs, and Projectiles

[Guide Contents](GUIDE.md)

Create and use all entities in their own world loop. If creation is not possible, it returns `nil`.

## NPC

```go
skin, err := server.LoadSkin(filepath.Join(ctx.Folder(), "shop.png")) // Or p.Skin().
if err != nil {
	return err
}
w.Do(func() {
	n := w.SpawnNPC(w.SpawnLocation(), "§aShop", skin)
	if n == nil {
		return
	}
	n.Watches = 8 // Looks at players within eight blocks.
	n.OnClick = func(p *server.Player) { p.Server().Execute(p, "shop") }
	n.SetHeldItem(item.Must("emerald", 1))
})
```

An NPC disappears when the server shuts down and can be recreated in `Enable`. Calling `n.Keep()` saves it in the world, but `OnClick` is not persisted.

## Floating Text

```go
t := w.SpawnText(pos, "§lWelcome\n§7line two")
if t != nil {
	t.SetText("§lNew text")
	p.ViewEntity(t, server.View{NameTag: "§aOnly you can read this"})
}
```

## Mobs

```go
m := w.SpawnMob("zombie", loc) // All types: server.MobKinds().
if m != nil {
	m.SetNameTag("§cBoss")
	m.SetMaxHealth(200)
	m.SetHealth(200)
	m.Drops = []item.Stack{item.Must("diamond", 5)}
	m.XP = 100
}
```

Mobs have no AI and do not walk on their own. Plugins control their movement using `m.LookAt(pos)`, `m.SetMotion(…)`, and `m.Teleport(…)` inside a `ctx.EveryFor(w, …)` task.

## Arrows and Projectiles

```go
dir := p.Location().Direction()
eyes := p.Location().Pos
eyes.Y += 1.6
a := w.Launch(server.ArrowProjectile, p, eyes, server.Vec3{X: dir.X * 3, Y: dir.Y * 3, Z: dir.Z * 3}, item.Must("arrow", 1))
if a != nil {
	a.Damage = 5
}
```

## Finding and Removing Entities

```go
for _, e := range w.EntitiesNear(pos, 10) {
	if m, ok := e.(*server.Mob); ok {
		m.Kill()
	}
}
```

Types: `*server.Mob`, `*server.NPC`, `*server.FloatingText`, `*server.DroppedItem`, `*server.Orb`, `*server.Projectile`, `*server.TNT`, `*server.FallingBlock`, `*server.Cloud`, `*server.Rocket`, `*server.Painting`, and `*server.EndCrystal`. Players are not included in these entities; see `w.Players()`.

Events: `MobDamageEvent`, `MobDeathEvent`, `MobSpawnEvent`, `PlayerClickEntityEvent`, `ProjectileHitEvent`, and `PlayerShootBowEvent`.

## Fireworks, Paintings, and End Crystals

```go
star := nbt.NewCompound().SetTag("FireworkColor", nbt.ByteArray{1}).SetTag("FireworkFade", nbt.ByteArray{}).SetByte("FireworkType", 1) // 1 is red; shape ranges from 0 to 4.
show := nbt.NewCompound().SetByte("Flight", 1).SetTag("Explosions", nbt.NewList(star))
w.LaunchFirework(pos, item.Must("firework_rocket", 1).WithTag("Fireworks", show), nil)
w.SpawnPainting("Kebab", at, block.South) // Names: server.Paintings(); at is the block on which the painting hangs.
w.SpawnEndCrystal(pos)
```
