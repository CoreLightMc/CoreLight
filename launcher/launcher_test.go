package launcher

import (
	"archive/zip"
	"bytes"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A small server that has what the launcher needs: it says who it is, and which plugins it has.
var small = map[string]string{
	"go.mod":             "module corelight\n\ngo 1.26\n",
	"vendor/modules.txt": "",
	"main.go": `package main

import (
	"fmt"
	"os"
	"slices"

	"corelight/api"
	_ "corelight/plugins"
)

var built string

func main() {
	if os.Getenv("CORELIGHT_CHECK") != "" {
		fmt.Println(built)
		return
	}
	slices.Sort(api.Names)
	fmt.Print(api.Names)
}
`,
	"api/api.go":                     "package api\n\nvar Names []string\n",
	"plugins/plugins.go":             "package plugins\n",
	"plugins/local/inside/inside.go": plug("inside"),
}

func plug(name string) string {
	return "package " + name + "\n\nimport \"corelight/api\"\n\nfunc init() { api.Names = append(api.Names, \"" + name + "\") }\n"
}

type fixture struct {
	t        *testing.T
	dir      string
	log      bytes.Buffer
	launcher *launcher
}

func newFixture(t *testing.T) *fixture {
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("Go isn't installed")
	}
	f := &fixture{t: t, dir: t.TempDir()}
	program := filepath.Join(t.TempDir(), "program")
	out, err := os.Create(program)
	if err != nil {
		t.Fatal(err)
	}
	head, _ := io.WriteString(out, "the program itself")
	z := zip.NewWriter(out)
	z.SetOffset(int64(head))
	for name, text := range small {
		w, _ := z.Create(name)
		io.WriteString(w, text)
	}
	z.SetComment(Comment + strings.Repeat("ab", 32))
	z.Close()
	out.Close()
	s, err := readSource(program)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.launcher = &launcher{ctx: t.Context(), log: slog.New(slog.NewTextHandler(&f.log, nil)), dir: filepath.Join(f.dir, "plugins"), cache: filepath.Join(f.dir, "cache", "plugins"), source: s}
	// The folder's own Go comes first, so the test decides whether there is one.
	t.Setenv("PATH", filepath.Dir(goTool)+string(os.PathListSeparator)+os.Getenv("PATH"))
	return f
}

func (f *fixture) put(name, text string) {
	f.t.Helper()
	if err := write(filepath.Join(f.launcher.dir, filepath.FromSlash(name)), strings.NewReader(text)); err != nil {
		f.t.Fatal(err)
	}
}

// start expects a server with these plugins, and something in the log.
func (f *fixture) start(want string, logged ...string) {
	f.t.Helper()
	f.log.Reset()
	plugins, _, err := scan(f.launcher.dir)
	if err != nil {
		f.t.Fatal(err)
	}
	program, got := f.launcher.program(plugins), ""
	if program != "" {
		out, err := exec.Command(program).CombinedOutput()
		if err != nil {
			f.t.Fatal(err)
		}
		got = string(out)
	}
	if got != want {
		f.t.Errorf("the plugins are %s instead of %s\n%s", got, want, &f.log)
	}
	for _, l := range logged {
		if !strings.Contains(f.log.String(), l) {
			f.t.Errorf("%q isn't in the log:\n%s", l, &f.log)
		}
	}
	if len(logged) == 0 && f.log.Len() > 0 {
		f.t.Errorf("unexpected in the log:\n%s", &f.log)
	}
}

func TestPlugins(t *testing.T) {
	f := newFixture(t)
	f.put("a/a.go", plug("a"))
	f.start("[a inside]", "Building a;", "Built in")
	f.start("[a inside]") // nothing has changed, so nothing is built

	// A plugin that can use another one and has files of its own.
	f.put("b/b.go", strings.Replace(plug("b"), "import ", "import _ \"embed\"\nimport _ \"corelight/plugins/local/a\"\nimport ", 1)+"\n//go:embed text/hello.txt\nvar hello string\n")
	f.put("b/text/hello.txt", "hello")
	f.start("[a b inside]", "Building a, b;")

	// Broken: everything stays as it was, and the log says where the mistake is.
	f.put("b/b.go", "package b\n\nfunc {\n")
	f.put("c/c.go", plug("c"))
	f.start("[a b inside]", "the plugin b can't be built", "plugins/b/b.go:3", "the last time")

	// Nothing good is known: the others still work.
	os.Remove(f.launcher.lastFile())
	f.start("[a c inside]", "without the broken plugins")

	// One that crashes at once can only be found by starting it.
	f.put("b/b.go", "package b\n\nfunc init() { panic(\"no way\") }\n")
	f.start("", "no way", "without the plugins of the folder")

	f.put("b/b.go", plug("b"))
	f.start("[a b c inside]", "Built in")
	if err := os.RemoveAll(filepath.Join(f.launcher.dir, "b")); err != nil {
		t.Fatal(err)
	}
	f.start("[a c inside]", "Built in")
	old, _ := filepath.Glob(filepath.Join(f.launcher.cache, "server-*"))
	if len(old) != 1 {
		t.Errorf("old programs stay: %v", old)
	}
}

