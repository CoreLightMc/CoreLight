// Package pluginhost runs plugins that are WebAssembly modules. It loads them from the folder plugins, gives them the functions and
// events of the plugin API (see package pluginapi), and keeps the server going if one of them fails.
//
// For the server each of them is a plugin like all others, so they can depend on each other, whatever they are written in.
package pluginhost

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"corelight/block"
	"corelight/item"
	"corelight/pluginapi"
	"corelight/server"
	"corelight/wasm"
)

// Host has all WebAssembly plugins of a server.
type Host struct {
	log     *slog.Logger
	limits  server.PluginLimits
	unsaved unsaved
	players table[*server.Player]
	worlds  table[*server.World]

	mu      sync.Mutex
	plugins map[string]*Plugin // by the name in lower case
}

// Plugin is a plugin that could be loaded.
type Plugin struct {
	*pluginapi.Manifest
	host   *Host
	from   string // its file or folder, for the log
	code   []byte
	module *wasm.Module
	cache  *wasm.Cache
	log    *slog.Logger
	files  files

	life    *life // the one that runs now; Host.mu
	added   map[string]bool
	closed  bool // nothing can be added to the game any more
	crashes []time.Time
}

// Load finds the plugins in a server's folder, loads them and registers them with the server, which must not have started yet.
// Plugins that can't be loaded are left out, and the reason is in the log.
func Load(dir string, log *slog.Logger) *Host {
	h := &Host{log: log, plugins: map[string]*Plugin{}}
	h.players.gone = func(p *server.Player) bool {
		select {
		case <-p.Left():
			return true
		default:
			return false
		}
	}
	h.worlds.gone = (*server.World).Closed
	conf, err := server.LoadConfig(dir)
	if err != nil {
		return h // the server says so itself
	}
	h.limits = conf.PluginLimits()
	h.unsaved.budget.Limit, h.unsaved.patience = h.limits.Unsaved, patience
	list := h.find(filepath.Join(dir, "plugins"))
	list = slices.DeleteFunc(list, func(p *Plugin) bool {
		return slices.ContainsFunc(conf.DisabledPlugins, func(n string) bool { return strings.EqualFold(n, p.Name) })
	})
	if len(list) == 0 {
		return h
	}
	list = h.compile(list, filepath.Join(dir, "cache", "wasm"))
	for _, p := range h.order(list) {
		p.files.dir, p.files.shared = filepath.Join(dir, "plugin_data", p.Name), &h.unsaved
		if err := p.load(); err != nil {
			log.Error("the plugin "+p.Name+" can't be loaded", "plugin", p.Name, "err", err)
			p.module.Close()
			continue
		}
		h.plugins[strings.ToLower(p.Name)] = p
	}
	h.checkGame()
	for _, p := range h.plugins {
		p.closed = true
	}
	for _, p := range h.order(slices.Collect(maps.Values(h.plugins))) {
		server.Register(server.Plugin{Name: p.Name, Version: p.Version, Depend: sortedKeys(p.Depends), After: sortedKeys(p.Optional), Enable: p.enable, Disable: p.disable})
	}
	return h
}

func sortedKeys[K cmp.Ordered, V any](m map[K]V) []K { return slices.Sorted(maps.Keys(m)) }

// ---- finding them

// find reads all plugins: modules with their manifest inside, and folders with a manifest.
func (h *Host) find(dir string) (list []*Plugin) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			h.log.Error("the plugins can't be read", "err", err)
		}
		return nil
	}
	names := map[string]string{}
	for _, e := range entries {
		at := filepath.Join(dir, e.Name())
		if strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "_") {
			continue
		}
		var p *Plugin
		var err error
		if st, bad := os.Stat(at); bad == nil && st.IsDir() {
			if !pluginapi.IsFolder(at) {
				continue // a plugin in Go that is built into the server
			}
			p, err = readFolder(at)
		} else if strings.EqualFold(filepath.Ext(at), ".wasm") {
			p, err = readModule(at)
		} else {
			continue
		}
		from := "plugins/" + e.Name()
		if err == nil {
			err = pluginapi.Compatible(p.API, APIVersion)
		}
		if err == nil {
			if other := names[strings.ToLower(p.Name)]; other != "" {
				err = fmt.Errorf("%s is a plugin with the same name, %s", other, p.Name)
			}
		}
		if err != nil {
			h.log.Error(from+" can't be loaded", "err", err)
			continue
		}
		names[strings.ToLower(p.Name)] = from
		p.host, p.from, p.added, p.log = h, from, map[string]bool{}, h.log.With("plugin", p.Name)
		list = append(list, p)
	}
	return list
}

const longestModule = 256 << 20

func readCode(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > longestModule {
		return nil, fmt.Errorf("the module has %d MiB, which is too much", st.Size()>>20)
	}
	return os.ReadFile(path)
}

