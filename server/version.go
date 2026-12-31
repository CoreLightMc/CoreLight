package server

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"

	"corelight/network"
	protocol "github.com/CoreLightMc/BedrockProtocol"
)

func (s *Server) versionLines() string {
	all := network.Protocols(slices.Sorted(slices.Values(protocol.ACCEPTED_PROTOCOL)))
	allowed := "All supported versions"
	if a := s.Conf.Protocols; len(a) > 0 && !slices.Equal(a, all) {
		allowed = a.String()
		if len(a) <= 3 {
			allowed += fmt.Sprintf(" (protocols %s)", strings.Trim(fmt.Sprint([]int64(a)), "[]"))
		}
	}
	lines := []string{
		Name + ": v" + Version,
		fmt.Sprintf("Bedrock supported: %s (%d protocols, %d to %d)", all.String(), len(all), all[0], all[len(all)-1]),
		"Bedrock allowed: " + allowed,
		fmt.Sprintf("Runtime: %s on %s/%s", runtime.Version(), runtime.GOOS, runtime.GOARCH),
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		var revision string
		modified := false
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = setting.Value
			case "vcs.modified":
				modified = setting.Value == "true"
			}
		}
		if len(revision) >= 12 && !modified {
			lines = append(lines, "Commit: "+revision[:12])
		}
	}
	return strings.Join(lines, "\n")
}
