// The server: go run . [folder]
package main

import (
	"bufio"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	_ "corelight/plugins"
	"corelight/server"
)

func main() {
	dir := "."
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	out, closeLog, err := openLog(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "The log can't be written:", err)
		os.Exit(1)
	}
	log := slog.New(out)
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
