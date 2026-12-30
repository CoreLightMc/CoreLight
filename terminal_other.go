//go:build !linux && !windows

package main

import "os"

func supportsColor() bool {
	st, err := os.Stdout.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0 && os.Getenv("TERM") != ""
}
