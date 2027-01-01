package server

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"corelight/effect"
	"corelight/item"
	"corelight/network"

	"github.com/CoreLightMc/BedrockProtocol/nbt"
)

// playerData is a player's file in the folder players. It preserves unknown fields in imported files.
type playerData struct {
	path string
	tag  *nbt.Compound
	new  bool
	lost *nbt.List // see lostItems
}

func playerPath(dir, name string) (string, error) {
	if !network.ValidName(name) { // it's part of a path
		return "", fmt.Errorf("invalid name %q", name)
	}
	return filepath.Join(dir, "players", strings.ToLower(name)+".dat"), nil
}

func loadPlayerData(dir, name string) (*playerData, error) {
	path, err := playerPath(dir, name)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &playerData{path: path, tag: &nbt.Compound{}, new: true}, nil
	}
	if err != nil {
		return nil, err
	}
	z, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(z, 64<<20))
	if err != nil {
		return nil, err
	}
	return parsePlayer(path, b)
}

func parsePlayer(path string, b []byte) (*playerData, error) {
	t, _, err := nbt.ReadCompound(b, nbt.BigEndian)
	if err != nil {
		return nil, err
	}
	renameOld(t)
	return &playerData{path: path, tag: t}, nil
}

func (d *playerData) world() string { return d.tag.GetString("Level") }

func (d *playerData) gameMode() (GameMode, bool) {
	switch d.tag.GetInt("playerGameType", -1) {
	case 0:
		return Survival, true
	case 1:
		return Creative, true
	case 2:
		return Adventure, true
	case 3, 6:
		return Spectator, true
	}
	return 0, false
}

func (d *playerData) location(w *World) Location {
	pos, rot := d.tag.GetListTag("Pos"), d.tag.GetListTag("Rotation")
	if pos == nil || len(pos.Values) != 3 {
		return w.SafeSpawn()
	}
	at := func(l *nbt.List, i int) float64 {
		if l == nil || i >= len(l.Values) {
			return 0
		}
		switch v := l.Values[i].(type) {
		case nbt.Double:
			return float64(v)
		case nbt.Float:
			return float64(v)
		}
		return 0
	}
	l := Location{World: w, Pos: Vec3{X: at(pos, 0), Y: at(pos, 1), Z: at(pos, 2)}, Yaw: at(rot, 0), Pitch: at(rot, 1)}
	if !finite(l.Pos.X, l.Pos.Y, l.Pos.Z, l.Yaw, l.Pitch) {
		return w.SafeSpawn()
	}
	return l
}

// lostItems keeps items that couldn't be read or had no room, so that a later version of the software can bring them back.
const lostItems = "CoreLightUnknownItems"

// loadItems fills the player's inventories. In the list "Inventory" the slots count from 9, and armour from 100.
func (d *playerData) loadItems(p *Player) {
	lost := nbt.NewList()
	read := func(v nbt.Tag, put func(s item.Stack, slot int)) {
		c, ok := v.(*nbt.Compound)
		if !ok {
			return
		}
		s, slot, err := item.Load(c)
		if err != nil {
			p.s.Log.Warn("an item of a player can't be read; it's kept in the file", "player", p.Name(), "err", err)
			lost.Append(c)
			return
		}
		if !s.Empty() {
			put(s, slot)
		}
	}
	add := func(s item.Stack) {
		for _, s := range p.inv.Add(s) {
			lost.Append(s.Save(-1)) // no room now, perhaps next time
		}
	}
	into := func(inv *Inventory, slot int, s item.Stack) {
		if slot < 0 || slot >= inv.Size() || !inv.Item(slot).Empty() {
			add(s)
			return
		}
		inv.SetItem(slot, s)
	}
	each := func(name string, put func(s item.Stack, slot int)) {
		if l := d.tag.GetListTag(name); l != nil {
			for _, v := range l.Values {
				read(v, put)
			}
		}
	}
	each("Inventory", func(s item.Stack, slot int) {
		switch {
		case slot >= 100 && slot < 104:
			into(p.armor, slot-100, s)
		case slot >= 9 && slot < 9+p.inv.Size():
			into(p.inv, slot-9, s)
		}
	})
	read(d.tag.Get("OffHandItem"), func(s item.Stack, _ int) { into(p.offHand, 0, s) })
	each("EnderChestInventory", func(s item.Stack, slot int) { into(p.enderChest, slot, s) })
	each(lostItems, func(s item.Stack, _ int) { add(s) })
	if h := d.tag.GetInt("SelectedInventorySlot"); h >= 0 && h < 9 {
		p.held = int(h)
	}
	d.lost = lost
	d.tag.Remove(lostItems)
	if lost.Len() > 0 {
		d.tag.SetTag(lostItems, lost)
	}
}

