//go:build !windows

package launcher

import (
	"os"
	"syscall"
)

// Exec turns this process into the program, so that a panel doesn't notice. It only returns if that fails.
func Exec(program string) (int, error) {
	return 1, syscall.Exec(program, os.Args, os.Environ())
}
