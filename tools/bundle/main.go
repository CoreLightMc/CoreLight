// Builds the server together with its own source, so that it can build the plugins that people put into its folder:
//
//	go run ./tools/bundle -o bin/corelight
//
// GOOS and GOARCH choose the system, as with go build. The source is a zip file at the end of the program.
package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"compress/flate"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"corelight/launcher"
)

func main() {
	out := flag.String("o", "bin/corelight", "the program to write")
	flag.Parse()
	if err := bundle(*out); err != nil {
		fmt.Fprintln(os.Stderr, "The program couldn't be built:", err)
		os.Exit(1)
	}
}

func bundle(out string) error {
	tmp, err := os.MkdirTemp("", "corelight-bundle")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	program := filepath.Join(tmp, "program")
	built := make(chan error, 1)
	go func() {
		_, err := run("build", "-trimpath", "-ldflags=-s -w", "-o", program, ".")
		built <- err
	}()
	own, imports, err := source()
	var others string
	if err == nil {
		others, err = vendored(tmp, imports)
	}
	if err = errors.Join(err, <-built); err != nil {
		return err
	}
	if err := attach(program, own, others); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return move(program, out)
}

// source finds the project's own files that are needed to build the server, and nothing else that lies in the folder: the name in
// the zip file -> where it is now. It also returns the packages of others that they import.
func source() (files map[string]string, imports []string, err error) {
	files = map[string]string{"go.mod": "go.mod", "go.sum": "go.sum", "LICENSE": "LICENSE", "NOTICE.md": "NOTICE.md"}
	list, err := run("list", "-json=ImportPath,Dir,Imports,GoFiles,IgnoredGoFiles,OtherFiles,EmbedFiles", "./...")
	if err != nil {
		return nil, nil, err
	}
	root, err := os.Getwd()
	if err != nil {
		return nil, nil, err
	}
	for d := json.NewDecoder(bytes.NewReader(list)); ; {
		var p struct {
			ImportPath, Dir                                          string
			Imports, GoFiles, IgnoredGoFiles, OtherFiles, EmbedFiles []string
		}
		if err := d.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return nil, nil, err
		}
		dir := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, "corelight"), "/")
		if first, _, _ := strings.Cut(dir, "/"); slices.Contains([]string{"tools", "docs", "examples", "test-lists"}, first) {
			continue
		}
		for _, i := range p.Imports {
			if first, _, _ := strings.Cut(i, "/"); strings.Contains(first, ".") {
				imports = append(imports, i)
			}
		}
		for _, f := range slices.Concat(p.GoFiles, p.IgnoredGoFiles, p.OtherFiles, p.EmbedFiles) {
			if !strings.HasSuffix(f, "_test.go") {
				files[path.Join(dir, filepath.ToSlash(f))] = filepath.Join(root, filepath.FromSlash(dir), f)
			}
		}
	}
	slices.Sort(imports)
	return files, slices.Compact(imports), nil
}

// vendored returns a zip file with the other modules. Go needs up to a minute to collect them, so it's kept for the next time.
func vendored(tmp string, imports []string) (string, error) {
	h := sha256.New()
	for _, f := range []string{"go.mod", "go.sum"} {
		b, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		h.Write(b)
	}
	io.WriteString(h, strings.Join(imports, " "))
	folder, err := os.UserCacheDir()
	if err != nil {
		folder = tmp
	}
	folder = filepath.Join(folder, "corelight")
	kept := filepath.Join(folder, "modules-"+cmp.Or(os.Getenv("GOOS"), runtime.GOOS)+".zip") // the imports differ
	id := hex.EncodeToString(h.Sum(nil))
	if z, err := zip.OpenReader(kept); err == nil {
		defer z.Close()
		if z.Comment == id {
			return kept, nil
		}
	}
	fmt.Println("Collecting the modules; this takes a while, but only now...")
	dir := filepath.Join(tmp, "vendor")
	if _, err := run("mod", "vendor", "-o", dir); err != nil {
		return "", err
	}
	files := map[string]string{}
	err = filepath.WalkDir(dir, func(at string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name, err := filepath.Rel(tmp, at)
		files[filepath.ToSlash(name)] = at
		return err
	})
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(folder, "modules")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	z := newZip(f)
	if err := errors.Join(z.SetComment(id), write(z, files), z.Close(), f.Close()); err != nil {
		return "", err
	}
	return kept, move(f.Name(), kept)
}

// attach writes the source behind the program.
func attach(program string, own map[string]string, others string) error {
	more, err := zip.OpenReader(others)
	if err != nil {
		return err
	}
	defer more.Close()
	id, err := launcher.Hash(own, more.Comment)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(program, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	at, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	z := newZip(f)
	z.SetOffset(at)
	for _, file := range more.File {
		if err := z.Copy(file); err != nil {
			return err
		}
	}
	return errors.Join(z.SetComment(launcher.Comment+id), write(z, own), z.Close(), f.Close())
}

func newZip(w io.Writer) *zip.Writer {
	z := zip.NewWriter(w)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.DefaultCompression) })
	return z
}

func write(z *zip.Writer, files map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		b, err := os.ReadFile(files[name])
		if err != nil {
			return err
		}
		w, err := z.Create(name)
		if err == nil {
			_, err = w.Write(b)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// move also works between two disks.
func move(from, to string) error {
	if os.Remove(to); os.Rename(from, to) == nil {
		return os.Chmod(to, 0o755)
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o755)
}

func run(args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	cmd.Stderr = os.Stderr
	return cmd.Output()
}
