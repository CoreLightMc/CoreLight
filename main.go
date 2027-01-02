// The server: go run . [folder]
// The tools for plugins: go run . plugin
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"corelight/cpus"
	"corelight/crash"
	"corelight/internal/computer"
	"corelight/launcher"
	"corelight/pluginbuild"
	"corelight/pluginhost"
	_ "corelight/plugins"
	"corelight/server"
)

// built is set by the launcher in a program that already has the plugins of the server's folder.
var built string

func main() {
	if built != "" && os.Getenv(launcher.CheckVariable) != "" {
		fmt.Println(built)
		return
	}
	if dir := os.Getenv(crash.Variable); dir != "" {
		tellDeath(dir)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "plugin" {
		os.Exit(pluginbuild.Command(os.Args[2:]))
	}
	dir := "."
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	out, closeLog, err := openLog(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[%s] [ERROR] Cannot open server.log: %v\n", time.Now().Format(time.TimeOnly), err)
		os.Exit(1)
	}
	log := slog.New(out)
	if d := crash.Last(dir); d != nil {
		d.Log(log, true)
	}
	// Plugin preparation starts workers before server.Start reads corelight.yml.
	cpus.Use(0)
	checkStart := func() {
		if err := cpus.CheckStart(); err != nil {
			log.Error("the server couldn't start", "err", err)
			closeLog()
			os.Exit(1)
		}
	}
	checkStart()
	if built == "" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		program := launcher.Prepare(ctx, dir, log)
		cancelled := ctx.Err() != nil
		stop()
		if cancelled {
			closeLog()
			return
		}
		if program != "" {
			closeLog() // everything must be written before the other program takes over
			code, err := launcher.Exec(program)
			if err == nil {
				os.Exit(code)
			}
			why := err
			if out, closeLog, err = openLog(dir); err != nil {
				fmt.Fprintf(os.Stderr, "[%s] [ERROR] Cannot open server.log: %v\n", time.Now().Format(time.TimeOnly), err)
				os.Exit(1)
			}
			log = slog.New(out)
			log.Error("the server with the plugins can't be started, so it starts without them", "program", program, "err", why)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	pluginbuild.Prepare(ctx, dir, log)
	cancelled := ctx.Err() != nil
	stop()
	if cancelled {
		closeLog()
		return
	}
	checkStart()
	watch, err := crash.Start(dir, server.Version)
	if errors.Is(err, computer.ErrHeld) {
		log.Error("the server couldn't start, because another CoreLight is already running in this folder. Stop that one first")
		closeLog()
		os.Exit(1)
	} else if err != nil {
		log.Warn("if the server ends without being stopped, the log may not say why", "err", err)
	}
	pluginhost.Load(dir, log)
	s, err := server.Start(dir, log)
	if err != nil {
		log.Error("the server couldn't start", "err", err)
		watch.End()
		closeLog()
		os.Exit(1)
	}
	go follow(s, watch)
	if s.Conf.Debug {
		out.level.Set(slog.LevelDebug)
	}
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			if line := strings.TrimPrefix(strings.TrimSpace(sc.Text()), "/"); line != "" {
				s.Do(func() { s.Execute(s.Console(), line) })
			}
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	if !signal.Ignored(syscall.SIGHUP) { // the terminal was closed; with nohup that doesn't matter
		signal.Notify(sig, syscall.SIGHUP)
	}
	go func() {
		name := map[os.Signal]string{os.Interrupt: "Ctrl+C or the panel", syscall.SIGTERM: "the system or the panel", syscall.SIGHUP: "the terminal, which was closed"}[<-sig]
		s.StopBecause("asked for by " + name)
	}()
	<-s.Stopped()
	watch.End()
	closeLog()
}

// tellDeath is what the program does that waits for the end of the server.
func tellDeath(dir string) {
	d := crash.Wait(dir)
	if d == nil {
		return
	}
	if out, closeLog, err := openLog(dir); err == nil {
		d.Log(slog.New(out), false)
		closeLog()
	} else {
		d.Log(slog.New(slog.NewTextHandler(os.Stderr, nil)), false)
	}
}

// follow notes how the server is doing, for the case that it ends without being stopped.
func follow(s *server.Server, w *crash.Watch) {
	t := time.NewTicker(crash.Every)
	defer t.Stop()
	for {
		var names []string
		for _, p := range s.Plugins() {
			names = append(names, p.Name+" "+p.Version)
		}
		tps, _ := s.TPS()
		used, limit := s.Memory()
		w.Note(func(n *crash.Notes) {
			n.Doing = "running"
			if s.Stopping() {
				n.Doing = "stopping"
			}
			n.Players, n.Worlds, n.Plugins, n.TPS = len(s.Players()), len(s.Worlds()), strings.Join(names, ", "), tps
			n.Used, n.Limit, n.Held = used, limit, crash.Held()
		})
		select {
		case <-s.Stopped():
			return
		case <-t.C:
		}
	}
}
