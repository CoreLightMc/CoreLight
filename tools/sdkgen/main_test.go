package main

import "testing"

// The generated files fit the definition of the API. If not: go run ./tools/sdkgen
func TestUpToDate(t *testing.T) {
	t.Chdir("../..")
	if err := run(true); err != nil {
		t.Error(err)
	}
}
