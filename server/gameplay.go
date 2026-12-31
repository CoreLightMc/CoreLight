package server

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// Gameplay is a part of the game that a world can do without, such as plants that grow by themselves. gameplay.yml says in which
// worlds it runs. Where it's off, it was never started, so it costs nothing.
//
// Most of them have a System, which gives them time in every tick. They can also listen to events, make their own entities, or do
// whatever else plugins can do.
type Gameplay struct {
	// Name is the key in gameplay.yml: small letters, digits and "-".
	Name string
	// About is one line that explains it to the owner of the server.
	About string
	// On is whether it runs in worlds for which gameplay.yml says nothing.
	On bool
	// Start starts it in a world. It's called in the world's loop. The function that it returns, which may be nil, ends it, and is
	// called in the same loop when it's turned off or the world is closed.
	Start func(w *World) (stop func())
}

var gameplay struct {
	sync.Mutex
	closed bool
	list   []*Gameplay
}

// RegisterGameplay adds a part of the game. It has to be done before the server starts, for example in func init.
func RegisterGameplay(g Gameplay) {
	gameplay.Lock()
	defer gameplay.Unlock()
	switch {
	case gameplay.closed:
		panic("gameplay " + g.Name + ": it must be registered before the server starts, for example in func init")
	case g.Name == "" || strings.Trim(g.Name, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" || g.Start == nil:
		panic(fmt.Sprintf("gameplay %q needs a Start and a name of small letters, digits and -", g.Name))
	case slices.ContainsFunc(gameplay.list, func(o *Gameplay) bool { return o.Name == g.Name }):
		panic("gameplay " + g.Name + " is registered twice")
	}
	gameplay.list = append(gameplay.list, &g)
	slices.SortFunc(gameplay.list, func(a, b *Gameplay) int { return strings.Compare(a.Name, b.Name) })
}

func allGameplay() []*Gameplay {
	gameplay.Lock()
	defer gameplay.Unlock()
	gameplay.closed = true
	return gameplay.list
}

func gameplayNamed(name string) (*Gameplay, bool) {
	list := allGameplay()
	i := slices.IndexFunc(list, func(g *Gameplay) bool { return g.Name == name })
	if i < 0 {
		return nil, false
	}
	return list[i], true
}

// GameplayNames lists all parts of the game that can be turned on and off.
func GameplayNames() (out []string) {
	for _, g := range allGameplay() {
		out = append(out, g.Name)
	}
	return out
}

// ErrNoGameplay is returned for a name that nobody has registered.
var ErrNoGameplay = errors.New("there is no such part of the game")

// GameplayOn tells whether a part of the game runs in this world.
func (w *World) GameplayOn(name string) bool {
	w.mine()
	_, on := w.gameplay[name]
	return on
}

// SetGameplay turns a part of the game on or off in this world until it's closed. gameplay.yml stays as it is.
func (w *World) SetGameplay(name string, on bool) error {
	w.mine()
	g, ok := gameplayNamed(name)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoGameplay, name)
	}
	stop, is := w.gameplay[name]
	switch {
	case on && !is:
		if w.gameplay == nil {
			w.gameplay = map[string]func(){}
		}
		w.gameplay[name] = nil // it may ask in Start
		w.s.protect("gameplay "+name, func() { stop = g.Start(w) })
		w.gameplay[name] = stop
	case !on && is:
		delete(w.gameplay, name)
		if stop != nil {
			w.s.protect("gameplay "+name, stop)
		}
	}
	return nil
}

func (w *World) startGameplay() {
	for _, g := range allGameplay() {
		if w.s.gameplayOf(g, w.folder) {
			w.SetGameplay(g.Name, true)
		}
	}
}

func (w *World) stopGameplay() {
	for _, n := range slices.Sorted(maps.Keys(w.gameplay)) {
		w.SetGameplay(n, false)
	}
}

// ---- the settings

const gameplayFile = "gameplay.yml"

type gameplayConfig struct {
	Default map[string]bool            `yaml:"default"`
	Worlds  map[string]map[string]bool `yaml:"worlds"`
}

