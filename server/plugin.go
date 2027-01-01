package server

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"gopkg.in/yaml.v3"
)

// Plugin adds something to the server. Plugins are Go packages that are built into the server and call Register in init.
type Plugin struct {
	Name    string
	Version string
	// Depend are the names of plugins that must be enabled before this one.
	Depend []string
	// After are the names of plugins that are enabled before this one if they are there. It can do without them.
	After []string
	// Enable starts the plugin, in the server's loop. If it returns an error, the plugin stays off.
	Enable func(*Context) error
	// Disable is called when the server stops, after all players have left. It may be nil. Async work that is still going on
	// or is started here gets 15 seconds to finish, so this is the place to save the last things.
	Disable func(*Context)
}

var registered []Plugin

// Register makes a plugin known. It must be called before the server starts, usually in the plugin's init function.
func Register(p Plugin) { registered = append(registered, p) }

// Registered returns all plugins that are known, whether they are enabled or not.
func Registered() []Plugin { return slices.Clone(registered) }

// Context is what a plugin works with. Events, commands and tasks made with it end together with the plugin.
type Context struct {
	Server *Server
	Plugin Plugin
	Log    *slog.Logger

	enabled atomic.Bool
	working atomic.Int64 // pieces of Async work
	mu      sync.Mutex
	ends    []func()
}

// atEnd calls f when the plugin ends.
func (c *Context) atEnd(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ends = append(c.ends, f)
}

func (c *Context) protect(what string, f func()) { c.protectIn(nil, what, f) }

// protectIn is protect in a loop that is known, or nil.
func (c *Context) protectIn(l *loop, what string, f func()) {
	if c.Server.recording.Load() == nil {
		c.run(what, f)
		return
	}
	c.Server.timedIn(l, pluginGroup+c.Plugin.Name, what, func() { c.run(what, f) })
}

func (c *Context) run(what string, f func()) {
	defer c.Server.rescue(what, c.Plugin.Name)
	f()
}

// Folder is where the plugin keeps its files: plugin_data/<name>. It's made if needed.
func (c *Context) Folder() string {
	dir := filepath.Join(c.Server.Path, "plugin_data", c.Plugin.Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.Log.Error("folder couldn't be made", "err", err)
	}
	return dir
}

// Config reads a YAML file of the plugin into v, a pointer to a struct or map. If the file doesn't exist, it's written with
// the content of def first.
func (c *Context) Config(name, def string, v any) error {
	b, err := fileOr(filepath.Join(c.Folder(), name), def)
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// SaveConfig writes v to a YAML file of the plugin.
func (c *Context) SaveConfig(name string, v any) error {
	b, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(c.Folder(), name), b)
}

// Plugins returns the enabled plugins.
func (s *Server) Plugins() []Plugin {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Plugin
	for _, c := range s.plugins {
		out = append(out, c.Plugin)
	}
	return out
}

func (s *Server) enablePlugins() {
	left := slices.DeleteFunc(slices.Clone(registered), func(p Plugin) bool {
		return slices.ContainsFunc(s.Conf.DisabledPlugins, func(n string) bool { return strings.EqualFold(n, p.Name) })
	})
	enabled := map[string]bool{}
	waits := func(p Plugin) bool {
		return slices.ContainsFunc(p.After, func(n string) bool {
			return !strings.EqualFold(n, p.Name) && slices.ContainsFunc(left, func(o Plugin) bool { return strings.EqualFold(o.Name, n) })
		})
	}
	for progress, patient := true, true; progress || patient; {
		if !progress { // whoever they wait for needs something that isn't there
			patient = false
		}
		progress = false
		for i := 0; i < len(left); i++ {
			p := left[i]
			if slices.ContainsFunc(p.Depend, func(n string) bool { return !enabled[strings.ToLower(n)] }) || patient && waits(p) {
				continue
			}
			left = slices.Delete(left, i, i+1)
			i--
			if enabled[strings.ToLower(p.Name)] {
				s.Log.Error("two plugins have the same name", "plugin", p.Name)
				continue
			}
			if s.enable(p) {
				enabled[strings.ToLower(p.Name)] = true
				progress = true
			}
		}
	}
	for _, p := range left {
		s.Log.Error("plugin wasn't enabled because it needs others", "plugin", p.Name, "needs", strings.Join(p.Depend, ", "))
	}
}

func (s *Server) enable(p Plugin) bool {
	c := &Context{Server: s, Plugin: p, Log: s.Log.With("plugin", p.Name)}
	c.enabled.Store(true)
	err := fmt.Errorf("it crashed")
	s.begin(s)
	c.protect("start", func() { err = p.Enable(c) })
	if err != nil {
		c.Log.Error("plugin couldn't be enabled", "err", err)
		c.remove()
		return false
	}
	s.mu.Lock()
	s.plugins = append(s.plugins, c)
	s.mu.Unlock()
	s.Log.Info("Enabled "+p.Name+" "+p.Version, "category", "PLUGIN")
	return true
}

func (c *Context) disable() {
	if !c.enabled.Load() {
		return
	}
	if c.Plugin.Disable != nil {
		c.protect("end", func() { c.Plugin.Disable(c) })
	}
	c.remove()
}

func (c *Context) remove() {
	c.enabled.Store(false)
	c.Server.events.removePlugin(c)
	c.Server.commands.removePlugin(c)
	c.mu.Lock()
	ends := c.ends
	c.ends = nil
	c.mu.Unlock()
	for _, f := range ends {
		c.protect("end", f)
	}
	c.Server.mu.Lock()
	defer c.Server.mu.Unlock()
	for _, t := range c.Server.tasks {
		if t.ctx == c {
			t.Cancel()
		}
	}
}
