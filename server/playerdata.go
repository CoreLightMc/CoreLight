package server

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"apex/nbt"
	"apex/network"
)

// playerData is a player's file in the folder players. It has PocketMine's format, so its files can be used as well, and
// what the software doesn't know (yet) stays in it.
type playerData struct {
	path string
	tag  *nbt.Compound
	new  bool
}

func loadPlayerData(dir, name string) (*playerData, error) {
	if !network.ValidName(name) { // it's part of a path
		return nil, fmt.Errorf("invalid name %q", name)
	}
	d := &playerData{path: filepath.Join(dir, "players", strings.ToLower(name)+".dat")}
	raw, err := os.ReadFile(d.path)
	if errors.Is(err, os.ErrNotExist) {
		d.tag, d.new = &nbt.Compound{}, true
		return d, nil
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
	d.tag, _, err = nbt.ReadCompound(b, nbt.BigEndian)
	return d, err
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

func (d *playerData) set(p *Player) {
	l := p.loc
	d.tag.SetTag("Pos", nbt.NewList(nbt.Double(l.Pos.X), nbt.Double(l.Pos.Y), nbt.Double(l.Pos.Z)))
	d.tag.SetTag("Rotation", nbt.NewList(nbt.Float(l.Yaw), nbt.Float(l.Pitch)))
	d.tag.SetString("Level", l.World.Name())
	d.tag.SetInt("playerGameType", int64(p.mode))
	now := time.Now().UnixMilli()
	if d.tag.GetLong("firstPlayed") == 0 {
		d.tag.SetLong("firstPlayed", now)
	}
	d.tag.SetLong("lastPlayed", now)
}

func (d *playerData) save() error {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	z.Write(nbt.Append(nil, d.tag, nbt.BigEndian))
	if err := z.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(d.path), 0o755); err != nil {
		return err
	}
	return writeFile(d.path, buf.Bytes())
}
