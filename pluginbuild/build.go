// Package pluginbuild makes plugins: it sets up new projects, turns their code into WebAssembly modules, and checks modules. All it
// needs is a compiler for the language. It never needs the internet, because the program carries the SDKs with it.
package pluginbuild

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"corelight/launcher"
	"corelight/pluginapi"
	"corelight/pluginhost"
	"corelight/wasm"
)

// Options are about how a plugin is built.
type Options struct {
	// Offline forbids the compiler to download anything. It's always set when the server starts.
	Offline bool
	// Server is the server's folder, where the compilers may be as well.
	Server string
}

// Build turns the code in a folder into its module. It returns the path of that.
func Build(ctx context.Context, dir string, o Options) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	manifest, m, err := readManifest(dir)
	if err != nil {
		return "", err
	}
	if m.Build == "" {
		return "", fmt.Errorf("%s doesn't say how to build it; add build: go or build: rust", pluginapi.ManifestFile)
	}
	sum, err := sourceSum(dir, m)
	if err != nil {
		return "", err
	}
	project := dir
	if _, err := os.Stat(filepath.Join(dir, projectFile[m.Build])); errors.Is(err, os.ErrNotExist) {
		// Only the plugin's own code is there. The rest is the same for all, so it's made here, outside of the folder.
		if project, err = os.MkdirTemp("", "corelight-plugin"); err != nil {
			return "", err
		}
		defer os.RemoveAll(project)
		if err := copyFolder(dir, project, m); err != nil {
			return "", err
		}
		if err := addProject(project, m.Name, m.Build); err != nil {
			return "", err
		}
	}
	var code []byte
	if m.Build == "go" {
		code, err = buildGo(ctx, project, o)
	} else {
		code, err = buildRust(ctx, project, filepath.Join(dir, "target"), o)
	}
	if err != nil {
		return "", err
	}
	if code, err = wasm.WithCustomSection(code, pluginapi.ManifestSection, manifest); err != nil {
		return "", err
	}
	if code, err = wasm.WithCustomSection(code, pluginapi.SourceSection, []byte(sum)); err != nil {
		return "", err
	}
	if err := Check(code); err != nil {
		return "", err
	}
	out := filepath.Join(dir, m.Main)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(out+".tmp", code, 0o644); err != nil {
		return "", err
	}
	return out, os.Rename(out+".tmp", out)
}

func readManifest(dir string) ([]byte, *pluginapi.Manifest, error) {
	b, err := os.ReadFile(filepath.Join(dir, pluginapi.ManifestFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, fmt.Errorf("there is no %s in %s", pluginapi.ManifestFile, dir)
	} else if err != nil {
		return nil, nil, err
	}
	m, err := pluginapi.ParseManifest(b)
	return b, m, err
}

// Check tells what the server would say to a module, without running it.
func Check(code []byte) error {
	b := wasm.CustomSection(code, pluginapi.ManifestSection)
	if b == nil {
		return errors.New("there is no manifest in the module")
	}
	m, err := pluginapi.ParseManifest(b)
	if err != nil {
		return err
	}
	if err := pluginapi.Compatible(m.API, pluginhost.APIVersion); err != nil {
		return err
	}
	used, err := wasm.Imports(code)
	if err != nil {
		return err
	}
	api, err := pluginapi.V1()
	if err != nil {
		return err
	}
	says, _ := pluginapi.ParseVersion(m.API)
	have := pluginhost.Functions()
	for _, name := range used {
		if have[name] == nil {
			return fmt.Errorf("the module needs the function %s, which this version of the server doesn't have", name)
		}
		for _, f := range api.Functions() {
			if f.Import() == name && f.Since != "" {
				if since, _ := pluginapi.ParseVersion(f.Since); says.Compare(since) < 0 {
					return fmt.Errorf("the plugin uses %s, which came with version %s of the API, but its manifest says api: %q", name, f.Since, m.API)
				}
			}
		}
	}
	m2, err := wasm.Compile(m.Name, code, have, wasm.Limits{Memory: 4096, Call: time.Second, Start: time.Second}, nil, slog.New(slog.DiscardHandler))
	if err != nil {
		return err
	}
	m2.Close()
	return nil
}

func buildGo(ctx context.Context, dir string, o Options) ([]byte, error) {
	tool, err := launcher.FindGo(cmp.Or(o.Server, dir))
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "corelight-plugin")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "out.wasm")
	env := []string{"GOOS=wasip1", "GOARCH=wasm", "GOWORK=off", "GO111MODULE=on", "GOFLAGS=-buildvcs=false", "GOTOOLCHAIN=local"}
	if o.Offline {
		env = append(env, "GOPROXY=off")
	}
	if err := run(ctx, dir, tool, env, "build", "-buildmode=c-shared", "-trimpath", "-ldflags=-w", "-o", out, "."); err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}

func buildRust(ctx context.Context, dir, target string, o Options) ([]byte, error) {
	tool, err := findCargo(cmp.Or(o.Server, dir))
	if err != nil {
		return nil, err
	}
	made := filepath.Join(target, rustTarget, "release")
	old, _ := filepath.Glob(filepath.Join(made, "*.wasm"))
	for _, f := range old {
		os.Remove(f) // so that it's clear which one is new
	}
	args := []string{"build", "--release", "--target", rustTarget}
	if o.Offline {
		args = append(args, "--offline")
	}
	env := []string{"CARGO_TARGET_DIR=" + target, "PATH=" + filepath.Dir(tool) + string(os.PathListSeparator) + os.Getenv("PATH")}
	if err := run(ctx, dir, tool, env, args...); err != nil {
		if strings.Contains(err.Error(), "can't find crate for `core`") || strings.Contains(err.Error(), "can't find crate for `std`") {
			return nil, fmt.Errorf("Rust can't make WebAssembly yet; run \"rustup target add %s\" once:\n%w", rustTarget, err)
		}
		return nil, err
	}
	files, _ := filepath.Glob(filepath.Join(made, "*.wasm"))
	if len(files) != 1 {
		return nil, fmt.Errorf("cargo made %d modules instead of one; does Cargo.toml have crate-type = [\"cdylib\"]?", len(files))
	}
	return os.ReadFile(files[0])
}

