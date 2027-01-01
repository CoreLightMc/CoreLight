package advice

import (
	"errors"

	"golang.org/x/sys/windows"
)

// system looks at the number that the system gave the error, as its text depends on the language.
func system(err error) kind {
	var n windows.Errno
	if !errors.As(err, &n) {
		return other
	}
	switch n {
	case windows.ERROR_DISK_FULL, windows.ERROR_HANDLE_DISK_FULL, windows.ERROR_DISK_QUOTA_EXCEEDED:
		return diskFull
	case windows.WSAEADDRINUSE:
		return portUsed
	case windows.ERROR_NOT_ENOUGH_MEMORY, windows.ERROR_OUTOFMEMORY, windows.ERROR_COMMITMENT_LIMIT:
		return noMemory
	case windows.ERROR_TOO_MANY_OPEN_FILES:
		return manyFiles
	case windows.ERROR_WRITE_PROTECT:
		return readOnly
	case windows.ERROR_CRC, windows.ERROR_IO_DEVICE, windows.ERROR_DISK_CORRUPT, windows.ERROR_FILE_CORRUPT:
		return damaged
	case windows.ERROR_SHARING_VIOLATION, windows.ERROR_LOCK_VIOLATION:
		return inUse
	case windows.WSAECONNREFUSED:
		return refused
	}
	return other
}
