package pluginbuild

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"corelight/pluginhost"
	"corelight/server"
)

const speedPlugin = `package main

import (
	"strconv"

	corelight "corelight/sdk/go"
)

func main() {}

func init() { corelight.Register(corelight.Plugin{Enable: enable}) }

func enable() error {
	corelight.Server.Provide("echo", func(from string, data []byte) []byte { return data })
	corelight.Server.AddCommand(corelight.Command{Name: "speed"}, func(s corelight.Sender, args []string) error {
		n, _ := strconv.Atoi(args[1])
		p, hi := s.Player, []byte("hi")
		w, at := p.World(), corelight.BlockPos{X: 1, Y: 70, Z: 1}
		stone, _ := corelight.Server.Block("stone")
		air, _ := corelight.Server.Block("air")
		for i := range n {
			switch args[0] {
			case "small":
				p.PingMs()
			case "text":
				p.Name()
			case "read":
				w.Block(at)
			case "write":
				if i%2 == 0 {
					w.SetBlock(at, stone)
				} else {
					w.SetBlock(at, air)
				}
			case "item":
				p.HeldItem()
			case "twice":
				if _, err := corelight.Server.Call("speed", "echo", hi); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return nil
}
`

// What calls between a plugin and the server cost, in a running server: go test ./pluginbuild -run - -bench Plugin
func BenchmarkPlugin(b *testing.B) {
	dir := b.TempDir()
	writeFile(filepath.Join(dir, "plugins", "speed", "plugin.yml"), []byte("name: speed\nversion: 1.0.0\napi: \"1.0\"\nbuild: go\n"))
	writeFile(filepath.Join(dir, "plugins", "speed", "main.go"), []byte(speedPlugin))
	os.WriteFile(filepath.Join(dir, "server.properties"), []byte("server-ip=127.0.0.1\nserver-port=0\nlevel-name=home\nlevel-type=flat\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "corelight.yml"), []byte("plugins:\n  call-ms: 60000\n"), 0o644)
	out := &logText{}
	log := slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: slog.LevelWarn}))
	Prepare(context.Background(), dir, log)
	pluginhost.Load(dir, log)
	s, err := server.Start(dir, log)
	if err != nil {
		b.Fatal(err)
	}
	defer func() {
		s.Stop()
		<-s.Stopped()
		if out.String() != "" {
			b.Error(out.String())
		}
	}()
	if len(s.Plugins()) != 1 {
		b.Fatal("the plugin isn't there: ", out.String())
	}
	c, p := join(b, s, "Speedy")
	for _, what := range []string{"small", "text", "read", "write", "item", "twice"} {
		b.Run(what, func(b *testing.B) {
			done := make(chan struct{})
			p.Do(func() {
				defer close(done)
				b.ResetTimer()
				s.Execute(p, "speed "+what+" "+strconv.Itoa(b.N))
				b.StopTimer()
			})
			<-done
			if strings.Contains(c.said(), "failed") {
				b.Fatal(c.said())
			}
		})
	}
}
