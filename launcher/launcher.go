// Package launcher lets people put plugins into the folder plugins of their server. Plugins are Go code, so they have to be built
// into the server. The program carries its own source for that (see tools/bundle): when it starts and finds plugins that it doesn't
// know yet, it builds a server with them, keeps it in the folder cache, and starts that one. Go must be installed.
package launcher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"corelight/internal/advice"
)

// CheckVariable makes a server with plugins only say which one it is. That shows whether its plugins can be loaded at all.
const CheckVariable = "CORELIGHT_CHECK"

type launcher struct {
	ctx    context.Context
	log    *slog.Logger
	dir    string // plugins
	cache  string
	source *source
	goTool string
}

// Prepare returns the program with the plugins of a server's folder, or "" if there are none or none that work. It builds the program
// if that hasn't been done yet. What is wrong with plugins is written to the log.
func Prepare(ctx context.Context, server string, log *slog.Logger) string {
	server, err := filepath.Abs(server)
	if err != nil {
		log.Error("the plugins can't be read", "err", err)
		return ""
	}
	l := &launcher{ctx: ctx, log: log, dir: filepath.Join(server, "plugins"), cache: filepath.Join(server, "cache", "plugins")}
	if err := os.MkdirAll(l.dir, 0o755); err != nil {
		log.Error("the folder for plugins can't be made", "err", err)
		return ""
	}
	if exists(filepath.Join(server, "tools", "bundle", "main.go")) { // it runs in the project itself, whose plugins are in it already
		return ""
	}
	plugins, notes, err := scan(l.dir)
	for _, n := range notes {
		log.Warn(n)
	}
	if err != nil {
		log.Error("the plugins can't be read", "err", err)
		return ""
	}
	if len(plugins) == 0 {
		return ""
	}
	if l.source, err = openSource(); err != nil {
		log.Error("the plugins in the folder plugins are left out, because this program has no source to build them with. "+
			"Use one that was built with tools/bundle", "err", err)
		return ""
	}
	defer l.source.Close()
	return l.program(plugins)
}

func (l *launcher) program(plugins []plugin) string {
	hash, err := l.hash(plugins)
	if err != nil {
		l.log.Error("the plugins can't be read", "err", err)
		return ""
	}
	if p := l.path(hash); exists(p) {
		l.keep(hash)
		return p
	}
	if l.goTool, err = FindGo(filepath.Dir(l.dir)); err != nil {
		l.log.Error("the plugins have changed, but they can't be built", "err", err)
		return l.last()
	}
	names := make([]string, len(plugins))
	for i, p := range plugins {
		names[i] = p.name
	}
	l.log.Info("Building "+strings.Join(names, ", ")+"; this can take some minutes", "category", "PLUGIN")
	begin := time.Now()
	p, message := l.build(plugins, hash)
	if p != "" {
		l.log.Info(fmt.Sprintf("Built in %.0f seconds", time.Since(begin).Seconds()), "category", "PLUGIN")
		l.keep(hash)
		return p
	}
	if l.ctx.Err() != nil {
		return ""
	}
	// Which of them is it?
	var good []plugin
	for _, p := range plugins {
		if out, err := l.run("build", "./plugins/local/"+p.name); err != nil {
			l.log.Error("the plugin " + p.name + " can't be built:\n" + readable(out))
		} else {
			good = append(good, p)
		}
	}
	if len(good) == len(plugins) { // each one can be built, but not the server with them
		l.log.Error("the server can't be built with the plugins:\n" + readable(message))
		good = nil
	}
	if p := l.last(); p != "" {
		return p
	}
	if len(good) == 0 {
		l.log.Error("the server starts without the plugins of the folder plugins")
		return ""
	}
	l.log.Error("the server starts without the broken plugins")
	if hash, err = l.hash(good); err == nil {
		if p := l.path(hash); exists(p) {
			return p
		}
		p, message = l.build(good, hash)
	}
	if p == "" {
		l.log.Error("the other plugins can't be built either:\n" + readable(message))
	}
	return p
}

// build makes the program and tries whether it can be started.
func (l *launcher) build(plugins []plugin, hash string) (program, message string) {
	if err := l.source.prepare(l.tree(), plugins); err != nil {
		return "", err.Error()
	}
	program = l.path(hash)
	tmp := filepath.Join(filepath.Dir(program), "new"+filepath.Ext(program))
	if err := os.MkdirAll(filepath.Dir(program), 0o755); err != nil {
		return "", err.Error()
	}
	defer os.Remove(tmp)
	if out, err := l.run("build", "-trimpath", "-ldflags=-s -w -X main.built="+hash, "-o", tmp, "."); err != nil {
		return "", out
	}
	ctx, cancel := context.WithTimeout(l.ctx, 30*time.Second)
	defer cancel()
	check := exec.CommandContext(ctx, tmp)
	check.Env = append(os.Environ(), CheckVariable+"=1")
	check.Dir = filepath.Dir(l.dir)
	if out, err := check.CombinedOutput(); err != nil || !strings.Contains(string(out), hash) {
		return "", fmt.Sprintf("the server with the plugins can't be started: %v\n%s", err, out)
	}
	if err := os.Rename(tmp, program); err != nil {
		return "", err.Error()
	}
	return program, ""
}

