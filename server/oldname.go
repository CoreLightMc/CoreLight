package server

import (
	"corelight/item"
	"corelight/nbt"
)

// Up to version 0.4.0 the software was called PocketGo. Worlds and players' files that it saved carry the old name in a few
// places. They are still read, and get the new name when they are saved again.

func init() {
	loaders["PocketGo:Text"], loaders["PocketGo:Mob"] = loadText, loadMob
}

// renameOld gives the software's own entries in a player's file their new names.
func renameOld(t *nbt.Compound) {
	for _, name := range []string{"UnknownItems", "SpawnBed"} {
		if v := t.Get("PocketGo" + name); v != nil {
			if !t.Has("CoreLight" + name) {
				t.SetTag("CoreLight"+name, v)
			}
			t.Remove("PocketGo" + name)
		}
	}
}

// mapWorld is the name of the world that a map shows.
func mapWorld(s item.Stack) string {
	return s.NBT.GetString("CoreLightWorld", s.NBT.GetString("PocketGoWorld"))
}