// gameplayOf tells whether something runs in a world when it's loaded.
func (s *Server) gameplayOf(g *Gameplay, world string) bool {
	if on, ok := s.gameplay.Worlds[world][g.Name]; ok {
		return on
	}
	// chunk-ticking in corelight.yml said this before there was gameplay.yml.
	if g.Name == growth && (slices.Contains(s.Conf.Ticking.Worlds, world) || slices.Contains(s.Conf.Ticking.Worlds, "*")) {
		return true
	}
	if on, ok := s.gameplay.Default[g.Name]; ok {
		return on
	}
	return g.On
}

// loadGameplay reads gameplay.yml, and adds what is new to it.
func loadGameplay(dir string, log *slog.Logger) (c gameplayConfig, err error) {
	file := filepath.Join(dir, gameplayFile)
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return c, os.WriteFile(file, []byte(defaultGameplay()), 0o644)
	} else if err != nil {
		return c, err
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", gameplayFile, err)
	}
	unknown := map[string]bool{}
	known := GameplayNames()
	for _, m := range append(slices.Collect(maps.Values(c.Worlds)), c.Default) {
		for n := range m {
			if !slices.Contains(known, n) {
				unknown[n] = true
			}
		}
	}
	if len(unknown) > 0 {
		log.Warn(gameplayFile+" names parts of the game that this server doesn't have", "unknown", strings.Join(slices.Sorted(maps.Keys(unknown)), ", "), "known", strings.Join(known, ", "))
	}
	return c, nil
}

func defaultGameplay() string {
	var b strings.Builder
	b.WriteString(`# Parts of the game that worlds can do without. What is off isn't started at all and costs nothing.
# "default" is for all worlds, and "worlds" is for single ones, by the name of their folder.
default:
`)
	for _, g := range allGameplay() {
		fmt.Fprintf(&b, "  # %s\n  %s: %v\n", g.About, g.Name, g.On)
	}
	b.WriteString(`# For example:
# worlds:
#   survival:
`)
	for _, g := range allGameplay() {
		fmt.Fprintf(&b, "#     %s: %v\n", g.Name, !g.On)
	}
	b.WriteString("worlds: {}\n")
	return b.String()
}

// ---- what is there

// growth is the first of them.
const growth = "random-ticks"

func init() {
	RegisterGameplay(Gameplay{Name: growth, About: "Plants grow, grass spreads, leaves fall, ice melts, farmland dries out. See also chunk-ticking in corelight.yml.",
		Start: func(w *World) func() {
			w.growthOn, w.NothingGrows = true, false
			end := w.AddSystem(System{Name: "random ticks of blocks", Turn: w.grows})
			return func() {
				end()
				w.growthOn, w.NothingGrows = false, true
				w.nowTicking = nil
			}
		}})
}

// ---- systems for others

// System is a part of a world that needs time again and again, such as the thinking of mobs. All systems of a world share what is
// left of the first half of a tick. If a system needs more, it stops and goes on in its next turn. So a world with too much of it
// gets slower thinking, but not longer ticks.
type System struct {
	// Name is for /timings.
	Name string
	// Every is how many ticks there are from one turn to the next. 0 is the same as 1.
	Every int64
	// Turn does a part of the work. It should do small pieces and ask Turn.More after each.
	Turn func(*Turn)
	// Came may be nil. It's told about every entity that comes into the world, also from the disk, and about those that are there
	// already. So a system can keep a list of those that it cares for, instead of looking through all in every tick.
	Came func(Entity)
}

// Turn is the time that a system has in a tick.
type Turn = turn

// World is where the system runs.
func (t *turn) World() *World { return t.w }

// More tells whether there's time for another piece of work.
func (t *turn) More() bool { return t.more() }

// AddSystem starts a system in this world. The function that it returns ends it.
func (w *World) AddSystem(s System) (end func()) {
	own := &system{name: s.Name, every: s.Every, turn: s.Turn, came: s.Came}
	w.addSystem(own)
	return func() { w.removeSystem(own) }
}
