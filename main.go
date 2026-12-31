// The server: go run . [folder]
package main

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"corelight/launcher"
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
	s, err := server.Start(dir, log)
	if err != nil {
		log.Error("the server couldn't start", "err", err)
		closeLog()
		os.Exit(1)
	}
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
	go func() {
		<-sig
		s.Stop()
	}()
	<-s.Stopped()
	closeLog()
}