func (d *playerData) setItems(p *Player) {
	list := func(inv *Inventory, first int, l *nbt.List) *nbt.List {
		for i, s := range inv.Items() {
			if !s.Empty() {
				l.Append(s.Save(first + i))
			}
		}
		return l
	}
	d.tag.SetTag("Inventory", list(p.armor, 100, list(p.inv, 9, nbt.NewList())))
	d.tag.SetTag("EnderChestInventory", list(p.enderChest, 0, nbt.NewList()))
	d.tag.SetInt("SelectedInventorySlot", int64(p.held))
	d.tag.Remove("OffHandItem")
	if s := p.offHand.Item(0); !s.Empty() {
		d.tag.SetTag("OffHandItem", s.Save(-1))
	}
	d.setHands(p)
}

// loadLife reads health, hunger, experience and effects.
func (d *playerData) loadLife(p *Player) {
	t := d.tag
	number := func(name string, def, lo, hi float64) float64 {
		v := def
		switch n := t.Get(name).(type) {
		case nbt.Float:
			v = float64(n)
		case nbt.Double:
			v = float64(n)
		default:
			if i, ok := nbt.Number(n); ok {
				v = float64(i)
			}
		}
		if math.IsNaN(v) {
			return def
		}
		return math.Max(lo, math.Min(v, hi))
	}
	if l := t.GetListTag("ActiveEffects"); l != nil {
		for _, v := range l.Values {
			c, ok := v.(*nbt.Compound)
			if !ok {
				continue
			}
			e := effect.Effect{Type: effect.Type(c.GetByte("Id") & 255), Amplifier: int(c.GetByte("Amplifier") & 255), Duration: int(c.GetInt("Duration")),
				Ambient: c.GetByte("Ambient") != 0, Hidden: c.GetByte("ShowParticles", 1) == 0}
			if !e.Type.Known() || e.Duration <= 0 && e.Duration != effect.Forever {
				continue
			}
			p.effects[e.Type] = e
			if e.Type == effect.HealthBoost {
				p.maxHealth += float64(4 * e.Level())
			}
		}
	}
	p.food, p.foodTicks = int(number("foodLevel", 20, 0, 20)), int(number("foodTickTimer", 0, 0, 79))
	p.saturation, p.exhaustion = number("foodSaturationLevel", 20, 0, 20), number("foodExhaustionLevel", 0, 0, 4)
	p.level, p.progress = int(number("XpLevel", 0, 0, maxLevel)), number("XpP", 0, 0, 1)
	if p.enchantSeed = int32(t.GetInt("XpSeed")); p.enchantSeed == 0 {
		p.enchantSeed = int32(rand.Uint32())
	}
	p.air, p.fire = int(number("Air", fullAir, -20, fullAir)), int(number("Fire", 0, 0, 32767))
	p.absorption = number("AbsorptionAmount", 0, 0, math.MaxFloat32)
	health := "Health"
	if t.Has("HealF") {
		health = "HealF" // an old name
	}
	p.health = number(health, p.maxHealth, 0, p.maxHealth)
	if w := p.s.World(t.GetString("SpawnLevel")); w != nil && t.Has("SpawnX") {
		p.respawnAt = &Location{World: w, rest: t.GetByte("CoreLightSpawnBed") != 0, Pos: Vec3{X: number("SpawnX", 0, -3e7, 3e7) + 0.5, Y: number("SpawnY", 0, -3e7, 3e7), Z: number("SpawnZ", 0, -3e7, 3e7) + 0.5}}
	}
	if p.health <= 0 { // left the game on the death screen
		clear(p.effects)
		p.maxHealth, p.food, p.saturation, p.exhaustion, p.foodTicks = 20, 20, 20, 0, 0
		p.air, p.fire, p.absorption = fullAir, 0, 0
		p.health = p.maxHealth
		p.put(p.spawnPoint())
	}
}

