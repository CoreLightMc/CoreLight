// Finds the plugins in plugins/local and writes plugins/local.go, which builds them into the server.
// Run it in the project's folder: go run ./tools/plugins
package main

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"corelight/launcher"
)

const (
	folder = "plugins/local"
	file   = "plugins/local.go"
)

func main() {
	found, err := find()
	if err == nil {
		err = write(found)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "The plugins couldn't be listed:", err)
		os.Exit(1)
	}
	for _, p := range found {
		fmt.Println("Plugin:", strings.TrimPrefix(p, folder+"/"))
	}
}

// find returns the folders right in plugins/local that have Go code.
func find() (out []string, err error) {
	dirs, err := os.ReadDir(folder)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(folder, d.Name(), "*.go"))
		for _, f := range files {
			if !strings.HasSuffix(f, "_test.go") {
				out = append(out, path.Join(folder, d.Name()))
				break
			}
		}
	}
	return out, nil
}

func write(found []string) error {
	if len(found) == 0 {
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	names := make([]string, len(found))
	for i, p := range found {
		names[i] = path.Base(p)
	}
	b := launcher.Imports(names)
	if old, err := os.ReadFile(file); err == nil && bytes.Equal(old, b) {
		return nil
	}
	return os.WriteFile(file, b, 0o644)
}
