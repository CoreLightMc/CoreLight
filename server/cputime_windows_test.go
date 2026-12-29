package server

import (
	"syscall"
	"time"
)

// cpuTime is how long CPUs have worked for this process.
func cpuTime() time.Duration {
	var a, b, kernel, user syscall.Filetime
	p, _ := syscall.GetCurrentProcess()
	if syscall.GetProcessTimes(p, &a, &b, &kernel, &user) != nil {
		return 0
	}
	of := func(t syscall.Filetime) time.Duration {
		return time.Duration(int64(t.HighDateTime)<<32+int64(t.LowDateTime)) * 100
	}
	return of(kernel) + of(user)
}
