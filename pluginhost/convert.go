package pluginhost

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"corelight/block"
	"corelight/effect"
	"corelight/item"
	"corelight/server"
	"corelight/world"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// ---- items

// tagsTag is where plugins write on items.
const tagsTag = "corelight:tags"

func (c *call) toItem(s item.Stack) wireItem {
	if s.Empty() {
		return wireItem{}
	}
	v := wireItem{Name: s.Name, Count: s.Count, Meta: s.Meta}
	if s.IsBlock {
		v.Block = &s.Block
	}
	if s.NBT.Len() == 0 {
		return v
	}
	v.Damage, v.CustomName, v.Lore, v.Enchantments, v.Unbreakable = s.Damage(), s.CustomName(), s.Lore(), s.Enchantments(), s.Unbreakable()
	if t := s.NBT.GetCompoundTag(tagsTag); t.Len() > 0 {
		for _, k := range slices.Sorted(slices.Values(t.Keys())) {
			if text, ok := t.Get(k).(nbt.String); ok {
				v.Tags = append(v.Tags, wireTag{k, string(text)})
			}
		}
	}
	rest := s.NBT.Clone()
	rest.Remove(tagsTag, "Damage", "ench", "Unbreakable")
	if d := rest.GetCompoundTag("display"); d != nil {
		if d.Remove("Name", "Lore"); d.Len() == 0 {
			rest.Remove("display")
		}
	}
	if rest.Len() > 0 {
		v.Data = nbt.Write(rest, nbt.LittleEndian)
	}
	return v
}

const mostItems = 1 << 15

func (c *call) fromItem(v wireItem) item.Stack {
	if c.failed() || v.Count == 0 || v.Name == "" {
		return item.Stack{}
	}
	if v.Count < 0 || v.Count > mostItems {
		c.failf("there can't be %d items in a slot", v.Count)
		return item.Stack{}
	}
	s, ok := item.New(v.Name, v.Count)
	if !ok {
		c.failf("there is no item %q", v.Name)
		return item.Stack{}
	}
	if s.Meta = v.Meta; v.Meta < 0 || v.Meta > 1<<15-1 {
		c.failf("an item can't have the value %d", v.Meta)
		return item.Stack{}
	}
	if s.IsBlock && v.Block != nil && v.Block.Is(s.Block) {
		s.Block = *v.Block
	}
	if len(v.Data) > 0 {
		t, _, err := nbt.ReadCompound(v.Data, nbt.LittleEndian)
		if err != nil {
			c.failf("the data of the item %s is broken: %w", v.Name, err)
			return item.Stack{}
		}
		s.NBT = t
	}
	if v.Damage > 0 {
		s = s.WithDamage(v.Damage)
	}
	if v.CustomName != "" {
		s = s.WithCustomName(v.CustomName)
	}
	if len(v.Lore) > 0 {
		s = s.WithLore(v.Lore...)
	}
	for _, e := range v.Enchantments {
		if e.ID < 0 || e.ID > 1<<15-1 || e.Level < 0 || e.Level > 1<<15-1 {
			c.failf("there is no enchantment %d of level %d", e.ID, e.Level)
			return item.Stack{}
		}
		s = s.WithEnchantment(e.ID, e.Level)
	}
	if v.Unbreakable {
		s = s.WithTag("Unbreakable", nbt.Byte(1))
	}
	if len(v.Tags) > 0 {
		t := nbt.NewCompound()
		for _, tag := range v.Tags {
			t.SetString(tag.Key, tag.Value)
		}
		s = s.WithTag(tagsTag, t)
	}
	return s
}

func (c *call) toEnchantment(v item.EnchantmentLevel) wireEnchantment {
	return wireEnchantment{v.ID, v.Level}
}
func (c *call) fromEnchantment(v wireEnchantment) item.EnchantmentLevel {
	return item.EnchantmentLevel{ID: v.Id, Level: v.Level}
}

func (c *call) toEffect(v effect.Effect) wireEffect {
	return wireEffect{int(v.Type), v.Duration, v.Amplifier, v.Hidden, v.Ambient}
}

func (c *call) fromEffect(v wireEffect) effect.Effect {
	if v.Amplifier < 0 || v.Amplifier > 255 {
		c.failf("an effect can't have the amplifier %d", v.Amplifier)
	}
	return effect.Effect{Type: effect.Type(v.Kind), Duration: v.Ticks, Amplifier: v.Amplifier, Hidden: v.Hidden, Ambient: v.Ambient}
}

func (c *call) parseItem(text string, count int) (item.Stack, bool) {
	s, err := item.Parse(text, count)
	return s, err == nil && count > 0
}

func (c *call) itemOf(b block.ID, count int) (item.Stack, bool) {
	s := item.OfBlock(b, count)
	return s, !s.Empty()
}

