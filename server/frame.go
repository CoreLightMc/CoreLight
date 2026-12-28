package server

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"pocketgo/block"
	"pocketgo/item"
	"pocketgo/nbt"
	"pocketgo/protocol"
	"pocketgo/world"
)

// publicTile is the data of a block as one version of the client understands it, without what players must not know.
func publicTile(t *nbt.Compound, proto int64) *nbt.Compound {
	t = t.Clone()
	t.Remove(hiddenTileTags...)
	for _, k := range t.Keys() {
		switch {
		case k == "PlantBlock":
			if id, err := block.FromNBT(t.GetCompoundTag(k)); err == nil {
				if s, ok := block.ForProtocol(int32(proto)).State(id); ok {
					t.SetTag(k, s.NBT())
				} else {
					t.Remove(k)
				}
			}
		case k == "Item" || k == "RecordItem" || len(k) == 5 && strings.HasPrefix(k, "Item"):
			tag := t.GetCompoundTag(k)
			if tag == nil {
				continue
			}
			s, _, err := item.Load(tag)
			if now := item.ForProtocol(int32(proto)).Save(s); err == nil && now != nil {
				t.SetTag(k, now)
			} else {
				t.Remove(k)
			}
		}
	}
	return t
}

// refresh sends a block with its data again. The client only draws some of them anew if the block itself seems to change.
func (w *World) refresh(p world.BlockPos) {
	id, t := w.loaded(p), w.Tile(p)
	if id == block.Missing || t == nil {
		return
	}
	other := id
	switch id.Name() {
	case "minecraft:flower_pot":
		other = id.WithBit("update_bit", !id.Bit("update_bit"))
	case "minecraft:cauldron":
		other = id.WithInt("fill_level", (id.Int("fill_level")+1)%7)
	}
	w.s.sendFor(w.watching(p), func(proto int64) []protocol.Packet {
		palette := block.ForProtocol(int32(proto))
		var out []protocol.Packet
		if other != id {
			out = append(out, protocol.UpdateBlockPacket_Create(netPos(p), int64(palette.Network(other)), 2, 0), protocol.UpdateBlockPacket_Create(netPos(p), int64(palette.Network(id)), 2, 0))
		}
		return append(out, protocol.BlockActorDataPacket_Create(netPos(p), protocol.NewCacheableNbt(publicTile(t, proto))))
	})
}

// tileOf is the data of a block to change, or new data if there is none.
func (w *World) tileOf(p world.BlockPos, id block.ID) *nbt.Compound {
	if t := w.Tile(p); t != nil {
		return t
	}
	return nbt.NewCompound().SetString("id", tileNames[strings.TrimPrefix(id.Name(), "minecraft:")])
}

func (w *World) levelEvent(p world.BlockPos, event, data int64) {
	at := middle(p)
	w.s.send(w.watching(p), protocol.LevelEventPacket_Create(event, data, &at))
}

