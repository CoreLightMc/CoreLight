package server

import (
	"testing"

	"corelight/item"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// TestOldName reads what version 0.4.0 and older saved, when the software had another name.
func TestOldName(t *testing.T) {
	s := start(t, t.TempDir())
	defer stop(t, s)
	w := s.defaultWorld
	w.Wait(func() {
		x, m := w.SpawnText(Vec3{X: 5, Y: 66, Z: 5}, "Hello"), w.SpawnMob("breeze", Location{Pos: Vec3{X: 6, Y: 66, Z: 5}})
		x.Keep()
		if m.saveAs != "CoreLight:Mob" {
			t.Fatal("choose a mob that is saved with the software's name, not", m.saveAs)
		}
		m.health = 7
		text, mob := x.save(), m.save()
		text.SetString("identifier", "PocketGo:Text")
		mob.SetString("identifier", "PocketGo:Mob")
		x.Remove()
		m.Remove()
		c := w.column(world.ChunkPos{})
		c.Entities = append(c.Entities, text, mob)
		w.takeEntities(c)
		texts, mobs := each[*FloatingText](w), each[*Mob](w)
		if len(texts) != 1 || texts[0].Text() != "Hello" || texts[0].saveAs != "CoreLight:Text" {
			t.Errorf("texts %+v", texts)
		}
		if len(mobs) != 1 || mobs[0].short() != "breeze" || mobs[0].health != 7 || mobs[0].saveAs != "CoreLight:Mob" {
			t.Errorf("mobs %+v", mobs)
		}
	})
	old := nbt.NewCompound().SetByte("PocketGoSpawnBed", 1).SetTag("PocketGoUnknownItems", nbt.NewList(nbt.NewCompound().SetByte("Count", 1)))
	renameOld(old)
	if old.GetByte("CoreLightSpawnBed") != 1 || old.GetListTag(lostItems).Len() != 1 || old.Len() != 2 {
		t.Error("player's file", old.Keys())
	}
	a := item.Must("filled_map", 1)
	if mapWorld(a.WithTag("PocketGoWorld", nbt.String("old"))) != "old" || mapWorld(a.WithTag("CoreLightWorld", nbt.String("new"))) != "new" || mapWorld(a) != "" {
		t.Error("the world of a map")
	}
}
