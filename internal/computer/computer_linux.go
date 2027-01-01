package computer

import (
	"os"
	"strings"
)

// Boot names the time since the computer was started. It's another one after every start, and "" if nobody knows.
func Boot() string {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(b))
}
