//go:build examples

// Package examples builds the example plugins into the server: go run -tags examples . run
package examples

import (
	_ "pocketgo/examples/hello"
	_ "pocketgo/examples/homes"
	_ "pocketgo/examples/ruby"
	_ "pocketgo/examples/shop"
)
