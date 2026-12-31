// Package sdk holds the SDKs for plugins, so that the server's program can put them into new projects without any download.
package sdk

import "embed"

// Files are the SDKs: go/*.go, rust/Cargo.toml and rust/src/*.rs.
//
//go:embed go/*.go rust/Cargo.toml rust/src/*.rs
var Files embed.FS
