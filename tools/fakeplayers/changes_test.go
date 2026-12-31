package fakeplayers

import (
	"testing"

	"corelight/block"
)

func TestInterruptedDigging(t *testing.T) {
	s, m, l := start(t, t.TempDir(), "flat", "restore-seconds: 600")
	w := s.DefaultWorld()
	at, other := w.Spawn().Add(5, 3, 5), w.Spawn().Add(8, 3, 5)
	planks, stone, air := block.Of("oak_planks"), block.Of("stone"), block.Air()
	w.Wait(func() {
		m.changes.note(w, at, air, planks)
		w.SetBlock(at, planks)
		m.changes.note(w, at, planks, air)

		m.changes.note(w, other, air, planks)
		w.SetBlock(other, stone)
		m.changes.note(w, other, stone, air)
	})
	s.Wait(func() { m.changes.restore(nil, true) })
	w.Wait(func() {
		if is := w.Block(at); is != air {
			t.Errorf("the bot's block is still there: %s", is)
		}
		if is := w.Block(other); is != stone {
			t.Errorf("a player's block has become %s", is)
		}
	})
	stop(t, s, l)
}
