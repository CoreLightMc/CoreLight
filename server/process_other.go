//go:build !linux && !windows

package server

func processUsage() processSample { return processSample{} }