// useDecoration is a click on a block that holds something: a frame, a pot, a jukebox, a cake, a campfire or a cauldron.
func (p *Player) useDecoration(pos world.BlockPos, id block.ID) (done bool) {
	w, held := p.loc.World, p.HeldItem()
	n := strings.TrimPrefix(id.Name(), "minecraft:")
	switch {
	case n == "frame" || n == "glow_frame":
		t := w.tileOf(pos, id)
		if t.GetCompoundTag("Item").Len() > 0 {
			t.SetFloat("ItemRotation", math.Mod(frameTurn(t)+45, 360))
			w.SetTile(pos, t)
			w.levelEvent(pos, protocol.LevelEvent_SOUND_ITEMFRAME_ROTATE_ITEM, 0)
		} else if !held.Empty() && p.useUp(held) {
			w.SetTile(pos, t.SetTag("Item", held.WithCount(1).Save(-1)).SetFloat("ItemRotation", 0).SetFloat("ItemDropChance", 1))
			if held.Name == "minecraft:filled_map" {
				w.change(pos, id.WithBit("item_frame_map_bit", true))
			}
			w.levelEvent(pos, protocol.LevelEvent_SOUND_ITEMFRAME_ADD_ITEM, 0)
		}
	case n == "flower_pot":
		t := w.tileOf(pos, id)
		plant, fits := pottable(held)
		if in := potPlant(t); in != block.Air() {
			if fits {
				return false
			}
			t.Remove("PlantBlock", "item", "mData")
			w.SetTile(pos, t)
			w.change(pos, id.WithBit("update_bit", false))
			w.refresh(pos)
			if s := item.PickBlock(in, 1); !s.Empty() {
				p.Give(s)
			}
		} else if !fits || !p.useUp(held) {
			return false
		} else {
			w.SetTile(pos, t.SetTag("PlantBlock", plant.Data().NBT()))
			w.change(pos, id.WithBit("update_bit", true))
			w.refresh(pos)
		}
	case n == "jukebox":
		t := w.tileOf(pos, id)
		if t.GetCompoundTag("RecordItem").Len() > 0 {
			s, _, err := item.Load(t.GetCompoundTag("RecordItem"))
			t.Remove("RecordItem")
			w.SetTile(pos, t)
			w.stopRecord(pos)
			if err == nil {
				w.DropItem(Vec3{X: float64(pos.X) + 0.5, Y: float64(pos.Y) + 1, Z: float64(pos.Z) + 0.5}, s, nil)
			}
		} else if sound, name := record(held); sound != "" && p.useUp(held) {
			w.SetTile(pos, t.SetTag("RecordItem", held.WithCount(1).Save(-1)))
			w.playRecord(pos, sound)
			p.Send(protocol.TextPacket_JukeboxPopup("record.nowPlaying", []string{"%" + name}))
		}
	case n == "cake":
		if t, ok := block.Lookup(strings.TrimPrefix(held.Name, "minecraft:") + "_cake"); ok && strings.HasSuffix(held.Name, "candle") && id.Int("bite_counter") == 0 {
			if p.useUp(held) {
				w.change(pos, t.States[0].WithBit("lit", false))
				w.Sound(pos, protocol.LevelSoundEvent_CAKE_ADD_CANDLE)
			}
			return true
		}
		return p.bite(pos, id)
	case strings.HasSuffix(n, "candle_cake"):
		if held.Name == "minecraft:flint_and_steel" || held.Name == "minecraft:fire_charge" {
			return false
		}
		if id.Bit("lit") && held.Empty() {
			w.change(pos, id.WithBit("lit", false))
			w.Sound(pos, protocol.LevelSoundEvent_EXTINGUISH_CANDLE)
			return true
		}
		if !p.bite(pos, block.Of("cake").WithInt("bite_counter", 0)) {
			return false
		}
		w.spill(pos, []item.Stack{item.Must(strings.TrimSuffix(n, "_cake"), 1)})
	case strings.HasSuffix(n, "candle"):
		if !id.Bit("lit") || !held.Empty() {
			return false
		}
		w.change(pos, id.WithBit("lit", false))
		w.Sound(pos, protocol.LevelSoundEvent_EXTINGUISH_CANDLE)
	case n == "campfire" || n == "soul_campfire":
		return p.useCampfire(pos, id)
	case n == "cauldron":
		return p.useCauldron(pos, id)
	case strings.HasPrefix(n, "daylight_detector"):
		to := "daylight_detector_inverted"
		if n == to {
			to = "daylight_detector"
		}
		now := block.Of(to)
		w.change(pos, now)
		w.daylight(pos, now)
	default:
		return false
	}
	return true
}

func frameTurn(t *nbt.Compound) float64 {
	if v, ok := t.Get("ItemRotation").(nbt.Byte); ok {
		return float64(v) * 45
	}
	return t.GetFloat("ItemRotation")
}

// takeFromFrame is a hit on a frame with something in it. It returns false if there's nothing.
func (p *Player) takeFromFrame(pos world.BlockPos, id block.ID) bool {
	w := p.loc.World
	if n := id.Name(); n != "minecraft:frame" && n != "minecraft:glow_frame" || p.mode == Spectator || p.mode == Adventure {
		return false
	}
	t := w.Tile(pos)
	tag := t.GetCompoundTag("Item")
	if tag.Len() == 0 {
		return false
	}
	s, _, err := item.Load(tag)
	t.Remove("Item", "ItemRotation", "ItemDropChance")
	w.SetTile(pos, t)
	if id.Bit("item_frame_map_bit") {
		w.change(pos, id.WithBit("item_frame_map_bit", false))
	}
	if err == nil && p.mode != Creative {
		w.spill(pos, []item.Stack{s})
	}
	w.levelEvent(pos, protocol.LevelEvent_SOUND_ITEMFRAME_REMOVE_ITEM, 0)
	return true
}

// ---- pots

var potPlants = []string{"azalea", "flowering_azalea", "bamboo", "brown_mushroom", "red_mushroom", "cactus", "deadbush", "fern", "wither_rose", "crimson_roots", "warped_roots",
	"crimson_fungus", "warped_fungus", "dandelion", "poppy", "blue_orchid", "allium", "azure_bluet", "red_tulip", "orange_tulip", "white_tulip", "pink_tulip", "oxeye_daisy",
	"cornflower", "lily_of_the_valley", "torchflower", "mangrove_propagule", "cherry_sapling", "open_eyeblossom", "closed_eyeblossom"}

