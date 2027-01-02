package server

import (
	"testing"

	"corelight/block"
	"corelight/item"
	"corelight/world"
)

func TestEndCrystalOnSolidGround(t *testing.T) {
	for _, support := range []string{"obsidian", "bedrock"} {
		t.Run(support, func(t *testing.T) {
			small(t, func(_ int64, c *client, w *World, k checker, use func(world.BlockPos, item.Stack)) {
				base := pos(8, 63, 11)
				w.SetBlock(base, block.Of(support))
				w.SetBlock(base.Add(0, -1, 0), block.Of("stone"))
				use(base, item.Must("end_crystal", 1))
				var crystal *EndCrystal
				for _, e := range w.Entities() {
					if a, ok := e.(*EndCrystal); ok {
						crystal = a
					}
				}
				if crystal == nil {
					k.Error("crystal was not placed")
					return
				}
				before := c.p.Health()
				c.p.touchEntity(crystal, true)
				if !crystal.Removed() || c.p.Health() >= before {
					k.Errorf("crystal removed %t, health %v -> %v", crystal.Removed(), before, c.p.Health())
				}
				k.is(base, support)
				k.is(base.Add(1, 0, 0), "air")
			})
		})
	}
}
