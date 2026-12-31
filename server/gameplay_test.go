package server

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"corelight/block"
	"corelight/world"
)

var testStarts, testStops int // of the default world's loop

func init() {
	RegisterGameplay(Gameplay{Name: "test-part", About: "Only for tests.", Start: func(w *World) func() {
		testStarts++
		end := w.AddSystem(System{Name: "test part", Every: 2, Turn: func(t *Turn) {
			for t.More() && t.World() == w {
			}
		}})
		return func() { testStops++; end() }
	}})
	RegisterGenerator("test-land", func(options string, seed int64) (Generator, error) { return testLand{}, nil })
}

type testLand struct{}

func (testLand) Chunk(world.ChunkPos) *world.Chunk {
	c := world.NewChunk(1)
	c.SetBlock(3, 70, 3, 0, block.Of("gold_block"))
	c.Populated = true
	return c
}
func (testLand) Spawn() world.BlockPos { return world.BlockPos{X: 3, Y: 71, Z: 3} }

// What is off must not run at all, and gameplay.yml, corelight.yml, NothingGrows and the plugins all have to agree on what is on.
func TestGameplay(t *testing.T) {
	dir := t.TempDir()
	s := start(t, dir)
	b, err := os.ReadFile(filepath.Join(dir, gameplayFile))
	if err != nil || !strings.Contains(string(b), "\n  random-ticks: false\n") || !strings.Contains(string(b), "\n  test-part: false\n") {
		t.Fatalf("the new file is: %s (%v)", b, err)
	}
	name := s.defaultWorld.Name()
	systems := func(w *World) (out string) {
		w.Wait(func() {
			for _, s := range w.systems {
				out += s.name + ";"
			}
		})
		return out
	}
	if got := systems(s.defaultWorld); got != "" {
		t.Errorf("without gameplay there are: %s", got)
	}
	w := s.defaultWorld
	w.Wait(func() { w.NothingGrows = false })
	time.Sleep(150 * time.Millisecond)
	if got := systems(w); got != "random ticks of blocks;" {
		t.Errorf("after NothingGrows = false there are: %s", got)
	}
	w.Wait(func() {
		if err := w.SetGameplay("nothing", true); err == nil {
			t.Error("something unknown could be turned on")
		}
		if err := w.SetGameplay("test-part", true); err != nil || !w.GameplayOn("test-part") || w.GameplayOn("nothing") {
			t.Error(err)
		}
		w.SetGameplay("test-part", true)
		w.SetGameplay(growth, false)
		if !w.NothingGrows || w.GameplayOn(growth) {
			t.Error("things still grow")
		}
	})
	time.Sleep(150 * time.Millisecond)
	if got := systems(w); got != "test part;" {
		t.Errorf("then there are: %s", got)
	}
	s.Wait(func() {
		land, err := s.CreateWorld("land", "test-land", "", 1)
		if err != nil {
			t.Error(err)
			return
		}
		land.Do(func() {
			if at := land.SafeSpawn().Block(); at != (world.BlockPos{X: 3, Y: 71, Z: 3}) {
				t.Errorf("the spawn is at %v", at)
			}
		})
	})
	stop(t, s)
	if testStarts != 1 || testStops != 1 {
		t.Errorf("%d starts, %d stops", testStarts, testStops)
	}

	// a file of the owner
	os.WriteFile(filepath.Join(dir, gameplayFile), []byte("default:\n  test-part: on\n  mob-dreams: true\nworlds:\n  land:\n    test-part: off\n    random-ticks: on\n"), 0o644)
	var out bytes.Buffer
	c, err := loadGameplay(dir, slog.New(slog.NewTextHandler(&out, nil)))
	if err != nil || !strings.Contains(out.String(), "mob-dreams") {
		t.Errorf("%v, and the log says: %s", err, out.String())
	}
	part, _ := gameplayNamed("test-part")
	grow, _ := gameplayNamed(growth)
	old := &Server{gameplay: c}
	old.Conf.Ticking.Worlds = []string{"farm"}
	for _, x := range []struct {
		g     *Gameplay
		world string
		on    bool
	}{{part, name, true}, {part, "land", false}, {grow, "land", true}, {grow, name, false}, {grow, "farm", true}} {
		if on := old.gameplayOf(x.g, x.world); on != x.on {
			t.Errorf("%s in %s is %v", x.g.Name, x.world, on)
		}
	}
	os.WriteFile(filepath.Join(dir, gameplayFile), []byte("default: [\n"), 0o644)
	if _, err := loadGameplay(dir, slog.Default()); err == nil || !strings.Contains(err.Error(), gameplayFile) {
		t.Errorf("a broken file: %v", err)
	}
}

func BenchmarkTickWithoutGameplay(b *testing.B) {
	w := &World{NothingGrows: true}
	for b.Loop() {
		w.tickSystems(time.Time{})
	}
}
