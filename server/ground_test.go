package server

import (
	"testing"

	"corelight/block"
	"corelight/item"
	"corelight/world"
)

// The ground of a flat world isn't saved, because it can be made again. But when only a dropped item lies on it, the chunk is saved,
// and then the ground must be there after loading.
func TestGroundStaysUnderDrops(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir)
	w, err := s.CreateWorld("ground", "flat", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	at := world.BlockPos{X: 40, Y: 3, Z: 40}
	var ground block.ID
	w.Wait(func() {
		w.column(at.Chunk())
		ground = w.Block(at)
		diamond, _ := item.New("minecraft:diamond", 1)
		w.DropItem(Vec3{X: 40.5, Y: 5, Z: 40.5}, diamond, nil)
	})
	stop(t, s)

	s = start(t, dir)
	defer stop(t, s)
	if w, err = s.LoadWorld("ground"); err != nil {
		t.Fatal(err)
	}
	w.Wait(func() {
		c := w.column(at.Chunk())
		if got := w.Block(at); ground == block.Air() || got != ground {
			t.Errorf("%v has become %v", ground, got)
		}
		if len(c.entities) != 1 {
			t.Errorf("%d entities", len(c.entities))
		}
	})
}
