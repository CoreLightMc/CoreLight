package server

import (
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	_ "image/png" // skins are PNG files
	"os"

	"corelight/block"
	"corelight/item"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"github.com/google/uuid"
)

// Skin is how a player or an NPC looks.
type Skin = types.SkinData

// Skin returns the player's skin. Don't change it.
func (p *Player) Skin() *Skin { return p.login.Skin }

// NewSkin makes a skin from pixels (red, green, blue and opacity). geometryName and geometry describe the body; if they're empty it's
// the usual one.
func NewSkin(id string, width, height int, pixels []byte, geometryName, geometry string) (*Skin, error) {
	if width <= 0 || height <= 0 || width > 1024 || height > 1024 || len(pixels) != width*height*4 {
		return nil, errors.New("the size of the skin doesn't fit its pixels")
	}
	if geometryName == "" {
		geometryName = "geometry.humanoid.custom"
	}
	if geometry == "" {
		geometry = types.SkinData_GEOMETRY_DATA_NONE // the client leaves if it's empty
	}
	patch := toJSON(map[string]any{"geometry": map[string]string{"default": geometryName}})
	white := types.Color{R: 255, G: 255, B: 255, A: 255}
	return types.NewSkinData(id, "", patch, types.NewSkinImage(int64(height), int64(width), string(pixels)), nil, types.NewSkinImage(0, 0, ""), geometry, "", "", "", nil,
		types.SkinArmSizeType_WIDE, &white, nil, nil, types.SkinData_TRUSTED_SKIN_TRUE, false, false, false, true, true, ""), nil
}

// LoadSkin reads a skin from a PNG file of the usual form: 64 x 64, 64 x 32 or 128 x 128.
func LoadSkin(path string) (*Skin, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return NewSkin(uuid.NewString(), b.Dx(), b.Dy(), out.Pix, "", "")
}

// NPC is a figure that looks like a player and stays where it is. Nothing hurts it.
type NPC struct {
	body
	// OnClick is called when a player clicks or hits it. It isn't saved with the world.
	OnClick func(p *Player)
	// Watches is how near players must be for the NPC to look at them; each one sees it look at themselves. 0 turns it off.
	Watches float64

	skin       *Skin
	uuid       uuid.UUID
	held       item.Stack
	offHand    item.Stack
	armor      [4]item.Stack
	lookingFor map[*Player]struct{}
}

// SpawnNPC puts an NPC in the world. It's gone after a restart, so that plugins can make theirs anew; see Keep.
func (w *World) SpawnNPC(at Location, name string, skin *Skin) *NPC {
	if skin == nil {
		return nil
	}
	n := w.newNPC(at, name, skin)
	if !w.spawn(n) {
		return nil
	}
	return n
}

func (w *World) newNPC(at Location, name string, skin *Skin) *NPC {
	n := &NPC{body: w.newBody("minecraft:player", "", at, 0.6, 1.8, 0, 0), skin: skin, uuid: uuid.New()}
	n.personal = true // see Watches
	n.name, n.alwaysName, n.up = name, true, eyeHeight
	return n
}

// Keep saves the NPC with the world, without OnClick; PlayerClickEntityEvent is for such ones.
func (n *NPC) Keep() { n.saveAs = "Human"; n.changed() }

// SetSkin changes how it looks.
func (n *NPC) SetSkin(s *Skin) {
	if s != nil {
		n.skin = s
		n.changed()
		n.again()
	}
}

// again shows it anew.
func (n *NPC) again() {
	if n.col != nil && !n.removed {
		n.w.s.send(n.col.watching(), packet.RemoveActorPacket_Create(n.id))
		n.w.show(n, n.col.watching())
	}
}

func (n *NPC) HeldItem() item.Stack { return n.held }

// SetHeldItem puts something in its hand.
func (n *NPC) SetHeldItem(s item.Stack) { n.held = s; n.dress() }

// SetOffHand puts something in its other hand.
func (n *NPC) SetOffHand(s item.Stack) { n.offHand = s; n.dress() }

// SetArmor gives it a helmet, a chestplate, leggings and boots.
func (n *NPC) SetArmor(helmet, chestplate, leggings, boots item.Stack) {
	n.armor = [4]item.Stack{helmet, chestplate, leggings, boots}
	n.dress()
}

func (n *NPC) dress() {
	n.changed()
	if n.col != nil && !n.removed {
		n.w.s.sendFor(n.col.watching(), func(proto int64) []packet.Packet {
			return append(n.equipment(proto), packet.MobEquipmentPacket_Create(n.id, looseItem(proto, n.held), 0, 0, types.ContainerIds_INVENTORY))
		})
	}
}

