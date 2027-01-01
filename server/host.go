package server

import (
	"corelight/cpus"
	"errors"
	"slices"
	"sync"
	"time"
)

// This file is for hosts: packages that run plugins which aren't Go code of the server itself, such as package pluginhost. They
// have to know in which loop they are, because they check for their plugins what these may use there.

// Spot is where code runs: the loop of a world, that of the server, or somewhere outside, which is the zero value.
type Spot struct{ l *loop }

// SpotOf returns where a player, a world or the server is now. Outside of that loop it may be another place a moment later.
func SpotOf(at Place) Spot { return Spot{loopOf(at)} }

// CurrentSpot finds out where it is called. That's slower than SpotOf, so use that if a player or a world is at hand.
func CurrentSpot() Spot {
	if l, ok := loops.Load(goroutine()); ok {
		return Spot{l.(*loop)}
	}
	return Spot{}
}

// Holds tells whether a player, a world or the server may be used in this spot. The caller must be there.
func (s Spot) Holds(at Place) bool {
	if s.l == nil || loopOf(at) != s.l {
		return false
	}
	p, ok := at.(*Player)
	return !ok || !p.away.Load()
}

// Server tells whether this is the server's own loop.
func (s Spot) Server() bool { return s.l != nil && s.l.main }

// World is the world whose loop this is, or nil.
func (s Spot) World() *World {
	if s.l == nil {
		return nil
	}
	return s.l.world
}

// Name says for people where this is. It's empty outside of the loops.
func (s Spot) Name() string {
	if s.l == nil {
		return ""
	}
	return title(s.l.name)
}

// Waits is for hosts whose plugins can't be used in two places at once. It's called when code in this spot has to wait for a plugin,
// with the Name of the spot that is using it, and what it returns when the waiting is over. The timings show it.
func (s Spot) Waits(plugin, in string) (over func()) {
	if s.l == nil || s.l.clock == nil {
		return func() {}
	}
	return s.l.clock.waits(plugin, in)
}

// Kept is a place for something that a host wants to keep for each loop. Only code in that loop may use it. It's nil outside.
func (s Spot) Kept() *any {
	if s.l == nil {
		return nil
	}
	return &s.l.kept
}

// Guard runs something of the plugin. A panic goes to the log, and the time counts as the plugin's.
func (c *Context) Guard(at Spot, what string, f func()) { c.protectIn(at.l, what, f) }

// Run is at.Do for a plugin: f doesn't run any more when the plugin has ended.
func (c *Context) Run(at Place, what string, f func()) bool {
	return at.Do(func() {
		if c.enabled.Load() {
			c.protectIn(loopOf(at), what, f)
		}
	})
}

// Enabled tells whether the plugin is on. It's false from the end of Disable on.
func (c *Context) Enabled() bool { return c.enabled.Load() }

// End turns the plugin off at once, without calling Disable. It's for plugins that have crashed, and can be called everywhere.
func (c *Context) End() {
	c.Server.mu.Lock()
	c.Server.plugins = slices.DeleteFunc(slices.Clone(c.Server.plugins), func(o *Context) bool { return o == c })
	c.Server.mu.Unlock()
	c.remove()
}

// Again enables a plugin that has ended. It must be called in the server's loop. The plugin is disabled before those that were
// enabled before it, so nothing changes for plugins that need it.
func (c *Context) Again() error {
	if c.enabled.Load() {
		return errors.New("the plugin is still on")
	}
	if c.Server.stopping.Load() {
		return errors.New("the server is stopping")
	}
	if !c.Server.enable(c.Plugin) {
		return errors.New("the plugin couldn't be enabled")
	}
	return nil
}

// Left is closed when the player has left and everything is saved.
func (p *Player) Left() <-chan struct{} { return p.hasLeft }

// Closed tells whether the world was closed.
func (w *World) Closed() bool { return w.closed.Load() }

// LoadConfig reads the settings in a server's folder. What is missing is written there.
func LoadConfig(path string) (Config, error) { return loadConfig(path) }

// PluginLimits are what each plugin of a host may use.
type PluginLimits struct {
	Memory  int           // MiB
	Call    time.Duration // for one call, such as an event
	Start   time.Duration // for loading, enabling and disabling
	Restart int           // how often it's started again after crashes within ten minutes
	Unsaved int64         // bytes of files that wait for the disk, for all plugins together
}

// PluginLimits returns the limits from the settings.
func (c *Config) PluginLimits() PluginLimits {
	memory, _ := memoryLimit(c.Performance.Memory, cpus.Available())
	return PluginLimits{
		Memory:  int(max(16, min(4096, c.Plugins.Memory.of(4096<<20, 128<<20)>>20))),
		Call:    time.Duration(c.Plugins.Call) * time.Millisecond,
		Start:   time.Duration(c.Plugins.Start) * time.Second,
		Restart: c.Plugins.Restarts,
		Unsaved: unsavedLimit(memory),
	}
}

var addedPacks struct {
	sync.Mutex
	closed bool
	list   []*pack
}

// AddResourcePack gives all players a resource pack: a zip file with a manifest.json. Like custom items it must be added before the
// server starts. The packs in the folder resource_packs are more important.
func AddResourcePack(zip []byte) error {
	p, err := readPack(zip)
	if err != nil {
		return err
	}
	addedPacks.Lock()
	defer addedPacks.Unlock()
	if addedPacks.closed {
		return errors.New("resource packs must be added before the server starts")
	}
	if slices.ContainsFunc(addedPacks.list, func(o *pack) bool { return o.id == p.id }) {
		return errors.New("there's another resource pack with the same ID")
	}
	addedPacks.list = append(addedPacks.list, p)
	return nil
}

func (s *Server) addPacks() {
	addedPacks.Lock()
	defer addedPacks.Unlock()
	addedPacks.closed = true
	for _, p := range addedPacks.list {
		if slices.ContainsFunc(s.packs.list, func(o *pack) bool { return o.id == p.id }) {
			s.Log.Info("The folder resource_packs has another version of a plugin's resource pack, which is used instead", "pack", p.id)
			continue
		}
		s.packs.list = append(s.packs.list, p)
	}
}

// PackInfo describes a resource pack that players get.
type PackInfo struct {
	ID, Version string
	Size        int // in bytes
}

// ResourcePacks returns the resource packs that players get, the most important first.
func (s *Server) ResourcePacks() (out []PackInfo) {
	for _, p := range s.packs.list {
		out = append(out, PackInfo{p.id.String(), p.version, len(p.data)})
	}
	return out
}
