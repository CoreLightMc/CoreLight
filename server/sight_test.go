package server

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"corelight/network"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"github.com/google/uuid"
)

// screen is what a client would show.
type screen struct {
	mu     sync.Mutex
	at     map[int64]types.Vector3
	own    int // movements of the player themselves, which would pull them back
	moves  int
	failed error
}

func (s *screen) take(pk packet.Packet, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.failed = err
	}
	switch pk := pk.(type) {
	case *packet.AddPlayerPacket:
		s.at[pk.ActorRuntimeId] = pk.Position
	case *packet.AddActorPacket:
		s.at[pk.ActorRuntimeId] = pk.Position
	case *packet.RemoveActorPacket:
		delete(s.at, pk.ActorUniqueId)
	case *packet.MoveActorAbsolutePacket:
		s.moves++
		if _, ok := s.at[pk.ActorRuntimeId]; ok { // the client ignores what it doesn't know
			s.at[pk.ActorRuntimeId] = pk.Position
		}
	}
}

// Many players run through each other, some hide, look on, teleport and change worlds, and things fly around. In the end everyone
// must see everything exactly where it is, whatever steps were left out on the way.
func TestEveryoneSeesTheEnd(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	s.Conf.MovesPerTick = 20 // so that it gets crowded
	skin, err := NewSkin("test", 64, 64, make([]byte, 64*64*4), "", "")
	if err != nil {
		t.Fatal(err)
	}
	ws := worlds(t, s, 2)
	w := ws[1]
	g := &gauge{t: t, s: s}
	const n = 60
	var ps []*Player
	screens := map[*Player]*screen{}
	for i := range n {
		w.Wait(func() {
			sc := &screen{at: map[int64]types.Vector3{}}
			c := network.Spy([]int64{589, 630, 766, 975}[i%4], s.compression(), sc.take)
			c.Login = &network.Login{Name: fmt.Sprint("runner", i), UUID: uuid.New(), Skin: skin}
			p := g.playerWith(w, c, Vec3{X: float64(i%8) * 20, Y: 4, Z: float64(i/8) * 20}, 5)
			ps, screens[p] = append(ps, p), sc
		})
	}
	r := rand.New(rand.NewPCG(1, 2))
	for step := range 160 {
		for i, p := range ps {
			turn, far := r.Float64()*2*math.Pi, r.Float64()*0.6
			x := r.Float64() * 160
			what := r.IntN(2000)
			other := ps[r.IntN(n)]
			p.Do(func() {
				if p.loc.World != w || p.arriving != nil {
					return
				}
				switch {
				case what == 0:
					p.HidePlayer(other)
				case what == 1:
					p.ShowPlayer(other)
				case what < 5:
					p.Teleport(Location{World: w, Pos: Vec3{X: x, Y: 4, Z: 80}})
				case what < 8:
					p.SetGameMode([]GameMode{Survival, Spectator, Creative}[what-5])
				case i%10 != step/16: // some rest for a while
					at := p.loc.Pos
					p.handle(&packet.PlayerAuthInputPacket{Position: types.Vector3{X: at.X + far*math.Cos(turn), Y: at.Y + eyeHeight, Z: at.Z + far*math.Sin(turn)}, Yaw: 10, HeadYaw: 10, InputFlags: types.NewBitSet(128)})
				}
			})
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(time.Second) // everything has been sent, and nobody moves
	crowded, seen := 0, 0
	w.Wait(func() {
		for _, p := range w.players {
			p.updateSeen()
			if p.crowded > 0 {
				crowded++
			}
		}
	})
	time.Sleep(300 * time.Millisecond)
	w.Wait(func() {
		for _, p := range w.players {
			sc := screens[p]
			sc.mu.Lock()
			if sc.failed != nil {
				t.Errorf("%s got something broken: %v", p.Name(), sc.failed)
			}
			for o := range p.seen {
				seen++
				if !slices.Contains(o.watchers, p) {
					t.Errorf("%s isn't a watcher of %s", p.Name(), o.Name())
				}
				at, ok := sc.at[o.id]
				want := o.shownPos()
				if !ok || math.Abs(at.X-want.X) > 0.01 || math.Abs(at.Z-want.Z) > 0.01 {
					t.Errorf("%s (mode %v) sees %s (mode %v) at %v, not at %v", p.Name(), p.mode, o.Name(), o.mode, at, want)
				}
			}
			for id := range sc.at {
				if !slices.ContainsFunc(w.players, func(o *Player) bool { _, ok := p.seen[o]; return ok && o.id == id }) && w.entities[id] == nil {
					t.Errorf("%s still sees %d", p.Name(), id)
				}
			}
			sc.mu.Unlock()
			for _, o := range p.watchers {
				if _, ok := o.seen[p]; !ok {
					t.Errorf("%s is a watcher without seeing", o.Name())
				}
			}
		}
		if len(w.busy) != 0 {
			t.Errorf("%d chunks are still busy", len(w.busy))
		}
	})
	t.Logf("%d pairs, %d players in a crowd", seen, crowded)
	if seen < 200 {
		t.Error("too few to tell")
	}
}

// Someone who is far away, but in a chunk that the player has, must be there for the client and move. Up to which distance the game
// draws other players is its own decision.
func TestPlayersFarAway(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	skin, err := NewSkin("test", 64, 64, make([]byte, 64*64*4), "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.Conf.ChunksPerTick, s.Conf.ViewDistance = 40, 20
	w := s.defaultWorld
	g := &gauge{t: t, s: s}
	join := func(name string, proto int64, x float64) (p *Player, sc *screen) {
		w.Wait(func() {
			sc = &screen{at: map[int64]types.Vector3{}}
			c := network.Spy(proto, s.compression(), sc.take)
			c.Login = &network.Login{Name: name, UUID: uuid.New(), Skin: skin}
			p = g.playerWith(w, c, Vec3{X: x, Y: 4, Z: 8}, 20)
		})
		return p, sc
	}
	a, sc := join("looker", 748, 8)
	b, _ := join("walker", 766, 28)
	eventually(t, "the chunks don't come", func() (ok bool) { w.Wait(func() { ok = len(a.known) > 1200 }); return })
	for _, x := range []float64{70, 130, 200, 300} {
		w.Wait(func() { b.Teleport(Location{World: w, Pos: Vec3{X: x, Y: 4, Z: 8}}) })
		time.Sleep(300 * time.Millisecond)
		sc.mu.Lock()
		before := sc.moves
		sc.mu.Unlock()
		for range 40 {
			w.Wait(func() {
				b.awaiting = nil
				at := b.loc.Pos
				b.handle(&packet.PlayerAuthInputPacket{Position: types.Vector3{X: at.X + 0.2, Y: at.Y + eyeHeight, Z: at.Z}, InputFlags: types.NewBitSet(128)})
			})
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond)
		w.Wait(func() {
			sc.mu.Lock()
			defer sc.mu.Unlock()
			at, ok := sc.at[b.id]
			if !ok || math.Abs(at.X-b.shownPos().X) > 0.01 || math.Abs(at.X-x-8) > 0.1 {
				t.Errorf("%v blocks away: at %v (there: %v), not at %v", x-8, at, ok, b.shownPos())
			}
			t.Logf("%.0f blocks away: %d movements in 40 ticks", at.X-8, sc.moves-before)
			if sc.moves-before < 8 {
				t.Errorf("only %d movements", sc.moves-before)
			}
		})
	}
}
