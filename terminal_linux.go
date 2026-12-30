package main

import (
	"golang.org/x/sys/unix"
	"os"
)

func supportsColor() bool {
	_, err := unix.IoctlGetTermios(int(os.Stdout.Fd()), unix.TCGETS)
	return err == nil
}