func (n *NPC) equipment(proto int64) []packet.Packet {
	at := func(i int) *types.ItemStackWrapper { return looseItem(proto, n.armor[i]) }
	return []packet.Packet{packet.MobEquipmentPacket_Create(n.id, looseItem(proto, n.offHand), 0, 0, types.ContainerIds_OFFHAND),
		packet.MobArmorEquipmentPacket_Create(n.id, at(0), at(1), at(2), at(3), looseItem(proto, item.Stack{}))}
}

// Emote lets it play an emote, by the ID that the game has for it.
func (n *NPC) Emote(id string) {
	n.w.s.send(n.col.watching(), packet.EmotePacket_Create(n.id, id, 0, "", "", 3))
}

// Swing moves its arm.
func (n *NPC) Swing() {
	n.w.s.send(n.col.watching(), packet.AnimatePacket_Create(n.id, packet.AnimatePacket_ACTION_SWING_ARM, 0, nil, types.HandSlot_MAINHAND))
}

// SetMotion does nothing: an NPC stays where it is. Use Teleport.
func (n *NPC) SetMotion(Vec3) {}

// LookAt turns it to a point, for everyone.
func (n *NPC) LookAt(at Vec3) { n.yaw, n.pitch = lookAt(n.shown(n.pos), at); n.changed() }

func (n *NPC) addPackets(proto int64) []packet.Packet {
	off := map[int64]bool{}
	for i := range types.AbilitiesLayer_NUMBER_OF_ABILITIES {
		off[i] = false
	}
	zero := 0.0
	abilities := types.NewAbilitiesData(types.CommandPermissions_NORMAL, types.PlayerPermissions_VISITOR, n.id,
		map[int64]*types.AbilitiesLayer{0: types.NewAbilitiesLayer(types.AbilitiesLayer_LAYER_BASE, off, &zero, &zero, &zero)})
	// The client takes the skin from the list of players, so it's there for a moment.
	return append(append([]packet.Packet{
		packet.PlayerListPacket_Create([]*types.PlayerListEntry{types.PlayerListEntry_CreateAdditionEntry(n.uuid, n.id, n.name, n.skin, "", "", "", 0, false, false, false,
			&types.Color{R: 255, G: 255, B: 255, A: 255})}),
		packet.AddPlayerPacket_Create(n.uuid, n.name, n.id, "", n.pos, nil, n.pitch, n.yaw, n.yaw, looseItem(proto, n.held), types.GameMode_SURVIVAL, n.metadata(proto),
			types.NewPropertySyncData(nil, nil), abilities, nil, nil, "", 0),
	}, n.equipment(proto)...), packet.PlayerListPacket_Create([]*types.PlayerListEntry{types.PlayerListEntry_CreateRemovalEntry(n.uuid)}))
}

func (n *NPC) tick() {
	n.broadcast()
	if n.w.now%3 != n.id%3 || n.Watches <= 0 && len(n.lookingFor) == 0 {
		return
	}
	eyes := n.shown(n.pos)
	for p := range n.col.viewers {
		if !p.Online() {
			continue
		}
		_, before := n.lookingFor[p]
		switch near := Distance(p.loc.Pos, n.pos) <= n.Watches; {
		case near && (n.w.now-p.trail.at < 3 || !before || n.w.now%60 < 3):
			if n.lookingFor == nil {
				n.lookingFor = map[*Player]struct{}{}
			}
			n.lookingFor[p] = struct{}{}
			yaw, pitch := lookAt(eyes, p.eyes())
			n.sendMove([]*Player{p}, yaw, pitch, 0)
		case !near && before:
			delete(n.lookingFor, p)
			n.sendMove([]*Player{p}, n.yaw, n.pitch, 0)
		}
	}
	for p := range n.lookingFor {
		if _, ok := n.col.viewers[p]; !ok {
			delete(n.lookingFor, p)
		}
	}
}

func bytesTag(t *nbt.Compound, name string) string {
	switch v := t.GetTag(name).(type) {
	case nbt.ByteArray:
		return string(v)
	case nbt.String:
		return string(v)
	}
	return ""
}

