package cpus

import (
	"syscall"
	"unsafe"
)

type memoryStatus struct {
	length, load                                                                     uint32
	total, free, totalPage, freePage, totalVirtual, freeVirtual, freeExtendedVirtual uint64
}

func status() (s memoryStatus) {
	s.length = uint32(unsafe.Sizeof(s))
	if ok, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&s))); ok == 0 {
		return memoryStatus{}
	}
	return s
}

func physical() int64 { return int64(status().total) }

// unused counts the page file as well: programs get no more memory when both are used up, not before.
func unused(string) (left, all int64) {
	s := status()
	return int64(s.freePage), int64(s.totalPage)
}
