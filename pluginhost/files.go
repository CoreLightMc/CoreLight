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

	"corelight/server"
)

// files are those of one plugin, in plugin_data/<name>. Writing is done in the background, because a slow disk mustn't hold up a
// world. Until it's done, reading gives what is waiting.
type files struct {
	dir string

	mu      sync.Mutex
	waiting map[string]*pendingFile
	writing sync.Mutex // one at a time, so that nothing overtakes
}

type pendingFile struct{ data []byte } // nil to delete it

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
	f.mu.Lock()
	p := f.waiting[name]
	f.mu.Unlock()
	if p != nil {
		if p.data == nil {
			return nil, os.ErrNotExist
		}
		return bytes.Clone(p.data), nil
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
	f.mu.Lock()
	defer f.mu.Unlock()
	for name, p := range f.waiting {
		rest := name
		if folder != "." {
			var ok bool
			if rest, ok = strings.CutPrefix(name, folder+"/"); !ok {
				continue
			}
		}
		if sub, _, ok := strings.Cut(rest, "/"); ok {
			if p.data != nil {
				names[sub+"/"] = true
			}
		} else if p.data == nil {
			delete(names, rest)
		} else {
			names[rest] = true
		}
	}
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
		f.writing.Lock()
		defer f.writing.Unlock()
		return f.write(name, data)
	}
	p := &pendingFile{data}
	f.mu.Lock()
	if f.waiting == nil {
		f.waiting = map[string]*pendingFile{}
	}
	f.waiting[name] = p
	f.mu.Unlock()
	server.Async(ctx, func() struct{} {
		f.writing.Lock()
		defer f.writing.Unlock()
		f.mu.Lock()
		now := f.waiting[name]
		f.mu.Unlock()
		if now == nil { // someone has written this and what came later
			return struct{}{}
		}
		if err := f.write(name, now.data); err != nil {
			ctx.Log.Error("a file of the plugin couldn't be written", "file", name, "err", err)
		}
		f.mu.Lock()
		if f.waiting[name] == now {
			delete(f.waiting, name)
		}
		f.mu.Unlock()
		return struct{}{}
	}, nil)
	return nil
}

func (f *files) write(name string, data []byte) error {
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
