package computer

import (
	"errors"
	"os"
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Boot names the time since the computer was started. It's another one after every start, and "" if nobody knows.
func Boot() string {
	var info struct {
		BootTime, Now, Zone int64
		Rest                [3]uint64
	}
	// SystemTimeOfDayInformation. The time of the start is corrected together with the clock, so it stays the same.
	if windows.NtQuerySystemInformation(windows.SystemTimeOfDayInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil) != nil {
		return ""
	}
	return strconv.FormatInt(info.BootTime/int64(time.Minute/100), 10)
}

// Hold keeps a file for this program until it's closed or the program ends, however that happens. Others can read it meanwhile.
func Hold(f *os.File) error {
	// The lock is for a byte far behind the end, because nobody else could read one that is locked.
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{OffsetHigh: 1})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
		return ErrHeld
	}
	return err
}

// FreeDisk is how many bytes can still be written to the disk that a folder is on, or -1 if nobody knows.
func FreeDisk(dir string) int64 {
	p, err := windows.UTF16PtrFromString(dir)
	var n uint64
	if err != nil || windows.GetDiskFreeSpaceEx(p, &n, nil, nil) != nil {
		return -1
	}
	return int64(n)
}