func loadNPC(w *World, t *nbt.Compound, at Location) Entity {
	s := t.GetCompoundTag("Skin")
	data := bytesTag(s, "Data")
	width, height := int(s.GetInt("Width")), int(s.GetInt("Height"))
	if width == 0 {
		switch len(data) {
		case 64 * 32 * 4:
			width, height = 64, 32
		case 64 * 64 * 4:
			width, height = 64, 64
		case 128 * 128 * 4:
			width, height = 128, 128
		}
	}
	geometry := bytesTag(s, "GeometryData")
	if !json.Valid([]byte(geometry)) {
		geometry = ""
	}
	skin, err := NewSkin(s.GetString("Name"), width, height, []byte(data), s.GetString("GeometryName"), geometry)
	if err != nil {
		w.s.Log.Warn("an NPC has no usable skin", "world", w.folder, "name", t.GetString("CustomName"), "err", err)
		return nil // it stays in the file
	}
	if cape := bytesTag(s, "CapeData"); len(cape) == 64*32*4 {
		skin.CapeImage = types.NewSkinImage(32, 64, cape)
	}
	n := w.newNPC(at, t.GetString("CustomName"), skin)
	n.saveAs, n.Watches = "Human", t.GetFloat("Watches")
	if l := t.GetListTag("Inventory"); l != nil {
		held := t.GetInt("SelectedInventorySlot")
		for _, x := range l.Values {
			c, ok := x.(*nbt.Compound)
			if !ok {
				continue
			}
			it, _, err := item.Load(c)
			if err != nil {
				continue
			}
			switch slot := c.GetByte("Slot"); { // PocketMine's numbers
			case slot == held+9:
				n.held = it
			case slot >= 100 && slot < 104:
				n.armor[slot-100] = it
			}
		}
	}
	if it, _, err := item.Load(t.GetCompoundTag("OffHandItem")); err == nil {
		n.offHand = it
	}
	return n
}

func (n *NPC) save() *nbt.Compound {
	t := n.body.save()
	if t == nil {
		return nil
	}
	var patch struct {
		Geometry struct {
			Default string `json:"default"`
		} `json:"geometry"`
	}
	_ = json.Unmarshal([]byte(n.skin.ResourcePatch), &patch)
	geometry := n.skin.GeometryDataJson
	if geometry == types.SkinData_GEOMETRY_DATA_NONE {
		geometry = ""
	}
	i := n.skin.SkinImage
	s := nbt.NewCompound().SetString("Name", n.skin.SkinId).SetTag("Data", nbt.ByteArray(i.Data)).SetTag("CapeData", nbt.ByteArray(n.skin.CapeImage.Data)).
		SetString("GeometryName", patch.Geometry.Default).SetTag("GeometryData", nbt.ByteArray(geometry))
	if i.Width != 64 || i.Height != 64 {
		s.SetInt("Width", i.Width).SetInt("Height", i.Height)
	}
	inv := nbt.NewList()
	if !n.held.Empty() {
		inv.Append(n.held.Save(9))
	}
	for i, a := range n.armor {
		if !a.Empty() {
			inv.Append(a.Save(100 + i))
		}
	}
	if t.Remove("OffHandItem"); !n.offHand.Empty() {
		t.SetTag("OffHandItem", n.offHand.Save(-1))
	}
	return t.SetTag("Skin", s).SetTag("Inventory", inv).SetInt("SelectedInventorySlot", 0).SetFloat("Watches", n.Watches).SetFloat("Health", 20)
}

// ---- floating text

// FloatingText is a text that floats in the air. It can have several lines.
type FloatingText struct{ body }

// SpawnText puts a text in the world. It's gone after a restart; see Keep. ViewEntity shows a player another text.
func (w *World) SpawnText(at Vec3, text string) *FloatingText {
	t := w.newText(at, text)
	if !w.spawn(t) {
		return nil
	}
	return t
}

func (w *World) newText(at Vec3, text string) *FloatingText {
	t := &FloatingText{w.newBody("minecraft:falling_block", "", Location{Pos: at}, 0, 0, 0, 0)}
	t.name, t.alwaysName, t.still, t.scale = text, true, true, 0.01
	return t
}

// Keep saves the text with the world.
func (t *FloatingText) Keep() { t.saveAs = "CoreLight:Text"; t.changed() }

func (t *FloatingText) Text() string { return t.name }

// SetText changes the text.
func (t *FloatingText) SetText(s string) {
	if s != t.name {
		t.SetNameTag(s)
	}
}

// SetMotion does nothing: a text stays where it is. Use Teleport.
func (t *FloatingText) SetMotion(Vec3) {}

func (t *FloatingText) metadata(proto int64) map[int64]types.MetadataProperty {
	m := t.body.metadata(proto)
	// It's a falling block of air, which nobody sees.
	m[types.EntityMetadataProperties_VARIANT] = types.NewIntMetadataProperty(int64(block.ForProtocol(int32(proto)).Network(block.Air())))
	return m
}

func (t *FloatingText) tick() { t.broadcast() }

func loadText(w *World, t *nbt.Compound, at Location) Entity {
	x := w.newText(at.Pos, t.GetString("CustomName"))
	x.saveAs = "CoreLight:Text"
	return x
}
