package pluginbuild

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The Rust code in the guides compiles. docs/docs_test.go does the same for Go.
func TestRustSnippets(t *testing.T) {
	if !rustReady() {
		t.Skip("Rust isn't installed")
	}
	files, _ := filepath.Glob("../docs/api/*.md")
	var code strings.Builder
	n := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile("(?s)```rust\r?\n(.*?)```").FindAllStringSubmatch(string(b), -1) {
			n++
			uses := ""
			for _, u := range []string{"corelight::*", "std::cell::Cell", "std::rc::Rc"} {
				if !strings.Contains(m[1], "use "+u+";") {
					uses += "use " + u + ";\n"
				}
			}
			fmt.Fprintf(&code, "// %s\n#[allow(dead_code, unused_imports)]\npub mod snippet%d {\n%s%s}\n", filepath.Base(f), n, uses, m[1])
		}
	}
	if n < 5 {
		t.Fatalf("only %d snippets were found", n)
	}
	dir := t.TempDir()
	writeFile(filepath.Join(dir, "plugin.yml"), []byte("name: snippets\nversion: 1.0.0\napi: \"1.0\"\nbuild: rust\n"))
	writeFile(filepath.Join(dir, "src", "lib.rs"), []byte(code.String()))
	if _, err := Build(context.Background(), dir, Options{Offline: true}); err != nil {
		t.Error(err)
	}
}