func readModule(path string) (*Plugin, error) {
	code, err := readCode(path)
	if err != nil {
		return nil, err
	}
	b := wasm.CustomSection(code, pluginapi.ManifestSection)
	if b == nil {
		return nil, errors.New("there is no manifest in the module; build it with \"corelight plugin build\", or put it into a folder with its plugin.yml")
	}
	m, err := pluginapi.ParseManifest(b)
	if err != nil {
		return nil, err
	}
	return &Plugin{Manifest: m, code: code}, nil
}

func readFolder(dir string) (*Plugin, error) {
	b, err := os.ReadFile(filepath.Join(dir, pluginapi.ManifestFile))
	if err != nil {
		return nil, err
	}
	m, err := pluginapi.ParseManifest(b)
	if err != nil {
		return nil, err
	}
	code, err := readCode(filepath.Join(dir, m.Main))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("there is no %s in the folder; it's made with \"corelight plugin build\"", m.Main)
	}
	return &Plugin{Manifest: m, code: code}, err
}

// ---- making them ready

// compile turns the modules into machine code, several at the same time. The result is kept in a folder, so it's only done once for
// each version of a plugin.
func (h *Host) compile(list []*Plugin, cache string) []*Plugin {
	functions := Functions()
	limits := wasm.Limits{Memory: h.limits.Memory, Call: h.limits.Call, Start: h.limits.Start}
	places := make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2))
	var wait sync.WaitGroup
	keep := make([]string, len(list))
	errs := make([]error, len(list))
	for i, p := range list {
		wait.Go(func() {
			places <- struct{}{}
			defer func() { <-places }()
			sum := sha256.Sum256(p.code)
			keep[i] = strings.ToLower(p.Name) + "-" + hex.EncodeToString(sum[:8])
			c, err := wasm.OpenCache(filepath.Join(cache, keep[i]))
			if err != nil {
				h.log.Warn("compiled plugins can't be kept, so they are compiled at each start", "err", err)
				c = nil
			}
			p.module, errs[i] = wasm.Compile(p.Name, p.code, functions, limits, c, p.log)
			p.code = nil
		})
	}
	wait.Wait()
	if old, err := os.ReadDir(cache); err == nil {
		for _, d := range old { // of older versions
			if d.IsDir() && !slices.Contains(keep, d.Name()) {
				os.RemoveAll(filepath.Join(cache, d.Name()))
			}
		}
	}
	var good []*Plugin
	for i, p := range list {
		if errs[i] != nil {
			h.log.Error(p.from+" can't be loaded", "plugin", p.Name, "err", errs[i])
			continue
		}
		good = append(good, p)
	}
	return good
}

