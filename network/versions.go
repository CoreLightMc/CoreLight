package network

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	protocol "github.com/CoreLightMc/BedrockProtocol"
)

// versionNames says with which version of the game each protocol number began.
var versionNames = map[int64]string{
	589: "1.20.0", 594: "1.20.10", 618: "1.20.30", 622: "1.20.40", 630: "1.20.50", 649: "1.20.60", 662: "1.20.70", 671: "1.20.80",
	685: "1.21.0", 686: "1.21.2", 712: "1.21.20", 729: "1.21.30", 748: "1.21.40", 766: "1.21.50", 776: "1.21.60", 786: "1.21.70", 800: "1.21.80",
	818: "1.21.90", 819: "1.21.93", 827: "1.21.100", 844: "1.21.111", 859: "1.21.120", 860: "1.21.124", 898: "1.21.130",
	924: "1.26.0", 944: "1.26.10", 975: "1.26.20", 1001: "1.26.30", 2168: "1.26.40", 2169: "1.26.45", 2193: "1.26.50", 2225: "1.26.60", 2259: "1.26.70",
}

// VersionName is the first version of the game with a protocol number, such as 1.21.50 for 766.
func VersionName(proto int64) string {
	if s, ok := versionNames[proto]; ok {
		return s
	}
	return fmt.Sprint("protocol ", proto)
}

// Protocols are the versions that may join, sorted. Without any, all that the software knows may.
type Protocols []int64

// ParseProtocols reads "all", a number, a range such as 766-975 or 766- (766 and everything newer), or several with commas.
func ParseProtocols(s string) (Protocols, error) {
	if s = strings.TrimSpace(s); s == "" || strings.EqualFold(s, "all") {
		return nil, nil
	}
	known := slices.Sorted(slices.Values(protocol.ACCEPTED_PROTOCOL))
	var out Protocols
	for part := range strings.SplitSeq(s, ",") {
		first, last, isRange := strings.Cut(strings.TrimSpace(part), "-")
		lo, err := strconv.ParseInt(strings.TrimSpace(first), 10, 64)
		hi := lo
		if last = strings.TrimSpace(last); err == nil && isRange {
			if hi = known[len(known)-1]; last != "" {
				hi, err = strconv.ParseInt(last, 10, 64)
			}
		}
		if err != nil || lo > hi {
			return nil, fmt.Errorf("%q must be all, a protocol number, or a range such as 766-975", strings.TrimSpace(part))
		}
		n := len(out)
		for _, v := range known {
			if v >= lo && v <= hi {
				out = append(out, v)
			}
		}
		if len(out) == n {
			return nil, fmt.Errorf("no supported version has %q; the numbers are %s", strings.TrimSpace(part), strings.Trim(fmt.Sprint(known), "[]"))
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// Allow tells whether a version may join.
func (p Protocols) Allow(proto int64) bool { return len(p) == 0 || slices.Contains(p, proto) }

// Newest is the newest version that may join, which the server list shows.
func (p Protocols) Newest() (proto int64, name string) {
	if len(p) == 0 || p[len(p)-1] == protocol.CURRENT_PROTOCOL {
		return protocol.CURRENT_PROTOCOL, protocol.MINECRAFT_VERSION_NETWORK
	}
	return p[len(p)-1], VersionName(p[len(p)-1])
}

// Supported expands an unrestricted selection into the actual supported range.
func (p Protocols) Supported() string {
	if len(p) == 0 {
		p = slices.Sorted(slices.Values(protocol.ACCEPTED_PROTOCOL))
	}
	return p.String()
}

// String names the versions for people, such as "1.21.50 to 1.26.20".
func (p Protocols) String() string {
	if len(p) == 0 {
		return "all"
	}
	known := slices.Sorted(slices.Values(protocol.ACCEPTED_PROTOCOL))
	var out []string
	for i := 0; i < len(p); {
		at, j := slices.Index(known, p[i]), i
		for j+1 < len(p) && at+j+1-i < len(known) && known[at+j+1-i] == p[j+1] {
			j++
		}
		s := VersionName(p[i])
		if j > i {
			s += " to " + VersionName(p[j])
		}
		out = append(out, s)
		i = j + 1
	}
	return strings.Join(out, ", ")
}
