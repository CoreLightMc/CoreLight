package pluginapi

import (
	"strings"
	"testing"
)

func TestManifest(t *testing.T) {
	m, err := ParseManifest([]byte("name: Shop\nversion: 1.2.0\napi: \"1.0\"\ndepends: {Money: '>=1.1, <3'}\noptional: [Maps]\npermissions:\n  shop.use: {default: everyone}\nbuild: go\n"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Main != ModuleFile || !m.Depends["Money"].Allows("2.9.1") || m.Depends["Money"].Allows("3.0") || !m.Optional["Maps"].Allows("0.1") {
		t.Errorf("%+v", m)
	}
	for text, want := range map[string]string{
		"name: a b\nversion: '1'\napi: '1.0'":                                    "the name",
		"name: nul\nversion: '1'\napi: '1.0'":                                    "the name",
		"name: ../x\nversion: '1'\napi: '1.0'":                                   "the name",
		"name: a\nversion: new\napi: '1.0'":                                      "version:",
		"name: a\nversion: '1'":                                                  "api:",
		"name: a\nversion: '1'\napi: '1.0'\nmain: ../b.wasm":                     "main",
		"name: a\nversion: '1'\napi: '1.0'\nbuild: php":                          "build",
		"name: a\nversion: '1'\napi: '1.0'\ndepend: [b]":                         "depend",
		"name: a\nversion: '1'\napi: '1.0'\ndepends: {b: 'new'}":                 "version",
		"name: a\nversion: '1'\napi: '1.0'\ndepends: [A]":                        "itself",
		"name: a\nversion: '1'\napi: '1.0'\npermissions: {x: {default: friend}}": "default",
	} {
		if _, err := ParseManifest([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestVersions(t *testing.T) {
	for _, x := range []struct {
		constraint, version string
		want                bool
	}{
		{"^1.2", "1.2", true}, {"^1.2", "1.9.9", true}, {"^1.2", "2.0", false}, {"^1.2", "1.1", false}, {"^0.3", "0.4", false},
		{"*", "0.0.1", true}, {"1.2", "1.2.0", true}, {"1.2", "1.2.1", false}, {">1.2", "1.2.1", true}, {"<=2", "2.0.0-beta", true},
	} {
		c, err := ParseConstraint(x.constraint)
		if err != nil || c.Allows(x.version) != x.want {
			t.Errorf("%s with %s: %v, %v", x.version, x.constraint, !x.want, err)
		}
	}
	for _, x := range []struct {
		plugin, server string
		ok             bool
	}{{"1.0", "1.0", true}, {"1.0", "1.7", true}, {"1.8", "1.7", false}, {"2.0", "1.7", false}, {"1.7", "2.0", false}} {
		if err := Compatible(x.plugin, x.server); (err == nil) != x.ok {
			t.Errorf("a plugin for %s on %s: %v", x.plugin, x.server, err)
		}
	}
}
