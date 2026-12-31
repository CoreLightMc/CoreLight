// Package docs checks that the code in the guides compiles.
package docs

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Snippets that aren't whole files can use these variables.
const around = `
func _(ctx *server.Context, s *server.Server, p, o *server.Player, w *world_, pos server.Vec3, at world.BlockPos, loc server.Location, args []string) error {
	%s
	return nil
}
type world_ = server.World
`

// The pages about the plugin API use the SDK instead.
const aroundAPI = `
func _(p, player corelight.Player, w corelight.World, sender corelight.Sender) error {
	%s
	return nil
}
var coins map[string]int
`

var (
	snippet = regexp.MustCompile("(?s)```go\r?\n(.*?)```")
	uses    = map[string]string{"server": "corelight/server", "item": "corelight/item", "block": "corelight/block", "effect": "corelight/effect", "world": "corelight/world",
		"redis": "corelight/redis", "nbt": "corelight/nbt", "protocol": "corelight/protocol", "fmt": "fmt", "errors": "errors", "strings": "strings", "strconv": "strconv", "sync": "sync",
		"time": "time", "sql": "database/sql", "embed": "embed", "http": "net/http", "io": "io", "filepath": "path/filepath", "testing": "testing", "color": "image/color", "rand": "math/rand/v2", "corelight": "corelight/sdk/go"}
	topLevel = regexp.MustCompile(`(?m)^(func|type|const|//go:embed|import) `)
)

func TestSnippets(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob("*.md")
	api, _ := filepath.Glob("api/*.md")
	files = append(append(files, api...), filepath.Join(root, "AI.md"), filepath.Join(root, "README.md"))
	tmp, overlay := t.TempDir(), map[string]string{}
	var packages []string
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, m := range snippet.FindAllStringSubmatch(string(text), -1) {
			frame := around
			if filepath.Base(filepath.Dir(f)) == "api" {
				frame = aroundAPI
			}
			name := fmt.Sprintf("d%s_%d", strings.ToLower(strings.TrimSuffix(filepath.Base(f), ".md")), i+1)
			name = strings.ReplaceAll(name, "-", "_")
			real := filepath.Join(tmp, name+".go")
			if err := os.WriteFile(real, []byte(whole(name, m[1], frame)), 0o600); err != nil {
				t.Fatal(err)
			}
			overlay[filepath.Join(root, "docs", "zz_"+name, "a.go")] = real
			packages = append(packages, "./docs/zz_"+name)
		}
	}
	if len(packages) < 30 {
		t.Fatalf("only %d snippets were found", len(packages))
	}
	// go:embed can't see files that aren't there.
	b, _ := json.Marshal(map[string]any{"Replace": overlay})
	list := filepath.Join(tmp, "overlay.json")
	if err := os.WriteFile(list, b, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", append([]string{"build", "-overlay", list}, packages...)...)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// Every event is in the list, and links lead somewhere.
func TestNothingMissing(t *testing.T) {
	events, _ := filepath.Glob("../server/*.go")
	var all []string
	for _, f := range events {
		b, _ := os.ReadFile(f)
		for _, m := range regexp.MustCompile(`(?m)^(?:type |\t)([A-Z]\w+Event) +struct`).FindAllStringSubmatch(string(b), -1) {
			all = append(all, m[1])
		}
	}
	if len(all) < 50 {
		t.Fatalf("only %d events were found", len(all))
	}
	for _, f := range []string{"05-events.md", "../AI.md"} {
		b, _ := os.ReadFile(f)
		for _, e := range all {
			if !strings.Contains(string(b), "`"+e+"`") {
				t.Errorf("%s doesn't mention %s", f, e)
			}
		}
	}
	files, _ := filepath.Glob("*.md")
	changelogs, _ := filepath.Glob("../changelog/*.md")
	api, _ := filepath.Glob("api/*.md")
	files = append(append(files, changelogs...), api...)
	for _, f := range append(files, "../AGENTS.md", "../AI.md", "../README.md", "../NOTICE.md") {
		b, _ := os.ReadFile(f)
		for _, m := range regexp.MustCompile(`\]\(([^)#:" ]+)\)`).FindAllStringSubmatch(string(b), -1) {
			if _, err := os.Stat(filepath.Join(filepath.Dir(f), m[1])); err != nil {
				t.Errorf("%s: %s doesn't exist", f, m[1])
			}
		}
	}
}

// whole makes a file of a snippet.
func whole(name, code, around string) string {
	code = regexp.MustCompile(`(?m)^//go:embed .*$`).ReplaceAllString(code, "")
	if strings.HasPrefix(strings.TrimSpace(code), "package ") {
		return code
	}
	if !topLevel.MatchString(code) && !strings.HasPrefix(strings.TrimSpace(code), "var ") {
		code = fmt.Sprintf(around, code)
	}
	bare := regexp.MustCompile(`//[^\n]*`).ReplaceAllString(code, "")
	head := "package " + name + "\nimport (\n"
	for n, path := range uses {
		if regexp.MustCompile(`(^|[^\w."])` + n + `\.\w`).MatchString(bare) {
			head += fmt.Sprintf("%q\n", path)
		}
	}
	if !strings.Contains(head, `"corelight/server"`) && strings.Contains(code, "server.") {
		head += "\"corelight/server\"\n"
	}
	return head + ")\n" + code
}
