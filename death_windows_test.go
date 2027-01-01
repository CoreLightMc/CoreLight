package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var keep [][]byte

func useUpMemory() {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		panic(err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{ProcessMemoryLimit: 200 << 20,
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY}}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		panic(err)
	}
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		panic(err)
	}
	for {
		keep = append(keep, make([]byte, 1<<20))
	}
}