func (c *call) itemInfo(s item.Stack) wireItemInfo {
	kind, level := s.Tool()
	v := wireItemInfo{Title: block.TitleOf(s.Name), Max: s.MaxCount(), AttackDamage: s.AttackDamage(), ArmorPoints: s.ArmorPoints(), Durability: s.Durability(),
		FuelTicks: s.FuelTime(), Tool: toTool(kind), Level: level}
	if custom := s.Custom(); custom != nil && custom.Title != "" {
		v.Title = custom.Title
	}
	if b, ok := s.Places(); ok {
		v.Places = &b
	}
	return v
}

func (c *call) enchantment(name string) (int, bool) {
	id, _, ok := item.ParseEnchantment(name)
	return id, ok
}

func (c *call) effectNamed(name string) (int, bool) {
	t, ok := effect.Parse(name)
	return int(t), ok
}

// ---- blocks

func propertyText(t nbt.Tag) string {
	switch t := t.(type) {
	case nbt.Byte:
		return strconv.FormatBool(t != 0)
	case nbt.String:
		return string(t)
	}
	n, _ := nbt.Number(t)
	return strconv.FormatInt(n, 10)
}

// blockState writes a block as people read it, and as parseBlock reads it.
func (c *call) blockState(b block.ID) string {
	d := b.Data()
	if len(d.States) == 0 {
		return d.Name
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(d.States)) {
		parts = append(parts, k+"="+propertyText(d.States[k]))
	}
	return d.Name + "[" + strings.Join(parts, ",") + "]"
}

func (c *call) parseBlock(text string) (block.ID, bool) {
	name, states, has := strings.Cut(strings.ToLower(strings.TrimSpace(text)), "[")
	if !strings.Contains(name, ":") {
		name = "minecraft:" + name
	}
	t, ok := block.Lookup(name)
	if !ok || len(t.States) == 0 {
		return 0, false
	}
	b := block.Of(name)
	if !has {
		return b, true
	}
	states, ok = strings.CutSuffix(states, "]")
	for _, p := range strings.Split(states, ",") {
		if strings.TrimSpace(p) == "" {
			continue
		}
		k, v, cut := strings.Cut(p, "=")
		if !ok || !cut {
			return 0, false
		}
		if b, ok = c.blockWith(b, strings.Trim(k, ` "`), strings.Trim(v, ` "`)); !ok {
			return 0, false
		}
	}
	return b, true
}

func (c *call) blockProperty(b block.ID, name string) (string, bool) {
	t := b.Property(name)
	if t == nil {
		return "", false
	}
	return propertyText(t), true
}

func (c *call) blockWith(b block.ID, name, value string) (block.ID, bool) {
	var t nbt.Tag
	switch old := b.Property(name).(type) {
	case nil:
		return 0, false
	case nbt.String:
		t = nbt.String(value)
	case nbt.Byte:
		switch value {
		case "true", "1":
			t = nbt.Byte(1)
		case "false", "0":
			t = nbt.Byte(0)
		default:
			return 0, false
		}
	default:
		n, err := strconv.ParseInt(value, 10, 32)
		if err != nil {
			return 0, false
		}
		if t = nbt.Int(n); old.Type() != t.Type() {
			return 0, false
		}
	}
	out := b.With(name, t)
	return out, nbt.Equal(out.Property(name), t)
}

// The tools of the server are bits of a set.
var tools = []block.Tool{block.Hand, block.Sword, block.Pickaxe, block.Axe, block.Shovel, block.Hoe, block.Shears}

func toTool(t block.Tool) int { return max(0, slices.Index(tools, t)) }

// ---- custom items and blocks

func texture(t wireTexture) block.Texture { return block.Texture{Name: t.Name, Image: t.Image} }

func textures(list []wireNamedTexture) map[string]block.Texture {
	if len(list) == 0 {
		return nil
	}
	out := map[string]block.Texture{}
	for _, t := range list {
		out[t.On] = texture(t.Texture)
	}
	return out
}

func (c *call) customItem(v wireCustomItem) item.Custom {
	out := item.Custom{Name: v.Name, Title: v.Title, Texture: texture(v.Texture), Max: v.Max, Category: v.Category, Group: v.Group, NotInMenu: v.NotInMenu,
		Glint: v.Glint, Held: v.Held, OffHand: v.OffHand, Tool: tools[v.Tool], Level: v.Level, Speed: v.Speed, Damage: v.Damage, Durability: v.Durability,
		Enchantability: v.Enchantability, Repair: v.Repair, Cooldown: int64(v.Cooldown), Fuel: v.Fuel}
	if a := v.Armor; a != nil {
		out.Armor = &item.Armor{Slot: a.Slot, Points: a.Points, Worn: a.Worn}
	}
	if f := v.Food; f != nil {
		out.Food = &item.Food{Hunger: f.Hunger, Saturation: f.Saturation, Always: f.Always, Drink: f.Drink, Ticks: f.Ticks, Leaves: f.Leaves, Gives: f.Effects}
	}
	return out
}