func (d *playerData) setLife(p *Player) {
	t := d.tag
	t.Remove("HealF", "SpawnLevel", "SpawnX", "SpawnY", "SpawnZ", "CoreLightSpawnBed", "ActiveEffects")
	t.SetFloat("Health", p.health).SetFloat("AbsorptionAmount", p.absorption)
	t.SetShort("Air", int64(p.air)).SetShort("Fire", int64(min(p.fire, 32767)))
	t.SetInt("foodLevel", int64(p.food)).SetInt("foodTickTimer", int64(p.foodTicks))
	t.SetFloat("foodSaturationLevel", p.saturation).SetFloat("foodExhaustionLevel", p.exhaustion)
	t.SetInt("XpLevel", int64(p.level)).SetFloat("XpP", p.progress).SetInt("XpSeed", int64(p.enchantSeed))
	if l := p.respawnAt; l != nil && l.World != nil {
		b := l.Block()
		t.SetString("SpawnLevel", l.World.Name()).SetInt("SpawnX", int64(b.X)).SetInt("SpawnY", int64(b.Y)).SetInt("SpawnZ", int64(b.Z))
		if l.rest {
			t.SetByte("CoreLightSpawnBed", 1)
		}
	}
	if len(p.effects) > 0 {
		l := nbt.NewList()
		bit := func(b bool) int64 {
			if b {
				return 1
			}
			return 0
		}
		for _, e := range p.Effects() {
			l.Append(nbt.NewCompound().SetByte("Id", int64(e.Type)).SetByte("Amplifier", int64(int8(e.Amplifier))).SetInt("Duration", int64(e.Duration)).
				SetByte("Ambient", bit(e.Ambient)).SetByte("ShowParticles", bit(!e.Hidden)))
		}
		t.SetTag("ActiveEffects", l)
	}
}

func (d *playerData) set(p *Player) {
	d.setItems(p)
	d.setLife(p)
	l := p.loc
	d.tag.SetTag("Pos", nbt.NewList(nbt.Double(l.Pos.X), nbt.Double(l.Pos.Y), nbt.Double(l.Pos.Z)))
	d.tag.SetTag("Rotation", nbt.NewList(nbt.Float(l.Yaw), nbt.Float(l.Pitch)))
	d.tag.SetString("Level", l.World.Name())
	d.tag.SetInt("playerGameType", int64(p.mode))
	d.tag.SetLong(savedTag, max(time.Now().UnixNano(), d.tag.GetLong(savedTag)+1))
	now := time.Now().UnixMilli()
	if d.tag.GetLong("firstPlayed") == 0 {
		d.tag.SetLong("firstPlayed", now)
	}
	d.tag.SetLong("lastPlayed", now)
}

func (d *playerData) encode() []byte { return nbt.Append(nil, d.tag, nbt.BigEndian) }

func (d *playerData) save() error { return writePlayer(d.path, d.encode()) }

func writePlayer(path string, b []byte) error {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	z.Write(b)
	if err := z.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeSafe(path, buf.Bytes())
}

// writeSafe is writeFile that returns when the file is really on the disk, so that not even a power failure leaves half of it.
func writeSafe(path string, b []byte) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if runtime.GOOS != "windows" { // the new name; Windows can't do that
		if d, err := os.Open(filepath.Dir(path)); err == nil {
			d.Sync()
			d.Close()
		}
	}
	return nil
}
