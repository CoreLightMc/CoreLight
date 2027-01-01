//go:build !linux && !windows

package computer

// Boot names the time since the computer was started. It's another one after every start, and "" if nobody knows.
func Boot() string { return "" }
