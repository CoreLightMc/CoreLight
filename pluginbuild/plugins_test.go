package pluginbuild

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"corelight/pluginhost"
	"corelight/server"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

type logText struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logText) Write(b []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(b) }
func (l *logText) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func eventually(t testing.TB, what string, f func() bool) {
	t.Helper()
	for begin := time.Now(); !f(); time.Sleep(10 * time.Millisecond) {
		if time.Since(begin) > 20*time.Second {
			t.Fatal("this didn't happen in time: " + what)
		}
	}
}

// client is a player that writes down what it's told, and answers forms with what is in answers.
type client struct {
	*server.SimulatedClient
	mu       sync.Mutex
	messages []string
	answers  []string
	seen     map[int64]bool // the runtime IDs of the players and NPCs that it was shown
}

func (c *client) said() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Join(c.messages, "\n")
}
func (c *client) forget() { c.mu.Lock(); defer c.mu.Unlock(); c.messages = nil }

func join(t testing.TB, s *server.Server, name string) (*client, *server.Player) {
	t.Helper()
	skin, err := server.NewSkin("test", 64, 64, make([]byte, 64*64*4), "", "")
	if err != nil {
		t.Fatal(err)
	}
	c := &client{seen: map[int64]bool{}}
	var id int64
	c.SimulatedClient = &server.SimulatedClient{Name: name, Skin: skin, Protocol: protocol.CURRENT_PROTOCOL, Ping: time.Millisecond}
	c.Receive = func(pk packet.Packet) {
		c.mu.Lock()
		defer c.mu.Unlock()
		switch pk := pk.(type) {
		case *packet.TextPacket:
			c.messages = append(c.messages, pk.Message)
		case *packet.ResourcePacksInfoPacket:
			c.Send(packet.ResourcePackClientResponsePacket_Create(types.ResourcePackClientResponseStatus_HAVE_ALL_PACKS, nil))
		case *packet.ResourcePackStackPacket:
			c.Send(packet.ResourcePackClientResponsePacket_Create(types.ResourcePackClientResponseStatus_COMPLETED, nil))
		case *packet.AddPlayerPacket:
			c.seen[pk.ActorRuntimeId] = true
		case *packet.StartGamePacket:
			id = pk.ActorRuntimeId
			c.Send(packet.RequestChunkRadiusPacket_Create(4, 4))
		case *packet.PlayStatusPacket:
			if pk.Status == packet.PlayStatusPacket_PLAYER_SPAWN {
				c.Send(packet.SetLocalPlayerAsInitializedPacket_Create(id))
			}
		case *packet.ModalFormRequestPacket:
			if len(c.answers) > 0 {
				c.Send(packet.ModalFormResponsePacket_Response(pk.FormId, c.answers[0]))
				c.answers = c.answers[1:]
			}
		}
	}
	if err := s.Simulate(c.SimulatedClient); err != nil {
		t.Fatal(err)
	}
	eventually(t, "joining", func() bool { return s.Player(name) != nil })
	return c, s.Player(name)
}

