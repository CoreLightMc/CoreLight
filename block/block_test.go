package block

import (
	"testing"

	bedrockdata "github.com/CoreLightMc/BedrockData"
	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

func TestRegistry(t *testing.T) {
	if Count() < 15000 || Air().Name() != "minecraft:air" || Unknown().Name() != "minecraft:info_update" {
		t.Fatal(Count(), Air(), Unknown())
	}
	r := blocks()
	if len(r.byKey) != len(r.states) {
		t.Fatalf("%d states share a key", len(r.states)-len(r.byKey))
	}
	for i := range r.states {
		if d := ID(i).String(); d == `minecraft:red_mushroom_block["huge_mushroom_bits"=10]` || d == `minecraft:red_mushroom_block["huge_mushroom_bits"=15]` {
			continue // stems: the vanilla rules turn these into mushroom_stem, even in the newest version
		}
		id, err := FromNBT(r.states[i].data.NBT())
		if err != nil || id != ID(i) {
			t.Fatalf("%v came back as %v: %v", ID(i), id, err)
		}
	}
	stairs := Of("oak_stairs")
	up := stairs.With("upside_down_bit", nbt.Byte(1))
	if up == stairs || up.Property("upside_down_bit") != nbt.Tag(nbt.Byte(1)) || up.With("nothing", nbt.Int(1)) != up {
		t.Fatal(stairs, up)
	}
	t.Log(Count(), "states,", len(r.types), "types,", up)
}

func TestOldWorldBlocks(t *testing.T) {
	old := func(name string, version int64, st *nbt.Compound) *nbt.Compound {
		return nbt.NewCompound().SetString("name", name).SetTag("states", st).SetInt("version", version)
	}
	for _, c := range []struct {
		in   *nbt.Compound
		want string
	}{
		{nbt.NewCompound().SetString("name", "minecraft:wool").SetShort("val", 14), "minecraft:red_wool"},
		{nbt.NewCompound().SetString("name", "minecraft:stone").SetShort("val", 1), "minecraft:granite"},
		{old("minecraft:wool", 17825808, nbt.NewCompound().SetString("color", "silver")), "minecraft:light_gray_wool"},
		{old("minecraft:log", 17879555, nbt.NewCompound().SetString("old_log_type", "birch").SetString("pillar_axis", "x")), `minecraft:birch_log["pillar_axis"="x"]`},
	} {
		id, err := FromNBT(c.in)
		if err != nil || id.String() != c.want {
			t.Errorf("%v (%v), want %s", id, err, c.want)
		}
	}
	if s, ok := FromLegacyID(35, 5); !ok || s.Name != "minecraft:lime_wool" {
		t.Error("legacy wool:", s, ok)
	}
	if _, err := FromNBT(nbt.NewCompound().SetString("name", "x:y").SetTag("states", nbt.NewCompound())); err == nil {
		t.Error("unknown block accepted")
	}
}

func TestPalettes(t *testing.T) {
	done := map[string]bool{}
	for _, v := range bedrockdata.Profiles() {
		if done[v.BlockStates()] {
			continue // shares the palette of a newer version
		}
		done[v.BlockStates()] = true
		t.Run(v.GameVersion, func(t *testing.T) {
			t.Parallel()
			p := ForProtocol(v.Protocol)
			unknown := 0
			for net, id := range p.toServer {
				if id == Unknown() && uint32(net) != p.fallback {
					unknown++
				} else if back := p.Network(id); back != uint32(net) && p.toServer[back] != id {
					t.Fatalf("%d is %v, which goes back to %d", net, id, back)
				}
			}
			for _, n := range []string{"air", "stone", "oak_planks", "oak_stairs", "red_wool", "water", "player_head", "chest", "white_stained_glass"} {
				if p.Network(Of(n)) == p.fallback {
					t.Errorf("%s has no %s", v.GameVersion, n)
				}
			}
			t.Logf("%d states, %d of the client's unknown to the server, %d of the server's shown as info_update", len(p.toServer), unknown, p.missing)
		})
	}
}