func (c *call) customBlock(v wireCustomBlock) block.Custom {
	out := block.Custom{Name: v.Name, Title: v.Title, Texture: texture(v.Texture), Textures: textures(v.Textures), Render: []block.Render{block.Opaque, block.Cutout, block.Blend}[v.Render],
		Model: v.Model, Geometry: v.Geometry, WalkThrough: v.WalkThrough, SeeThrough: v.SeeThrough, Turns: v.Turns, Hardness: v.Hardness, BlastResistance: v.BlastResistance,
		Tool: tools[v.Tool], Level: v.Level, NoDrops: v.NoDrops, Light: v.Light, Friction: v.Friction, Burns: v.Burns, Sound: v.Sound, Category: v.Category, Group: v.Group,
		NotInMenu: v.NotInMenu}
	for _, l := range v.Looks {
		out.Looks = append(out.Looks, block.Look{Texture: texture(l.Texture), Textures: textures(l.Textures), Geometry: l.Geometry, Light: l.Light})
	}
	if s := v.Shape; s != nil {
		out.Box = &block.Box{From: [3]float64{s.From.X, s.From.Y, s.From.Z}, To: [3]float64{s.To.X, s.To.Y, s.To.Z}}
	}
	for _, d := range v.Drops {
		out.Drops = append(out.Drops, block.Drop{Item: d.Item, Min: d.Min, Max: d.Max})
	}
	return out
}

func recipe(v wireRecipe) *item.Recipe {
	r := &item.Recipe{Station: v.Station, Width: v.Width, Output: v.Output}
	for _, i := range v.Input {
		r.Input = append(r.Input, item.Ingredient{Name: i.Name, Meta: i.Meta, Tag: i.Tag})
	}
	return r
}

// ---- small things

func first[A, B any](a A, _ B) A { return a }

func (c *call) sender(s server.CommandSender) wireSender {
	p, _ := s.(*server.Player)
	return wireSender{p}
}

const (
	messageMark = "{message}"
	nameMark    = "{name}"
)

func (c *call) chatFormat(e *server.PlayerChatEvent) string {
	if e.Format == nil {
		return nameMark + ": " + messageMark
	}
	return e.Format(e.Player, messageMark)
}

func (c *call) setChatFormat(e *server.PlayerChatEvent, format string) {
	e.Format = func(p *server.Player, message string) string {
		// The message goes in last and only once, or else players could write {name} themselves.
		before, after, ok := strings.Cut(strings.ReplaceAll(format, nameMark, p.DisplayName()), messageMark)
		if !ok {
			return before
		}
		return before + message + after
	}
}

func (c *call) slotChanges(list []server.SlotChange) (out []wireSlotChange) {
	for _, s := range list {
		out = append(out, wireSlotChange{s.Inventory, s.Slot, s.Before, s.After})
	}
	return out
}

func (c *call) blockHit(h *server.BlockHit) *wireBlockHit {
	if h == nil {
		return nil
	}
	return &wireBlockHit{h.Pos, h.ID, h.Face, h.At}
}

func (c *call) worldLoad(w *server.World) wireWorldLoad {
	s := w.Stats()
	return wireWorldLoad{s.TPS, s.Load, float64(s.Tick.Microseconds()) / 1000, float64(s.SlowestTick.Microseconds()) / 1000}
}

func (c *call) packs() (out []wirePackInfo) {
	for _, p := range c.server().ResourcePacks() {
		out = append(out, wirePackInfo{p.ID, p.Version, p.Size})
	}
	return out
}

// line makes a text from a plugin safe for the log.
func line(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "?")
	}
	return s
}

func field(f wireFormField) (server.Field, error) {
	switch f.Kind {
	case 0:
		return server.Label{Text: f.Text}, nil
	case 1:
		return server.Input{Text: f.Text, Hint: f.Hint, Default: f.DefaultText}, nil
	case 2:
		return server.Toggle{Text: f.Text, Default: f.DefaultOn}, nil
	case 3:
		return server.Slider{Text: f.Text, Min: f.Min, Max: f.Max, Step: f.Step, Default: f.DefaultNumber}, nil
	}
	if len(f.Options) == 0 || f.DefaultOption < 0 || f.DefaultOption >= len(f.Options) {
		text, _ := json.Marshal(f.Text)
		return nil, fmt.Errorf("the field %s has no options, or its default isn't one of them", text)
	}
	if f.Kind == 4 {
		return server.Dropdown{Text: f.Text, Options: f.Options, Default: f.DefaultOption}, nil
	}
	return server.StepSlider{Text: f.Text, Options: f.Options, Default: f.DefaultOption}, nil
}

func (c *call) blockList(m map[world.BlockPos]block.ID) []wireBlockChange {
	out := make([]wireBlockChange, 0, len(m))
	for p, b := range m {
		out = append(out, wireBlockChange{p, b})
	}
	return out
}
