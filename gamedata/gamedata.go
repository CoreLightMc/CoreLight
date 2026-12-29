// Package gamedata reads the vanilla data files (block palettes, item lists, recipes, upgrade rules) of BedrockData.
//
// They are part of the program, so a missing or broken file is a mistake in it, and the functions here panic instead
// of returning errors.
package gamedata

import bedrockdata "github.com/CoreLightMc/BedrockData"

// Read returns a file.
func Read(name string) []byte {
	b, err := bedrockdata.Read(name)
	if err != nil {
		panic(err)
	}
	return b
}

// JSON decodes a file into v.
func JSON(name string, v any) {
	if err := bedrockdata.DecodeJSON(name, v); err != nil {
		panic(err)
	}
}

// Exists reports whether there is a file with this name.
func Exists(name string) bool { return bedrockdata.Exists(name) }

// List returns the names of the files directly inside a folder, sorted.
func List(dir string) []string { return bedrockdata.List(dir) }

// ForProtocol returns which files a version of the game uses. It panics for versions that are too old.
func ForProtocol(protocol int32) bedrockdata.Profile {
	p, err := bedrockdata.ForProtocol(protocol)
	if err != nil {
		panic(err)
	}
	return p
}
