package main

import (
	"context"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"corelight/crash"
)

// TestMain lets the test's own program be a server that dies, and the one that waits for its end.
func TestMain(m *testing.M) {
	if dir := os.Getenv(crash.Variable); dir != "" {
		tellDeath(dir)
		return
	}
	if how := os.Getenv("CORELIGHT_TEST_DEATH"); how != "" {
		die(how, os.Getenv("CORELIGHT_TEST_DIR"))
		return
	}
	os.Exit(m.Run())
}

func die(how, dir string) {
	out, _, err := openLog(dir)
	if err != nil {
		panic(err)
	}
	if d := crash.Last(dir); d != nil {
		d.Log(slog.New(out), true)
	}
	w, err := crash.Start(dir, "1.2.3")
	if err != nil {
		panic(err)
	}
	w.Note(func(n *crash.Notes) { n.Doing, n.Players = "running", 7 })
	slog.New(out).Info("the last words")
	switch how {
	case "stop":
		w.End()
	case "panic":
		go func() { panic("something is wrong") }()
		select {}
	case "memory":
		useUpMemory()
	case "overflow":
		var f func(int) int
		f = func(n int) int { return f(n+1) + 1 }
		f(0)
	case "map":
		m := map[int]int{}
		for range 8 {
			go func() {
				for i := 0; ; i++ {
					m[i%100] = i
				}
			}()
		}
		select {}
	case "exit":
		os.Exit(1)
	case "wait":
		os.Stdout.WriteString("ready\n")
		time.Sleep(time.Minute)
	case "stuck":
		// A fatal runtime error was written but the process did not exit.
		c, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			panic(err)
		}
		defer c.Close()
		if err := os.WriteFile(filepath.Join(dir, "addr"), []byte(c.LocalAddr().String()), 0o600); err != nil {
			panic(err)
		}
		f, err := os.OpenFile(filepath.Join(dir, "cache", "crash.txt"), os.O_WRONLY, 0)
		if err != nil {
			panic(err)
		}
		defer f.Close()
		if _, err := f.WriteString("runtime: failed to create new OS thread\nfatal error: newosproc\n"); err != nil {
			panic(err)
		}
		time.Sleep(time.Minute)
	}
}

func TestStuckCrashReleasesPort(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0])
	cmd.Env = deathOf(t, "stuck", dir).Env
	cmd.WaitDelay = 3 * time.Second
	out, err := cmd.CombinedOutput()
	if err == nil || ctx.Err() != nil || !strings.Contains(string(out), "pids.max") {
		t.Fatalf("expected the monitor to end the stuck process and explain the thread limit: %v, %s", err, out)
	}
	addr, err := os.ReadFile(filepath.Join(dir, "addr"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.ListenPacket("udp4", string(addr))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

func deathOf(t *testing.T, how, dir string) *exec.Cmd {
	c := exec.Command(os.Args[0])
	c.Env = append(os.Environ(), "CORELIGHT_TEST_DEATH="+how, "CORELIGHT_TEST_DIR="+dir)
	return c
}

func TestDeath(t *testing.T) {
	for _, c := range []struct {
		how  string
		want []string
	}{
		{"stop", nil},
		{"panic", []string{"something is wrong", "Where: corelight.die.func", "7 players", "if it happens again"}},
		{"memory", []string{"NO MEMORY LEFT", "give the server more memory"}},
		{"overflow", []string{"stack overflow"}},
		{"map", []string{"changed the same data at the same time"}},
		{"exit", []string{"os.Exit", "7 players"}},
		{"wait", []string{"from outside", "the kill button"}},
	} {
		t.Run(c.how, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			cmd := deathOf(t, c.how, dir)
			if c.how == "wait" {
				out, _ := cmd.StdoutPipe()
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				out.Read(make([]byte, 5))
				cmd.Process.Kill()
				cmd.Wait()
			} else {
				cmd.Run()
			}
			// The one who waited writes it when the server is gone already.
			var text string
			for begin := time.Now(); time.Since(begin) < 10*time.Second; time.Sleep(50 * time.Millisecond) {
				b, _ := os.ReadFile(filepath.Join(dir, "errors.log"))
				if text = string(b); c.want == nil && time.Since(begin) > time.Second || strings.Contains(text, "Everything that is known") {
					break
				}
			}
			if c.want == nil && text != "" {
				t.Fatal("it was stopped as it should, but:", text)
			}
			for _, w := range c.want {
				if !strings.Contains(text, w) {
					t.Errorf("%q isn't in %s", w, text)
				}
			}
			files, _ := filepath.Glob(filepath.Join(dir, "crashes", "crash-*.txt"))
			if len(files) != min(1, len(c.want)) {
				t.Fatal(files)
			}
			for _, f := range files {
				if b, _ := os.ReadFile(f); !strings.Contains(string(b), "the last words") || !strings.Contains(string(b), "v1.2.3") {
					t.Error(string(b))
				}
			}
			deathOf(t, "stop", dir).Run() // the next start has nothing to add
			if b, _ := os.ReadFile(filepath.Join(dir, "errors.log")); string(b) != text && c.want != nil {
				t.Error("it's told twice:", string(b))
			}
		})
	}
}

// Nobody is left who could tell it, so the next start does.
func TestDeathOfBoth(t *testing.T) {
	dir := t.TempDir()
	w := `{"pid":1,"version":"1.2.3","started":"2027-01-01T10:00:00Z","at":"2027-01-01T11:00:00Z","doing":"running","players":3}`
	if err := os.Mkdir(filepath.Join(dir, "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cache", "running.json"), []byte(w), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := deathOf(t, "stop", dir).Run(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "errors.log"))
	if s := string(b); !strings.Contains(s, "The last time CoreLight ended without being stopped") || !strings.Contains(s, "1h0m0s after the start") {
		t.Fatal(s)
	}
}

// Two servers in one folder would destroy each other's worlds.
func TestOneServerInAFolder(t *testing.T) {
	dir := t.TempDir()
	a, err := crash.Start(dir, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	defer a.End()
	if b, err := crash.Start(dir, "1.2.3"); err == nil {
		b.End()
		t.Fatal("a second server could start")
	}
}
