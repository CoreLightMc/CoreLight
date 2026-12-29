//go:build examples

// Package examples builds the example plugins into the server: go run -tags examples . run
package examples

import (
	_ "corelight/examples/furniture"
	_ "corelight/examples/hello"
	_ "corelight/examples/homes"
	_ "corelight/examples/ruby"
	_ "corelight/examples/shop"
)
