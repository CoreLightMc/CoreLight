//go:build !windows

package advice

import (
	"errors"

	"golang.org/x/sys/unix"
)

// system looks at the number that the system gave the error, as its text depends on the language.
func system(err error) kind {
	var n unix.Errno
	if !errors.As(err, &n) {
		return other
	}
	switch n {
	case unix.ENOSPC, unix.EDQUOT:
		return diskFull
	case unix.EADDRINUSE:
		return portUsed
	case unix.ENOMEM:
		return noMemory
	case unix.EMFILE, unix.ENFILE:
		return manyFiles
	case unix.EROFS:
		return readOnly
	case unix.EIO:
		return damaged
	case unix.EBUSY, unix.ETXTBSY:
		return inUse
	case unix.ECONNREFUSED:
		return refused
	}
	return other
}
