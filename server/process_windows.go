package server

import (
	"golang.org/x/sys/windows"
	"os"
	"time"
	"unsafe"
)

func processUsage() processSample {
	var p processSample
	h := windows.CurrentProcess()
	var start, end, k, u windows.Filetime
	if windows.GetProcessTimes(h, &start, &end, &k, &u) == nil {
		ticks := func(t windows.Filetime) uint64 { return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime) }
		p.cpu = time.Duration(ticks(k)+ticks(u)) * 100
		p.valid = true
	}
	// VM_COUNTERS uses SIZE_T except for PageFaultCount.
	var vm struct {
		PeakVirtual, Virtual uintptr
		Faults               uint32
		PeakRSS, RSS         uintptr
		QuotaAndPagefile     [6]uintptr
	}
	var size uint32
	if windows.NtQueryInformationProcess(h, windows.ProcessVmCounters, unsafe.Pointer(&vm), uint32(unsafe.Sizeof(vm)), &size) == nil {
		p.rss, p.virtual = uint64(vm.RSS), uint64(vm.Virtual)
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err == nil {
		defer windows.CloseHandle(snapshot)
		var e windows.ProcessEntry32
		e.Size = uint32(unsafe.Sizeof(e))
		for err = windows.Process32First(snapshot, &e); err == nil; err = windows.Process32Next(snapshot, &e) {
			if e.ProcessID == uint32(os.Getpid()) {
				p.threads = int(e.Threads)
				break
			}
		}
	}
	return p
}
