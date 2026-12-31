package pluginapi

import (
	"strings"
	"testing"
)

func TestDefinition(t *testing.T) {
	a, err := V1()
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Functions()) < 200 || len(a.Events) < 70 || a.Version == "" {
		t.Fatalf("version %q with %d functions and %d events", a.Version, len(a.Functions()), len(a.Events))
	}
	t.Logf("version %s: %d functions, %d events, %d records, %d enums", a.Version, len(a.Functions()), len(a.Events), len(a.Records), len(a.Enums))
	for _, f := range a.Functions() {
		if f.Native == "" {
			t.Errorf("%s does nothing", f.Import())
		}
	}
	// Fields with a function in between, optional ones, lists and what a function may return.
	for _, f := range a.Functions() {
		if f.Import() == "server_add_command" {
			run := f.Params[1].Type
			if !run.Func || run.Once || run.Returns != "error" || len(run.Params) != 2 || !run.Params[1].Type.List {
				t.Errorf("the command's function was read as %+v", run)
			}
		}
	}
}

func TestMistakes(t *testing.T) {
	for text, want := range map[string]string{
		"record A\n  x foo":                       "unknown type",
		"class A\nfn a(b int\n":                   "isn't a function",
		"class A\nany fn a() int = 1\nfn a() = 2": "two functions",
		"fn a() int":                              "needs a class",
		"  x int":                                 "belongs to nothing",
		"record A\n  x int\n  x int":              "is taken",
	} {
		if _, err := Parse(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}
