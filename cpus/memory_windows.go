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

// Respect both physical RAM and the remaining commit limit. Free page file
// space alone can make an already swapping machine look idle.
func unused(string) (left, all int64) {
	s := status()
	if s.free < s.freePage {
		return int64(s.free), int64(s.total)
	}
	return int64(s.freePage), int64(s.totalPage)
}