// The other program gets the input and the arguments, and its exit code is the one that counts.
func TestExec(t *testing.T) {
	switch os.Getenv("LAUNCHER_TEST") {
	case "first":
		os.Setenv("LAUNCHER_TEST", "second")
		program, _ := os.Executable()
		code, err := Exec(program)
		if err != nil {
			t.Fatal(err)
		}
		os.Exit(code)
	case "second":
		b, _ := io.ReadAll(os.Stdin)
		os.Stdout.WriteString("got " + string(b) + " " + os.Args[len(os.Args)-1])
		os.Exit(7)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestExec$", "-test.v", "last")
	cmd.Env = append(os.Environ(), "LAUNCHER_TEST=first")
	cmd.Stdin = strings.NewReader("input")
	out, err := cmd.Output()
	if cmd.ProcessState.ExitCode() != 7 || !strings.Contains(string(out), "got input last") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestScan(t *testing.T) {
	f := &fixture{t: t, launcher: &launcher{dir: t.TempDir()}}
	f.put("good/good.go", "package good")
	f.put("good/good_test.go", "package good")
	f.put("good/sub/more.go", "package sub")
	f.put("good/.git/config", "")
	f.put("php/plugin.yml", "")
	f.put("php/src/Main.php", "")
	f.put("twice/twice/twice.go", "package twice")
	f.put("two words/a.go", "package a")
	f.put("alone.go", "package alone")
	f.put("old.phar", "")
	f.put("_off/off.go", "package off")
	f.put("notes.txt", "")
	plugins, notes, err := scan(f.launcher.dir)
	if err != nil || len(plugins) != 1 || plugins[0].name != "good" || len(plugins[0].files) != 2 {
		t.Errorf("%v %v", plugins, err)
	}
	all := strings.Join(notes, "\n")
	for _, want := range []string{"plugins/php is left out: PHP", "plugins/twice is left out: there is no Go file", "plugins/two words is left out: the folder's name", "plugins/alone/alone.go", "plugins/old.phar is left out: PHP"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q is missing in\n%s", want, all)
		}
	}
	if len(notes) != 5 {
		t.Errorf("%d notes:\n%s", len(notes), all)
	}
}

// A program without a source at its end, such as one made with go build, says so instead of ignoring the plugins.
func TestWithoutSource(t *testing.T) {
	dir := t.TempDir()
	var log bytes.Buffer
	if p := Prepare(t.Context(), dir, slog.New(slog.NewTextHandler(&log, nil))); p != "" || log.Len() > 0 || !isDir(filepath.Join(dir, "plugins")) {
		t.Errorf("%q %s", p, &log)
	}
	if err := write(filepath.Join(dir, "plugins", "a", "a.go"), strings.NewReader("package a")); err != nil {
		t.Fatal(err)
	}
	if p := Prepare(t.Context(), dir, slog.New(slog.NewTextHandler(&log, nil))); p != "" || !strings.Contains(log.String(), "no source") {
		t.Errorf("%q %s", p, &log)
	}
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// A build that fails because of the computer says what to do, and one that fails because of the plugin doesn't.
func TestReadable(t *testing.T) {
	for out, hint := range map[string]bool{"signal: killed": true, "go: creating work dir: mkdir /tmp/x: no space left on device": true,
		"# corelight/plugins/local/a\nplugins/local/a/a.go:3:5: undefined: b": false} {
		if text := readable(out); strings.Contains(text, "What to do: ") != hint || strings.Contains(text, "local/") {
			t.Errorf("%q became %q", out, text)
		}
	}
}
