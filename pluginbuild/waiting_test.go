package pluginbuild

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"corelight/pluginhost"
	"corelight/server"
)

const slowPlugin = `package main

import (
	"time"

	corelight "corelight/sdk/go"
)

func main() {}

func init() { corelight.Register(corelight.Plugin{Enable: enable}) }

func enable() error {
	corelight.Server.AddCommand(corelight.Command{Name: "slow"}, func(corelight.Sender, []string) error {
		for end := time.Now().Add(150 * time.Millisecond); time.Now().Before(end); {
		}
		return nil
	})
	corelight.Server.AddCommand(corelight.Command{Name: "quick"}, func(corelight.Sender, []string) error { return nil })
	return nil
}
`

// A world that has to wait because another one is in the same plugin must show up in the timings, and not as time of the plugin.
func TestWaiting(t *testing.T) {
	if alone(t) {
		return
	}
	noInternet(t)
	dir := t.TempDir()
	writeFile(filepath.Join(dir, "plugins", "slow", "plugin.yml"), []byte("name: slow\nversion: 1.0.0\napi: \"1.0\"\nbuild: go\n"))
	writeFile(filepath.Join(dir, "plugins", "slow", "main.go"), []byte(slowPlugin))
	os.WriteFile(filepath.Join(dir, "server.properties"), []byte("server-ip=127.0.0.1\nserver-port=0\nlevel-name=home\nlevel-type=flat\n"), 0o644)
	out := &logText{}
	log := slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: slog.LevelWarn}))
	Prepare(context.Background(), dir, log)
	pluginhost.Load(dir, log)
	s, err := server.Start(dir, log)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		s.Stop()
		<-s.Stopped()
	}()
	var w *server.World
	s.Wait(func() { w, err = s.CreateWorld("arena", "flat", "", 1) })
	if err != nil {
		t.Fatal(err)
	}
	_, here := join(t, s, "Here")
	_, there := join(t, s, "There")
	there.Do(func() { there.Teleport(w.SpawnLocation()) })
	eventually(t, "going to the arena", func() bool { return there.World() == w })

	s.Wait(func() { s.Execute(s.Console(), "timings 60") })
	for range 4 {
		in, done := make(chan struct{}), make(chan struct{})
		here.Do(func() { close(in); s.Execute(here, "slow") })
		<-in
		time.Sleep(30 * time.Millisecond)
		there.Do(func() { s.Execute(there, "quick"); close(done) })
		<-done
	}
	s.Wait(func() { s.Execute(s.Console(), "timings stop") })
	var text string
	eventually(t, "writing the timings", func() bool {
		files, _ := filepath.Glob(filepath.Join(dir, "timings", "*.txt"))
		if len(files) == 0 {
			return false
		}
		b, _ := os.ReadFile(files[0])
		text = string(b)
		return text != ""
	})
	for _, want := range []string{
		`(?s)World arena: [^:]*?[1-9]\d\.\d+   waiting: for plugin slow\n`,
		`Waiting for plugins that another world was using.*\n.*Plugin\n +[1-9]\d+\.\d+ .* slow \(the longest: World arena waited for World home\)\n`,
	} {
		if !regexp.MustCompile(want).MatchString(text) {
			t.Errorf("%s is missing", want)
		}
	}
	// The plugin needed the time in the other world, and nearly nothing in this one.
	m := regexp.MustCompile(`(?s)World arena: .*?([\d.]+)   plugin slow: command /quick\n`).FindStringSubmatch(text)
	if m == nil {
		t.Error("the quick command is missing")
	} else if longest, _ := strconv.ParseFloat(m[1], 64); longest > 50 {
		t.Errorf("waiting counts as the plugin's time: %v ms", longest)
	}
	if t.Failed() {
		t.Log(text, out.String())
	}
}
