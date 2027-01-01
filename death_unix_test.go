//go:build !windows

package main

import "golang.org/x/sys/unix"

var keep [][]byte

func useUpMemory() {
	if err := unix.Setrlimit(unix.RLIMIT_DATA, &unix.Rlimit{Cur: 300 << 20, Max: 300 << 20}); err != nil {
		panic(err)
	}
	for {
		b := make([]byte, 1<<20)
		for i := range b {
			b[i] = 1
		}
		keep = append(keep, b)
	}
}
