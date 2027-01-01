package server

import (
	"fmt"
	"testing"
	"time"

	"corelight/network"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/google/uuid"
)

// When memory runs out, players see less far, chunks leave sooner, and nobody can join. With enough memory all of that ends.
func TestMemoryRunsOut(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	g := &gauge{t: t, s: s}
	w := s.defaultWorld
	var p *Player
	w.Wait(func() {
		c := network.Nobody(protocol.CURRENT_PROTOCOL)
		c.Login = &network.Login{Name: "looker", UUID: uuid.New()}
		p = g.playerWith(w, c, Vec3{Y: 4}, 8)
	})
	sees := func() (n, chunks int) { w.Wait(func() { n, chunks = p.viewDistance, len(w.chunks) }); return }
	eventually(t, "the chunks don't come", func() bool { _, n := sees(); return n > 180 })
	join := func(i int) error {
		c := network.Nobody(protocol.CURRENT_PROTOCOL)
		c.Login = &network.Login{Name: fmt.Sprint("late", i), UUID: uuid.New()}
		p, _ := s.login(c)
		if p == nil {
			return fmt.Errorf("refused")
		}
		s.mu.Lock()
		delete(s.players, fmt.Sprint("late", i))
		s.mu.Unlock()
		return nil
	}
	if err := join(1); err != nil {
		t.Fatal(err)
	}
	was := make(chan int64)
	s.Do(func() {
		limit := s.memory.limit
		s.memory.limit, _ = s.memory.used()
		was <- limit
	})
	limit := <-was
	if used, _ := s.Memory(); used < 1<<20 {
		t.Error(used, "bytes in use")
	}
	eventually(t, "the player still sees far", func() bool { n, chunks := sees(); return n == 4 && chunks < 80 })
	if join(2) == nil {
		t.Error("someone can join without memory")
	}
	s.Do(func() {
		s.memory.limit = limit
		s.memory.since -= 3600 * TicksPerSecond // it would take a minute
	})
	for range 3 {
		time.Sleep(1100 * time.Millisecond)
		s.Do(func() { s.memory.since -= 3600 * TicksPerSecond })
	}
	eventually(t, "the player doesn't see far again", func() bool { n, _ := sees(); return n == 8 })
	if err := join(3); err != nil {
		t.Error(err)
	}
}
