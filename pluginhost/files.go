package pluginhost

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"corelight/internal/keep"
	"corelight/server"
)

// files are those of one plugin, in plugin_data/<name>. Writing is done in the background, because a slow disk mustn't hold up a
// world. Until it's done, reading gives what is waiting.
type files struct {
	dir string

	once    sync.Once
	ctx     atomic.Pointer[server.Context] // who has work done in the background
	waiting keep.Files
	writing sync.Mutex // one at a time
	shared  *unsaved
}

// unsaved is what the files of all plugins have in common.
type unsaved struct {
	budget   keep.Budget
	mu       sync.Mutex
	patience time.Duration // what is left of it
}

const (
	// mostUnsaved is how many files of a plugin may fail to be written before it can't make new ones.
	mostUnsaved = 1000
	// patience is how long the server tries in vain to write the last files of plugins when it stops, for all of them together.
	// Each one gets a moment in any case.
	patience      = 3 * time.Second
	leastPatience = 100 * time.Millisecond
)

// later returns the files that wait, ready for more.
func (f *files) later(ctx *server.Context) *keep.Files {
	f.ctx.Store(ctx)
	f.once.Do(func() {
		f.waiting.Run = func(work func()) {
			server.Async(f.ctx.Load(), func() struct{} { work(); return struct{}{} }, nil)
		}
		f.waiting.Write = f.write
		f.waiting.Budget, f.waiting.Share = &f.shared.budget, f.shared.budget.Limit/2
		f.waiting.Report = func(n int, name string, err error) {
			log := f.ctx.Load().Log
			if n == 0 {
				log.Info("all files of the plugin are written again")
				return
			}
			log.Error("a file of the plugin couldn't be written; it's kept in memory and tried again", "files", n, "file", name, "err", err)
		}
	})
	return &f.waiting
}

// finish writes what is left when the plugin ends.
func (f *files) finish(ctx *server.Context) {
	if n, _ := f.waiting.Count(); n == 0 {
		return
	}
	f.shared.mu.Lock()
	defer f.shared.mu.Unlock()
	if err := f.later(ctx).Finish(max(leastPatience, f.shared.patience)); err != nil {
		f.shared.patience = 0
		ctx.Log.Error("files of the plugin couldn't be written", "err", err)
	}
	f.waiting.Stop()
}

var errPath = errors.New("only files in the plugin's own folder can be used, with names such as data/kits.json")

func (f *files) clean(name string) (string, error) {
	name = path.Clean(strings.ReplaceAll(name, `\`, "/"))
	if name == "." || !filepath.IsLocal(filepath.FromSlash(name)) {
		return "", errPath
	}
	return name, nil
}

// open opens the plugin's folder. Nothing in it can lead out of it, not even a link.
func (f *files) open(create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(f.dir, 0o755); err != nil {
			return nil, err
		}
	}
	return os.OpenRoot(f.dir)
}

func (f *files) read(name string) ([]byte, error) {
	name, err := f.clean(name)
	if err != nil {
		return nil, err
	}
	if data, ok := f.waiting.Get(name); ok {
		if data == nil {
			return nil, os.ErrNotExist
		}
		return bytes.Clone(data), nil
	}
	root, err := f.open(false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.ReadFile(name)
}

func (f *files) list(folder string) ([]string, error) {
	if folder == "" {
		folder = "."
	} else if folder = path.Clean(strings.ReplaceAll(folder, `\`, "/")); !filepath.IsLocal(filepath.FromSlash(folder)) {
		return nil, errPath
	}
	names := map[string]bool{}
	root, err := f.open(false)
	if err == nil {
		defer root.Close()
		var entries []fs.DirEntry
		if entries, err = fs.ReadDir(root.FS(), folder); err == nil {
			for _, e := range entries {
				if n := e.Name(); e.IsDir() {
					names[n+"/"] = true
				} else if !strings.HasSuffix(n, temporary) {
					names[n] = true
				}
			}
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f.waiting.Each(func(name string, data []byte) {
		rest := name
		if folder != "." {
			var ok bool
			if rest, ok = strings.CutPrefix(name, folder+"/"); !ok {
				return
			}
		}
		if sub, _, ok := strings.Cut(rest, "/"); ok {
			if data != nil {
				names[sub+"/"] = true
			}
		} else if data == nil {
			delete(names, rest)
		} else {
			names[rest] = true
		}
	})
	return sortedKeys(names), nil
}

const temporary = ".tmp"

// change writes or, if data is nil, deletes a file. Without a server it does so at once.
func (f *files) change(ctx *server.Context, name string, data []byte) error {
	name, err := f.clean(name)
	if err != nil {
		return err
	}
	if strings.HasSuffix(name, temporary) {
		return fmt.Errorf("names can't end with %s", temporary)
	}
	if ctx == nil {
		return f.write(name, data)
	}
	if _, ok := f.waiting.Get(name); !ok {
		if _, failing := f.waiting.Count(); failing >= mostUnsaved {
			return fmt.Errorf("%d files of the plugin couldn't be written yet, so there can't be new ones", failing)
		}
	}
	return f.later(ctx).Offer(name, data)
}

func (f *files) write(name string, data []byte) error {
	f.writing.Lock()
	defer f.writing.Unlock()
	root, err := f.open(true)
	if err != nil {
		return err
	}
	defer root.Close()
	if data == nil {
		if err := root.Remove(name); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if d := path.Dir(name); d != "." {
		if err := root.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	// If the power goes off in the middle, the old file is still there.
	if err := root.WriteFile(name+temporary, data, 0o644); err != nil {
		return err
	}
	return root.Rename(name+temporary, name)
}

func (c *call) readFile(name string) ([]byte, bool) {
	b, err := c.l.p.files.read(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		c.fail(err)
	}
	return b, err == nil
}

func (c *call) writeFile(name string, data []byte) error {
	if data == nil {
		data = []byte{}
	}
	return c.l.p.files.change(c.l.ctx, name, data)
}

func (c *call) deleteFile(name string) error { return c.l.p.files.change(c.l.ctx, name, nil) }

func (c *call) listFiles(folder string) ([]string, error) { return c.l.p.files.list(folder) }