func copyTo(t *testing.T, from, to string, names ...string) {
	t.Helper()
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(from, n))
		if err == nil {
			err = writeFile(filepath.Join(to, filepath.Base(n)), b)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// noInternet makes every download fail that this program or a compiler tries, so that the test notices one.
func noInternet(t *testing.T) {
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		t.Setenv(k, "http://127.0.0.1:9")
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	t.Setenv("GOPROXY", "https://proxy.golang.org")
}

const probes = "../pluginhost/testdata"

// Everything that plugins can do is tried with a plugin in Go and one in Rust that do the same. Next to them are plugins with all
// sorts of mistakes, which must not disturb the others. The Rust plugin is built if Rust is installed. If not, the module in the
// repository is used, which was built with the first version of the SDK and so also shows that old plugins still work.
func TestPlugins(t *testing.T) {
	if alone(t) {
		return
	}
	noInternet(t)
	dir := t.TempDir()
	plugins := filepath.Join(dir, "plugins")
	copyTo(t, "../examples/ruby/images", filepath.Join(dir, "plugin_data", "probe-go"), "ruby.png")
	copyTo(t, "../examples/ruby/images", filepath.Join(dir, "plugin_data", "probe-rust"), "ruby.png")
	for _, p := range []string{"probe-go", "probe-rust"} {
		at := filepath.Join(dir, "plugin_data", p)
		os.Rename(filepath.Join(at, "ruby.png"), filepath.Join(at, "icon.png"))
	}
	copyTo(t, probes+"/probe-go", filepath.Join(plugins, "probe-go"), "plugin.yml", "main.go")
	languages := []string{"go", "rust"}
	if rustReady() {
		copyTo(t, probes+"/probe-rust", filepath.Join(plugins, "probe-rust"), "plugin.yml")
		copyTo(t, probes+"/probe-rust/src", filepath.Join(plugins, "probe-rust", "src"), "lib.rs")
	} else {
		t.Log("Rust isn't installed, so the module from the repository is used")
		copyTo(t, probes+"/probe-rust", plugins, "plugin.wasm") // it has its manifest inside
	}
	bad := map[string]string{
		"needy/plugin.yml":    "name: needy\nversion: 1.0.0\napi: \"1.0\"\nmain: ../x.wasm\n",
		"future/plugin.yml":   "name: future\nversion: 1.0.0\napi: \"1.99\"\n",
		"future/plugin.wasm":  "nothing",
		"broken/plugin.yml":   "name: broken\nversion: 1.0.0\napi: \"1.0\"\n",
		"broken/plugin.wasm":  "this isn't a module",
		"empty/plugin.yml":    "name: empty\nversion: 1.0.0\napi: \"1.0\"\n",
		"typo/plugin.yml":     "name: typo\nverison: 1.0.0\napi: \"1.0\"\n",
		"mistake/plugin.yml":  "name: mistake\nversion: 1.0.0\napi: \"1.0\"\nbuild: go\n",
		"mistake/main.go":     "package main\n\nfunc main() { this is not Go }\n",
		"nomanifest.wasm":     "\x00asm\x01\x00\x00\x00",
		"_off/plugin.yml":     "nothing",
		"native/native.go":    "package native\n",
		"readme.txt":          "hello",
		"lonely/plugin.yml":   "name: lonely\nversion: 1.0.0\napi: \"1.0\"\ndepends: [missing]\nbuild: go\n",
		"lonely/main.go":      "package main\n\nimport _ \"corelight/sdk/go\"\n\nfunc main() {}\n",
		"wantsnew/plugin.yml": "name: wantsnew\nversion: 1.0.0\napi: \"1.0\"\ndepends: {probe-go: \">=2.0\"}\nbuild: go\n",
		"wantsnew/main.go":    "package main\n\nimport _ \"corelight/sdk/go\"\n\nfunc main() {}\n",
		"failing/plugin.yml":  "name: failing\nversion: 1.0.0\napi: \"1.0\"\nbuild: go\n",
		"failing/main.go":     "package main\n\nimport corelight \"corelight/sdk/go\"\n\nfunc main() {}\n\nfunc init() {\n\tcorelight.Register(corelight.Plugin{Enable: func() error { return corelight.Server.SetOperator(\"\", true) }})\n\tcorelight.Register(corelight.Plugin{Enable: func() error { panic(\"at once\") }})\n}\n",
	}
	for name, text := range bad {
		if err := writeFile(filepath.Join(plugins, filepath.FromSlash(name)), []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(dir, "server.properties"), []byte("server-ip=127.0.0.1\nserver-port=0\nlevel-name=home\nlevel-type=flat\ngamemode=0\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "corelight.yml"), []byte("plugins:\n  call-ms: 200\n  restarts: 2\n"), 0o644)
	out := &logText{}
	log := slog.New(slog.NewTextHandler(out, nil))
	begin := time.Now()
	Prepare(context.Background(), dir, log)
	t.Logf("building took %v", time.Since(begin))
	begin = time.Now()
	pluginhost.Load(dir, log)
	t.Logf("loading took %v", time.Since(begin))
	s, err := server.Start(dir, log)
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	defer func() {
		if !stopped {
			s.Stop()
			<-s.Stopped()
		}
		if t.Failed() {
			t.Log(out.String())
		}
	}()
	for _, want := range []string{
		"plugins/needy can't be loaded", "main must be a .wasm file", "plugins/future can't be loaded", "plugins/broken can't be loaded", "plugins/empty can't be loaded",
		"plugins/typo can't be loaded", "verison", "the plugin mistake can't be built", "plugins/nomanifest.wasm can't be loaded",
		"missing, which isn't there", "probe-go >=2.0.0, but 1.2.0 is installed", "at once",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the log doesn't have %q", want)
		}
	}
	names := ""
	for _, p := range s.Plugins() {
		names += p.Name + " "
	}
	if names != "probe-go probe-rust " {
		t.Fatalf("these are on: %s", names)
	}

	type try struct {
		what   string
		answer string // to a form
		want   string
	}
	tries := []try{
		{"item", "", "minecraft:diamond_sword 1 Blade one+two 5 true 3 NAME 0\nDiamond Sword 1562 8 1\n0 20 36\nfalse true"},
		{"block", "", "minecraft:oak_log[pillar_axis=x] x minecraft:oak_log[pillar_axis=y] true false true\nminecraft:oak_log[pillar_axis=x] OWN:ore 3\ntrue true 1"},
		{"files", "", "false fine hello true a.txt\nonly files in the plugin's own folder can be used, with names such as data/kits.json\nfine false 0"},
		{"tasks", "", "ticked 3\nstill 3"},
		{"form", `[null,"Bob",true,7,1]`, "5 Bob true 7 1"},
		{"form", "null", "closed"},
		{"buttons", "1", "button 1"},
		{"buttons", "null", "button -1"},
		{"chest", "", "true 2 1\nchest closed\na chest menu can have 5, 9, 27 or 54 slots, not 28"},
		{"entities", "", "minecraft:item 2 false\nBob true 10 true\n7 false\nfalse true"},
		{"player", "", "11.5 4 1 200 1 true false\ntrue true false true"},
		{"events", "", "<NAME> OWN hey!"},
		{"call", "", "OWN says hi fine\nOTHER says again <nil> fine\nthe plugin other has no function \"nothing\""},
		{"fail", "", "§cA mistake."},
	}
	for _, language := range languages {
		t.Run("what they can do/"+language, func(t *testing.T) {
			own, name := "probe-"+language, "Tester"+language
			c, p := join(t, s, name)
			probe := func(what string) { p.Do(func() { s.Execute(p, own+" "+what) }) }
			for _, try := range tries {
				c.forget()
				if try.answer != "" {
					c.mu.Lock()
					c.answers = append(c.answers, try.answer)
					c.mu.Unlock()
				}
				want := strings.NewReplacer("NAME", name, "OWN", own, "OTHER", map[string]string{"go": "probe-rust", "rust": "probe-go"}[language]).Replace(try.want)
				probe(try.what)
				for begin := time.Now(); !strings.Contains(c.said(), want) && time.Since(begin) < 3*time.Second; {
					time.Sleep(5 * time.Millisecond)
				}
				if got := c.said(); !strings.HasSuffix(got, want) {
					t.Errorf("%s:\n%s\ninstead of:\n%s", try.what, got, want)
				}
			}
		})
	}
	for _, language := range languages {
		t.Run("mistakes/"+language, func(t *testing.T) {
			own, name := "probe-"+language, "Breaker"+language
			c, p := join(t, s, name)
			probe := func(what string) { p.Do(func() { s.Execute(p, own+" "+what) }) }

			// mistakes that only end what the plugin was doing
			quiet := func(what, inLog string) {
				t.Helper()
				c.forget()
				probe(what)
				eventually(t, what+" in the log", func() bool { return strings.Contains(out.String(), inLog) })
				probe("fail")
				eventually(t, "the plugin still working after "+what, func() bool { return strings.Contains(c.said(), "A mistake") })
				if strings.Contains(c.said(), "not ") {
					t.Errorf("%s was possible", what)
				}
			}
			quiet("far", "the world isn't loaded at 1048576 0 0")
			quiet("wrong", "an inventory is only good until the function that got it returns")
			if language == "go" {
				quiet("panic", "on purpose") // Rust ends the plugin
			}

			// mistakes that end the plugin, which starts again
			crash := func(what string, back bool) {
				t.Helper()
				c.forget()
				probe(what)
				eventually(t, "an answer", func() bool { return strings.Contains(c.said(), "The command has failed") })
				if !back {
					return
				}
				eventually(t, "the plugin being back after "+what, func() bool {
					c.forget()
					probe("runs")
					time.Sleep(50 * time.Millisecond)
					return strings.Contains(c.said(), "run 1") // its memory is new
				})
			}
			begin := time.Now()
			crash("loop", true)
			t.Logf("back after an endless loop within %v", time.Since(begin))
			crash("exit", true)
			crash("loop", false)
			time.Sleep(1500 * time.Millisecond)
			c.forget()
			probe("runs")
			time.Sleep(200 * time.Millisecond)
			if strings.Contains(c.said(), "run") {
				t.Error("a plugin that crashes again and again must stay off")
			}
			if !strings.Contains(out.String(), "the plugin stays off until the server is started again") {
				t.Error("nobody was told that it's off")
			}
			if p := s.Player(name); p == nil {
				t.Error("the player is gone")
			}
		})
	}
	s.Stop()
	<-s.Stopped()
	stopped = true
}