const rustTarget = "wasm32-unknown-unknown"

func findCargo(server string) (string, error) {
	name := "cargo"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	places := []string{os.Getenv("CARGO"), filepath.Join(server, "rust", "bin", name)}
	if p, err := exec.LookPath("cargo"); err == nil {
		places = append(places, p)
	}
	if home, err := os.UserHomeDir(); err == nil {
		places = append(places, filepath.Join(home, ".cargo", "bin", name))
	}
	for _, p := range places {
		if st, err := os.Stat(p); p != "" && err == nil && st.Mode().IsRegular() {
			return filepath.Abs(p)
		}
	}
	return "", errors.New("Rust isn't installed; see rustup.rs")
}

// run calls a compiler. The computer may have a server to care for, so it doesn't get all CPUs.
func run(ctx context.Context, dir, tool string, env []string, args ...string) error {
	cpus := fmt.Sprint(min(4, runtime.GOMAXPROCS(0)))
	c := exec.CommandContext(ctx, tool, args...)
	c.Dir, c.Env = dir, append(append(os.Environ(), "GOMAXPROCS="+cpus, "CARGO_BUILD_JOBS="+cpus, "CARGO_TERM_COLOR=never"), env...)
	c.WaitDelay = 5 * time.Second
	out, err := c.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return fmt.Errorf("%w\n%s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// sourceSum is the same as long as nothing that the module is made of changes.
func sourceSum(dir string, m *pluginapi.Manifest) (string, error) {
	files, err := sources(dir, m)
	if err != nil {
		return "", err
	}
	return launcher.Hash(files, m.Build)
}

// copyFolder copies a plugin's code.
func copyFolder(dir, to string, m *pluginapi.Manifest) error {
	files, err := sources(dir, m)
	for rel, at := range files {
		if err != nil {
			break
		}
		var b []byte
		if b, err = os.ReadFile(at); err == nil {
			err = writeFile(filepath.Join(to, filepath.FromSlash(rel)), b)
		}
	}
	return err
}

func writeFile(at string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		return err
	}
	return os.WriteFile(at, b, 0o644)
}

// sources finds what a module is made of: the paths by their names in the folder.
func sources(dir string, m *pluginapi.Manifest) (map[string]string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(at string, d fs.DirEntry, err error) error {
		if err != nil || at == dir {
			return err
		}
		if n := d.Name(); strings.HasPrefix(n, ".") || d.IsDir() && n == "target" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dir, at)
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == path.Clean(filepath.ToSlash(m.Main)) || strings.HasSuffix(rel, "_test.go") || rel == "Cargo.lock" || strings.HasSuffix(rel, ".tmp") {
			return nil
		}
		files[rel] = at
		return nil
	})
	return files, err
}

// buildTime is how long one plugin may take when the server starts.
const buildTime = 5 * time.Minute

// Prepare builds the plugins in a server's folder whose code has changed since the last time. If that isn't possible, the old module
// stays, and the log says so.
func Prepare(ctx context.Context, server string, log *slog.Logger) {
	dirs, err := os.ReadDir(filepath.Join(server, "plugins"))
	if err != nil {
		return
	}
	places := make(chan struct{}, 2) // compilers use several CPUs themselves
	var wait sync.WaitGroup
	defer wait.Wait()
	for _, d := range dirs {
		dir := filepath.Join(server, "plugins", d.Name())
		if strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") || !pluginapi.IsFolder(dir) {
			continue
		}
		_, m, err := readManifest(dir)
		if err != nil || m.Build == "" {
			continue // pluginhost says what's wrong
		}
		old, err := os.ReadFile(filepath.Join(dir, m.Main))
		have := err == nil
		if have {
			made := wasm.CustomSection(old, pluginapi.SourceSection)
			sum, err := sourceSum(dir, m)
			if err != nil {
				log.Error("the code of a plugin can't be read", "plugin", m.Name, "err", err)
				continue
			}
			if made == nil || string(made) == sum { // without the sum it was made by hand, and is what the author wants
				continue
			}
		}
		wait.Go(func() {
			places <- struct{}{}
			defer func() { <-places }()
			rebuild(ctx, server, dir, m, have, log)
		})
	}
}

func rebuild(ctx context.Context, server, dir string, m *pluginapi.Manifest, have bool, log *slog.Logger) {
	log.Info("Building "+m.Name+" "+m.Version, "category", "PLUGIN")
	begin := time.Now()
	limited, cancel := context.WithTimeout(ctx, buildTime)
	_, err := Build(limited, dir, Options{Offline: true, Server: server})
	cancel()
	switch {
	case err == nil:
		log.Info(fmt.Sprintf("Built %s in %.0f seconds", m.Name, time.Since(begin).Seconds()), "category", "PLUGIN")
	case have:
		log.Error("the plugin "+m.Name+" has changed, but it can't be built, so the old one is used:\n"+err.Error(), "plugin", m.Name)
	default:
		log.Error("the plugin "+m.Name+" can't be built:\n"+err.Error(), "plugin", m.Name)
	}
}
