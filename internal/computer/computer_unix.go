//go:build !windows

package computer

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// Hold keeps a file for this program until it's closed or the program ends, however that happens. Others can read it meanwhile.
func Hold(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return ErrHeld
	}
	return err
}

// FreeDisk is how many bytes can still be written to the disk that a folder is on, or -1 if nobody knows.
func FreeDisk(dir string) int64 {
	var s unix.Statfs_t
	if unix.Statfs(dir, &s) != nil {
		return -1
	}
	return int64(s.Bavail) * int64(s.Bsize)
}