func pottable(s item.Stack) (block.ID, bool) {
	id, ok := s.Places()
	if !ok || s.Empty() {
		return 0, false
	}
	n := strings.TrimPrefix(id.Name(), "minecraft:")
	if n == "bamboo_sapling" {
		id, n = block.Of("bamboo"), "bamboo"
	}
	return id, id.Sapling() || slices.Contains(potPlants, n)
}

func potPlant(t *nbt.Compound) block.ID {
	if plant := t.GetCompoundTag("PlantBlock"); plant.Len() > 0 {
		if id, err := block.FromNBT(plant); err == nil {
			return id
		}
	}
	return block.Air()
}

// ---- music

// record returns the sound of a music disc and the key of its name.
func record(s item.Stack) (sound, name string) {
	n, ok := strings.CutPrefix(s.Name, "minecraft:music_disc_")
	if !ok || s.Empty() {
		return "", ""
	}
	if _, ok := protocol.LevelSoundEvent_SOUND_IDS["record."+n]; !ok {
		return "", ""
	}
	return "record." + n, "item.record_" + n + ".desc"
}

func recordHandle(p world.BlockPos) int64 {
	return 1<<40 | int64(uint32(p.X)&0x3ffff)<<20 | int64(uint32(p.Z)&0xfff)<<8 | int64(uint32(p.Y)&0xff)
}

func (w *World) playRecord(p world.BlockPos, sound string) {
	at, handle := middle(p), recordHandle(p)
	w.s.sendFor(w.watching(p), func(proto int64) []protocol.Packet {
		if proto < protocol.PROTOCOL_1_26_50 {
			return []protocol.Packet{protocol.LevelSoundEventPacket_NonActorSound(sound, at, false, -1)}
		}
		return []protocol.Packet{protocol.PlaySoundPacket_Create(sound, at.X, at.Y, at.Z, 1, 1, 0, true, &handle, nil, nil, nil), protocol.RecordStartedPacket_Create(netPos(p), handle)}
	})
}

func (w *World) stopRecord(p world.BlockPos) {
	at := middle(p)
	w.s.sendFor(w.watching(p), func(proto int64) []protocol.Packet {
		if proto < protocol.PROTOCOL_1_26_50 {
			return []protocol.Packet{protocol.LevelSoundEventPacket_NonActorSound(protocol.LevelSoundEvent_RECORD_NULL, at, false, -1)}
		}
		return []protocol.Packet{protocol.ClientboundUpdateSoundDataPacket_Create(recordHandle(p), protocol.SoundDataEvent_Stop(), "")}
	})
}

// ---- cake

func (p *Player) bite(pos world.BlockPos, id block.ID) bool {
	if !p.canEat(item.Food{Hunger: 2}) || p.mode == Creative && p.food >= 20 {
		return false
	}
	w := p.loc.World
	if n := id.Int("bite_counter") + 1; n > 6 {
		w.SetBlock(pos, block.Air())
		w.Update(pos)
	} else {
		w.SetBlock(pos, id.WithInt("bite_counter", n))
	}
	p.SetHunger(p.food + 2)
	p.SetSaturation(p.saturation + 0.4)
	p.sound(protocol.LevelSoundEvent_BURP, -1)
	return true
}

// ---- campfires

func (w *World) lightCampfire(p world.BlockPos, id block.ID, on bool) bool {
	if above := w.loaded(side(p, block.Up)); on && above != block.Missing && above.Water() {
		return false
	}
	w.change(p, id.WithBit("extinguished", !on))
	if on {
		w.Schedule(p, 10)
	} else {
		w.Sound(p, protocol.LevelSoundEvent_EXTINGUISH_FIRE)
	}
	return true
}

func (w *World) campfireRecipe(id block.ID, s item.Stack) *item.Recipe {
	for _, r := range w.s.recipeBook().at[strings.TrimPrefix(id.Name(), "minecraft:")] {
		if len(r.Input) > 0 && len(r.Output) > 0 && r.Input[0].Matches(s) {
			return r
		}
	}
	return nil
}

func (p *Player) useCampfire(pos world.BlockPos, id block.ID) bool {
	w, held := p.loc.World, p.HeldItem()
	if kind, _ := held.Tool(); kind == block.Shovel && !held.Empty() && !id.Bit("extinguished") {
		w.lightCampfire(pos, id, false)
		if p.mode != Creative {
			p.wearHeld(held.Wear(1))
		}
		return true
	}
	if held.Empty() || w.campfireRecipe(id, held) == nil {
		return false
	}
	t := w.tileOf(pos, id)
	for i := 1; i <= 4; i++ {
		if k := strconv.Itoa(i); t.GetCompoundTag("Item"+k).Len() == 0 {
			if p.useUp(held) {
				w.SetTile(pos, t.SetTag("Item"+k, held.WithCount(1).Save(-1)).SetInt("ItemTime"+k, 0))
				w.Sound(pos, protocol.LevelSoundEvent_PLACE_ITEM)
				w.Schedule(pos, 10)
			}
			return true
		}
	}
	return true
}

