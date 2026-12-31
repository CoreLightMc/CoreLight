package pluginbuild

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"corelight/pluginhost"
	"corelight/server"

	"github.com/sandertv/go-raknet"
)

// A computer that is cut off from the internet but still has its local network can start the server with all kinds of plugins.
// CORELIGHT_OFFLINE is the computer's address in that network; .github/workflows/test.yml shows how to make one.
func TestOffline(t *testing.T) {
	ip := os.Getenv("CORELIGHT_OFFLINE")
	if ip == "" {
		t.Skip("CORELIGHT_OFFLINE isn't set")
	}
	if alone(t) {
		return
	}
	client := http.Client{Timeout: 5 * time.Second}
	if r, err := client.Get("https://proxy.golang.org"); err == nil {
		r.Body.Close()
		t.Fatal("the internet can be reached, so this wouldn't show anything")
	}
	if c, err := net.DialTimeout("tcp", "1.1.1.1:443", 5*time.Second); err == nil {
		c.Close()
		t.Fatal("the internet can be reached, so this wouldn't show anything")
	}

	dir := t.TempDir()
	from, plugins := "../examples/plugins", filepath.Join(dir, "plugins")
	copyTo(t, from+"/kits", filepath.Join(plugins, "kits"), "plugin.yml", "main.go") // Go source
	want := []string{"kits", "probe-rust"}
	if rustReady() {
		want = append(want, "gems")
		copyTo(t, from+"/gems", filepath.Join(plugins, "gems"), "plugin.yml")
		copyTo(t, from+"/gems/src", filepath.Join(plugins, "gems", "src"), "lib.rs", "gem.png", "ore.png")
	}
	copyTo(t, probes+"/probe-rust", plugins, "plugin.wasm") // a finished module
	copyTo(t, "../examples/ruby/images", filepath.Join(dir, "plugin_data", "probe-rust"), "ruby.png")
	os.Rename(filepath.Join(dir, "plugin_data", "probe-rust", "ruby.png"), filepath.Join(dir, "plugin_data", "probe-rust", "icon.png"))
	// Xbox can't be reached either. The check of logins stays on.
	os.WriteFile(filepath.Join(dir, "server.properties"), []byte("server-ip="+ip+"\nserver-port=19170\nlevel-name=home\nlevel-type=flat\nxbox-auth=on\n"), 0o644)

	out := &logText{}
	log := slog.New(slog.NewTextHandler(out, nil))
	begin := time.Now()
	Prepare(context.Background(), dir, log)
	pluginhost.Load(dir, log)
	s, err := server.Start(dir, log)
	if err != nil {
		t.Fatal(err, out.String())
	}
	t.Logf("started within %v", time.Since(begin))
	defer func() {
		s.Stop()
		<-s.Stopped()
		if strings.Contains(out.String(), "level=ERROR") || t.Failed() {
			t.Error(out.String())
		}
	}()
	names := map[string]bool{}
	for _, p := range s.Plugins() {
		names[p.Name] = true
	}
	for _, n := range want {
		if !names[n] {
			t.Errorf("%s isn't there", n)
		}
	}
	if !s.Conf.XboxAuth {
		t.Error("the check of logins is off")
	}
	if b, err := raknet.Ping(ip + ":19170"); err != nil || !strings.HasPrefix(string(b), "MCPE;") {
		t.Errorf("the server can't be found in the local network: %q, %v", b, err)
	}
	c, _ := join(t, s, "Local")
	eventually(t, "being greeted", func() bool { return strings.Contains(c.said(), "Local") })
}
