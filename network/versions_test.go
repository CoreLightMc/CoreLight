package network

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	protocol "github.com/CoreLightMc/BedrockProtocol"
)

func TestProtocols(t *testing.T) {
	guide, err := os.ReadFile("../docs/02-settings.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range protocol.ACCEPTED_PROTOCOL {
		if _, ok := versionNames[v]; !ok {
			t.Errorf("protocol %d has no name; add it to versions.go and to docs/02-settings.md", v)
		}
		if !strings.Contains(string(guide), fmt.Sprintf("| %d | %s |", v, versionNames[v])) {
			t.Errorf("protocol %d isn't in docs/02-settings.md", v)
		}
	}
	if len(versionNames) != len(protocol.ACCEPTED_PROTOCOL) {
		t.Error("versions.go has names for versions that don't exist")
	}
	for in, want := range map[string]string{"all": "all", "": "all", " ALL ": "all", "766": "1.21.50", "766-776": "1.21.50 to 1.21.60", "700-780": "1.21.20 to 1.21.60",
		"2225-": "1.26.60 to 1.26.70", "766, 975": "1.21.50, 1.26.20", "975,766-776,776": "1.21.50 to 1.21.60, 1.26.20", "1-99999": "1.20.0 to 1.26.70"} {
		p, err := ParseProtocols(in)
		if err != nil || p.String() != want {
			t.Errorf("%q: %v, %v, not %s", in, p, err, want)
		}
		if !slices.IsSorted(p) {
			t.Errorf("%q isn't sorted", in)
		}
	}
	for _, in := range []string{"767", "1-5", "975-766", "new", "766-new", "-766", "1.21.50", "766,"} {
		if p, err := ParseProtocols(in); err == nil {
			t.Errorf("%q is taken as %v", in, p)
		}
	}
	p, _ := ParseProtocols("766-776")
	if !p.Allow(766) || p.Allow(800) || !Protocols(nil).Allow(800) {
		t.Error("the wrong ones are allowed")
	}
	if n, name := p.Newest(); n != 776 || name != "1.21.60" {
		t.Error(n, name)
	}
	if n, name := Protocols(nil).Newest(); n != protocol.CURRENT_PROTOCOL || name != protocol.MINECRAFT_VERSION_NETWORK {
		t.Error(n, name)
	}
}