// cook goes on with what lies on a campfire.
func (w *World) cook(p world.BlockPos, id block.ID) {
	t := w.Tile(p)
	if t == nil || id.Bit("extinguished") {
		return
	}
	busy, ready := false, []item.Stack(nil)
	for i := 1; i <= 4; i++ {
		k := strconv.Itoa(i)
		s, _, err := item.Load(t.GetCompoundTag("Item" + k))
		if err != nil || s.Empty() {
			continue
		}
		time := t.GetInt("ItemTime"+k) + 10
		if time < 600 {
			t.SetInt("ItemTime"+k, time)
			busy = true
			continue
		}
		t.Remove("Item"+k, "ItemTime"+k)
		if r := w.campfireRecipe(id, s); r != nil {
			s = r.Output[0]
		}
		ready = append(ready, s)
	}
	switch c := w.column(p.Chunk()); {
	case len(ready) > 0:
		w.SetTile(p, t)
		for _, s := range ready {
			w.DropItem(Vec3{X: float64(p.X) + 0.5, Y: float64(p.Y) + 1, Z: float64(p.Z) + 0.5}, s, nil)
		}
	case busy: // the clients need not know
		if old := c.Tiles[p]; old != nil {
			c.Tiles[p] = t
			c.OtherChanged = true
		}
	}
	if busy {
		w.Schedule(p, 10)
	}
}

// ---- cauldrons

func (w *World) fillCauldron(p world.BlockPos, id block.ID, liquid string, level int) {
	w.change(p, id.WithText("cauldron_liquid", liquid).WithInt("fill_level", max(0, min(6, level))))
	w.refresh(p)
}

func (p *Player) useCauldron(pos world.BlockPos, id block.ID) bool {
	w, held := p.loc.World, p.HeldItem()
	level, liquid := id.Int("fill_level"), id.Text("cauldron_liquid")
	fill := func(what string, event int64) bool {
		if p.swap(held, item.Must("bucket", 1)) {
			w.fillCauldron(pos, id, what, 6)
			w.levelEvent(pos, event, 0)
		}
		return true
	}
	switch held.Name {
	case "minecraft:water_bucket":
		return fill("water", protocol.LevelEvent_CAULDRON_FILL_WATER)
	case "minecraft:lava_bucket":
		return fill("lava", protocol.LevelEvent_SOUND_CAULDRON_FILL_LAVA)
	case "minecraft:powder_snow_bucket":
		return fill("powder_snow", protocol.LevelEvent_CAULDRON_FILL_WATER)
	case "minecraft:bucket":
		if level == 6 && p.swap(held, item.Must(liquid+"_bucket", 1)) {
			w.fillCauldron(pos, id, "water", 0)
			event := int64(protocol.LevelEvent_CAULDRON_TAKE_WATER)
			if liquid == "lava" {
				event = protocol.LevelEvent_SOUND_CAULDRON_TAKE_LAVA
			}
			w.levelEvent(pos, event, 0)
		}
		return true
	case "minecraft:glass_bottle":
		if liquid == "water" && level >= 2 && p.swap(held, item.Must("potion", 1)) {
			w.fillCauldron(pos, id, liquid, level-2)
			w.levelEvent(pos, protocol.LevelEvent_CAULDRON_TAKE_WATER, 0)
		}
		return true
	case "minecraft:potion":
		if held.Meta == 0 && (level == 0 || liquid == "water" && level < 6) && p.swap(held, item.Must("glass_bottle", 1)) {
			w.fillCauldron(pos, id, "water", level+2)
			w.levelEvent(pos, protocol.LevelEvent_CAULDRON_FILL_WATER, 0)
		}
		return true
	}
	return false
}

// ---- daylight sensors

func (w *World) daylight(p world.BlockPos, id block.ID) {
	light := w.SkyLight(p)
	if strings.HasSuffix(id.Name(), "_inverted") {
		light = 15 - light
	} else {
		a, noon := w.sun(), 1.0
		if a < 0.5 {
			noon = 0
		}
		light = max(0, int(math.Round(float64(light)*math.Cos((a+(noon-a)/5)*2*math.Pi))))
	}
	if light = min(15, light); light != id.Int("redstone_signal") {
		w.change(p, id.WithInt("redstone_signal", light))
	}
	w.Schedule(p, 20)
}
