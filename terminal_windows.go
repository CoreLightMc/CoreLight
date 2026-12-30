package main

import (
	"golang.org/x/sys/windows"
	"os"
)

func supportsColor() bool {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	return windows.GetConsoleMode(h, &mode) == nil && windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
}