// run calls Go in the folder with the source. The computer may have other servers to care for, so it doesn't get all CPUs.
func (l *launcher) run(args ...string) (string, error) {
	cmd := exec.CommandContext(l.ctx, l.goTool, args...)
	cmd.Dir = l.tree()
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=vendor -buildvcs=false", "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local", "GO111MODULE=on", "CGO_ENABLED=0",
		"GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH, fmt.Sprint("GOMAXPROCS=", min(4, runtime.GOMAXPROCS(0))))
	if _, err := os.UserCacheDir(); err != nil && os.Getenv("GOCACHE") == "" {
		cmd.Env = append(cmd.Env, "GOCACHE="+filepath.Join(l.cache, "go-build"), "GOPATH="+filepath.Join(l.cache, "go"))
	}
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		out = []byte(err.Error())
	}
	return string(out), err
}

// ---- what is kept in the cache

func (l *launcher) tree() string { return filepath.Join(l.cache, "source-"+l.source.id[:16]) }

func (l *launcher) path(hash string) string {
	name := "corelight"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(l.cache, "server-"+hash, name)
}

func (l *launcher) lastFile() string { return filepath.Join(l.cache, "last.txt") }

// keep remembers the program for the case that the plugins are broken one day, and deletes older ones.
func (l *launcher) keep(hash string) {
	now := l.source.id + " " + hash
	if b, _ := os.ReadFile(l.lastFile()); string(b) != now {
		if err := os.WriteFile(l.lastFile(), []byte(now), 0o644); err != nil {
			l.log.Warn("the plugins' program can't be remembered", "err", err)
		}
	}
	old, _ := os.ReadDir(l.cache)
	for _, d := range old {
		if made.MatchString(d.Name()) && d.Name() != "server-"+hash && d.Name() != filepath.Base(l.tree()) {
			os.RemoveAll(filepath.Join(l.cache, d.Name())) // Windows doesn't delete one that is running; then it's done next time
		}
	}
}

var made = regexp.MustCompile(`^(server|source)-[0-9a-f]{16}$`)

// last returns the program with the plugins as they were when everything was right, if it belongs to this version of CoreLight.
func (l *launcher) last() string {
	b, _ := os.ReadFile(l.lastFile())
	id, hash, _ := strings.Cut(string(b), " ")
	if id != l.source.id || !made.MatchString("server-"+hash) || !exists(l.path(hash)) {
		return ""
	}
	l.log.Warn("the server starts with the plugins as they were the last time that all of them could be built")
	return l.path(hash)
}

func (l *launcher) hash(plugins []plugin) (string, error) {
	files := map[string]string{}
	for _, p := range plugins {
		for name, at := range p.files {
			files[p.name+"/"+name] = at
		}
	}
	h, err := Hash(files, l.source.id)
	if err != nil {
		return "", err
	}
	return h[:16], nil
}

func exists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// readable names the files where people have them, and leaves out what the plugin's author can't do anything about.
func readable(out string) string {
	hint := advice.For(errors.New(out)) // such as a full disk, which isn't the plugin's fault
	if hint != "" {
		hint = "\nWhat to do: " + hint
	}
	lines := slices.DeleteFunc(strings.Split(strings.TrimSpace(out), "\n"), func(l string) bool { return strings.HasPrefix(l, "# ") })
	return inTree.ReplaceAllStringFunc(strings.Join(lines, "\n"), func(at string) string {
		at = strings.TrimPrefix(strings.ReplaceAll(at, `\`, "/"), "./")
		return "plugins/" + strings.TrimPrefix(at, "plugins/local/")
	}) + hint
}

var inTree = regexp.MustCompile(`(\.[\\/])?plugins[\\/]local[\\/][^\s:]*`)

// FindGo looks where Go usually is, for a server in a folder. In a panel the server's own folder is often the only place that one can put it.
func FindGo(server string) (string, error) {
	name := "go"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	places := []string{filepath.Join(server, "go", "bin", name)}
	if p, err := exec.LookPath("go"); err == nil {
		places = append(places, p)
	}
	if home, err := os.UserHomeDir(); err == nil {
		sdks, _ := filepath.Glob(filepath.Join(home, "sdk", "go*", "bin", name)) // where golang.org/dl puts it
		slices.Reverse(sdks)
		places = append(places, sdks...)
		places = append(places, filepath.Join(home, "go", "bin", name))
	}
	places = append(places, "/usr/local/go/bin/go", `C:\Program Files\Go\bin\go.exe`)
	for _, p := range places {
		if exists(p) {
			return filepath.Abs(p)
		}
	}
	return "", fmt.Errorf("Go isn't installed. Get it from go.dev/dl, or unpack it so that %s exists", places[0])
}
