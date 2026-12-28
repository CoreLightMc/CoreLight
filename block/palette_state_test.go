package block

import "testing"

// What State says must be exactly what the palette file of the version has at that number.
func TestPaletteState(t *testing.T) {
	for _, proto := range []int32{589, 748, 2259} {
		suffix := ""
		for _, v := range dataVersions {
			if proto >= v.protocol {
				suffix = v.suffix
				break
			}
		}
		p, list := ForProtocol(proto), readPalette(suffix)
		wrong := 0
		for id := range blocks().states {
			if s, ok := p.State(ID(id)); ok && !s.same(list[p.Network(ID(id))]) {
				if wrong++; wrong < 5 {
					t.Errorf("%d: %v instead of %v", proto, s, list[p.Network(ID(id))])
				}
			}
		}
		t.Log(proto, "calls", len(p.changed), "of", len(list), "states something else")
	}
}
