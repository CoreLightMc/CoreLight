// Package gamedata holds the vanilla data files (block palettes, item lists, recipes, upgrade rules)
// the server is built with. tools/gamedata/build.py makes the archive.
package gamedata

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"
)

//go:embed gamedata.zip
var archive []byte

var open = sync.OnceValue(func() *zip.Reader {
	r, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		panic(fmt.Errorf("gamedata.zip is damaged: %w", err))
	}
	return r
})

// Read returns a file of the archive. The files are part of the program, so a missing one is a bug and panics.
func Read(name string) []byte {
	f, err := open().Open(name)
	if err != nil {
		panic(fmt.Errorf("game data %s: %w", name, err))
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		panic(fmt.Errorf("game data %s: %w", name, err))
	}
	return b
}

// JSON decodes a file of the archive into v.
func JSON(name string, v any) {
	if err := json.Unmarshal(Read(name), v); err != nil {
		panic(fmt.Errorf("game data %s: %w", name, err))
	}
}

// Exists reports whether the archive has the file.
func Exists(name string) bool {
	_, err := fs.Stat(open(), name)
	return err == nil
}

// List returns the names of the files directly inside a folder, sorted.
func List(dir string) []string {
	var out []string
	for _, f := range open().File {
		if rest, ok := strings.CutPrefix(f.Name, dir+"/"); ok && !strings.Contains(rest, "/") {
			out = append(out, f.Name)
		}
	}
	return out
}
