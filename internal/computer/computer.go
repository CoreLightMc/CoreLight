// Package computer knows some facts about the computer that the server runs on.
package computer

import (
	"errors"
	"strconv"
)

// ErrHeld is the error of Hold if another program holds the file.
var ErrHeld = errors.New("another program uses the file")

// SameBoot tells whether two results of Boot are about the same start of the computer. It's true if nobody knows.
func SameBoot(a, b string) bool {
	if a == b || a == "" || b == "" {
		return true
	}
	// Windows corrects the time of the start together with its clock.
	n, err1 := strconv.ParseInt(a, 10, 64)
	m, err2 := strconv.ParseInt(b, 10, 64)
	return err1 == nil && err2 == nil && max(n-m, m-n) <= 2
}
