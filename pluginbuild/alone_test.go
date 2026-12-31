package pluginbuild

import (
	"os"
	"os/exec"
	"testing"
)

// alone runs the test in a process of its own and tells whether the caller is the one outside, which has nothing left to do.
// A process can only start one server with plugins, because items and blocks are registered once.
func alone(t *testing.T) bool {
	const key = "CORELIGHT_TEST_ALONE"
	if os.Getenv(key) == t.Name() {
		return false
	}
	t.Parallel()
	c := exec.Command(os.Args[0], "-test.v", "-test.run", "^"+t.Name()+"$")
	c.Env = append(os.Environ(), key+"="+t.Name())
	out, err := c.CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	} else if testing.Verbose() {
		t.Logf("%s", out)
	}
	return true
}