// order sorts plugins so that each comes after those that it needs, and leaves out those that miss something.
func (h *Host) order(list []*Plugin) (out []*Plugin) {
	slices.SortFunc(list, func(a, b *Plugin) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	versions := map[string]string{}
	for _, p := range server.Registered() {
		versions[strings.ToLower(p.Name)] = p.Version
	}
	native := maps.Clone(versions)
	for _, p := range list {
		versions[strings.ToLower(p.Name)] = p.Version
	}
	missing := func(p *Plugin) (what []string) {
		for _, n := range sortedKeys(p.Depends) {
			v, ok := versions[strings.ToLower(n)]
			switch want := p.Depends[n]; {
			case !ok:
				what = append(what, strings.TrimSpace(n+" "+want.String())+", which isn't there")
			case !want.Allows(v):
				what = append(what, n+" "+want.String()+", but "+v+" is installed")
			}
		}
		return what
	}
	for again := true; again; { // without one, others may miss it
		again = false
		list = slices.DeleteFunc(list, func(p *Plugin) bool {
			what := missing(p)
			if what == nil {
				return false
			}
			h.log.Error("the plugin "+p.Name+" can't be loaded because it needs other plugins", "plugin", p.Name, "needs", strings.Join(what, "; "))
			delete(versions, strings.ToLower(p.Name))
			p.module.Close()
			again = true
			return true
		})
	}
	for _, p := range list {
		for n, want := range p.Optional {
			if v, ok := versions[strings.ToLower(n)]; ok && !want.Allows(v) {
				p.log.Warn("another plugin has a version that this one doesn't know", "other", n, "version", v, "wants", want.String())
			}
		}
	}
	done := map[string]bool{}
	for n := range native {
		done[n] = true
	}
	for optional := true; len(list) > 0; {
		n := slices.IndexFunc(list, func(p *Plugin) bool {
			ready := func(n string) bool {
				_, there := versions[strings.ToLower(n)]
				return !there || done[strings.ToLower(n)]
			}
			for n := range p.Depends {
				if !ready(n) {
					return false
				}
			}
			for n := range p.Optional {
				if optional && !ready(n) {
					return false
				}
			}
			return true
		})
		if n < 0 {
			if optional {
				optional = false // they want each other, but can do without
				continue
			}
			var names []string
			for _, p := range list {
				names = append(names, p.Name)
				p.module.Close()
			}
			h.log.Error("these plugins can't be loaded because they need each other", "plugins", strings.Join(names, ", "))
			break
		}
		done[strings.ToLower(list[n].Name)] = true
		out = append(out, list[n])
		list = slices.Delete(list, n, n+1)
	}
	return out
}

// checkGame looks for names of items that nobody has added. In the server's own code that's a reason not to start, but a plugin
// shouldn't be able to prevent that.
func (h *Host) checkGame() {
	wrong := func(owner, name string) bool {
		if name == "" {
			return false
		}
		if _, ok := item.New(name, 1); ok {
			return false
		}
		h.log.Error("a custom item or block names an item that doesn't exist", "in", owner, "item", name)
		return true
	}
	ours := map[string]bool{}
	for _, p := range h.plugins {
		maps.Copy(ours, p.added)
	}
	for _, t := range block.Customs() {
		if c := t.Custom(); ours["block "+t.Name] {
			c.Drops = slices.DeleteFunc(c.Drops, func(d block.Drop) bool { return wrong(t.Name, d.Item) })
		}
	}
	for _, c := range item.Customs() {
		if !ours["item "+c.Name] {
			continue
		}
		if wrong(c.Name, c.Repair) {
			c.Repair = ""
		}
		if c.Food != nil && wrong(c.Name, c.Food.Leaves) {
			c.Food.Leaves = ""
		}
	}
}

// ---- their lives

// load begins a new life.
func (p *Plugin) load() error {
	l := &life{p: p}
	by := callerAt(server.CurrentSpot())
	i, err := p.module.Start(l, &by.Caller)
	if err != nil {
		return err
	}
	l.i, l.loading = i, true
	err = l.send(server.CurrentSpot(), kindLoad, 0, nil, readError)
	l.loading = false
	if err != nil {
		l.end()
		return err
	}
	p.host.mu.Lock()
	p.life = l
	p.host.mu.Unlock()
	return nil
}

func (p *Plugin) enable(ctx *server.Context) error {
	p.log = ctx.Log
	if p.life == nil { // it's started again
		if err := p.load(); err != nil {
			return err
		}
	}
	l := p.life
	l.ctx = ctx
	for _, n := range sortedKeys(p.Permissions) {
		ctx.Server.AddPermission(n, server.Default(max(0, slices.Index(pluginapi.Defaults, p.Permissions[n].Default))))
	}
	if err := l.send(server.CurrentSpot(), kindEnable, 0, nil, readError); err != nil {
		p.forget(l)
		return err
	}
	l.enabled.Store(true)
	return nil
}

func (p *Plugin) disable(ctx *server.Context) {
	defer p.files.finish(ctx)
	l := p.life
	if l == nil {
		return
	}
	l.enabled.Store(false)
	if err := l.send(server.CurrentSpot(), kindDisable, 0, nil, func(c *call) {
		if len(c.r.b) > 0 {
			readError(c)
		}
	}); err != nil {
		ctx.Log.Error("the plugin couldn't be disabled as it should", "err", err)
	}
	p.forget(l)
}

// forget ends a life and takes away what the plugin has left in the game.
func (p *Plugin) forget(l *life) {
	p.host.mu.Lock()
	if p.life == l {
		p.life = nil
	}
	p.host.mu.Unlock()
	l.end()
}

// crashed is called right when it happens, wherever that is.
func (p *Plugin) crashed(l *life) {
	p.host.mu.Lock()
	if p.life == l {
		p.life = nil
	}
	p.host.mu.Unlock()
	if !l.enabled.Load() { // Enable gives the error to the server, which does the rest
		return
	}
	ctx, s := l.ctx, l.ctx.Server
	// Not here: the crash may be in the middle of an event, and what follows asks for more than that allows.
	go func() {
		ctx.End()
		if own := l.recipes; len(own) > 0 {
			s.RemoveRecipes(func(r *item.Recipe) bool { return slices.Contains(own, r) })
		}
		for _, x := range l.leaves {
			x.remove()
		}
		now := time.Now()
		p.host.mu.Lock()
		p.crashes = append(slices.DeleteFunc(p.crashes, func(t time.Time) bool { return now.Sub(t) > crashTime }), now)
		n := len(p.crashes)
		p.host.mu.Unlock()
		if n > p.host.limits.Restart {
			ctx.Log.Error("the plugin stays off until the server is started again", "crashes", n)
			return
		}
		time.Sleep(restartAfter)
		s.Do(func() {
			if err := ctx.Again(); err != nil {
				ctx.Log.Error("the plugin couldn't be started again", "err", err)
			}
		})
	}()
}

const crashTime = 10 * time.Minute

var restartAfter = time.Second
