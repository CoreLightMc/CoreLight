package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"corelight/block"
	"corelight/item"

	"github.com/google/uuid"
)

// customPackFile is where the resource pack for custom items and blocks is written, for those who have to put it
// somewhere else, such as into a proxy.
const customPackFile = "custom_pack.zip"

// customPack makes a resource pack of the pictures, models and names that custom blocks and items came with. It returns
// nil if there are none. The same content always gives the same pack, so that players needn't download it again.
func customPack() ([]byte, error) {
	files := map[string][]byte{}
	put := func(name string, v any) {
		b, err := json.MarshalIndent(v, "", "\t")
		if err != nil {
			panic(err)
		}
		files[name] = b
	}
	type texture struct {
		Textures string `json:"textures"`
	}
	terrain, icons, sounds := map[string]texture{}, map[string]texture{}, map[string]any{}
	var names []string
	for _, t := range block.Customs() {
		c := t.Custom()
		names = append(names, fmt.Sprintf("tile.%s.name=%s", c.Name, c.Title))
		for key, png := range c.Pictures() {
			files["textures/blocks/"+key+".png"] = png
			terrain[key] = texture{"textures/blocks/" + key}
		}
		if len(c.Model) > 0 {
			files["models/blocks/"+strings.NewReplacer(":", "_", "/", "_").Replace(c.Name)+".geo.json"] = c.Model
		}
		if c.Sound != "" {
			sounds[c.Name] = map[string]string{"sound": c.Sound}
		}
	}
	for _, c := range item.Customs() {
		if key := c.Texture.Key(c.Name, ""); len(c.Texture.Image) > 0 {
			files["textures/items/"+key+".png"] = c.Texture.Image
			icons[key] = texture{"textures/items/" + key}
		}
		if c.Armor != nil && len(c.Armor.Worn) > 0 {
			key := "corelight_" + strings.NewReplacer(":", "_", "/", "_", ".", "_").Replace(c.Name)
			files["textures/models/armor/"+key+".png"] = c.Armor.Worn
			part := [...]string{"helmet", "chestplate", "leggings", "boots"}[c.Armor.Slot]
			layer := [...]string{"helmet", "chest", "leg", "boot"}[c.Armor.Slot]
			put("attachables/"+key+".json", map[string]any{"format_version": "1.8.0", "minecraft:attachable": map[string]any{"description": map[string]any{
				"identifier":         c.Name,
				"materials":          map[string]string{"default": "armor", "enchanted": "armor_enchanted"},
				"textures":           map[string]string{"default": "textures/models/armor/" + key, "enchanted": "textures/misc/enchanted_item_glint"},
				"geometry":           map[string]string{"default": "geometry.humanoid.armor." + part},
				"scripts":            map[string]string{"parent_setup": "variable." + layer + "_layer_visible = 0.0;"},
				"render_controllers": []string{"controller.render.armor"},
			}}})
		}
	}
	if len(files) == 0 && len(names) == 0 {
		return nil, nil
	}
	if len(terrain) > 0 {
		put("textures/terrain_texture.json", map[string]any{"resource_pack_name": "corelight", "texture_name": "atlas.terrain", "padding": 8, "num_mip_levels": 4, "texture_data": terrain})
	}
	if len(icons) > 0 {
		put("textures/item_texture.json", map[string]any{"resource_pack_name": "corelight", "texture_name": "atlas.items", "texture_data": icons})
	}
	if len(sounds) > 0 {
		sounds["format_version"] = []int{1, 1, 0}
		put("blocks.json", sounds)
	}
	if len(names) > 0 {
		sort.Strings(names)
		files["texts/en_US.lang"] = []byte(strings.Join(names, "\n") + "\n")
		put("texts/languages.json", []string{"en_US"})
	}

	list := sorted(files)
	var content bytes.Buffer
	for _, n := range list {
		fmt.Fprintf(&content, "%s\n%d\n", n, len(files[n]))
		content.Write(files[n])
	}
	id := uuid.NewSHA1(uuid.NameSpaceOID, content.Bytes())
	put("manifest.json", map[string]any{"format_version": 2,
		"header":  map[string]any{"name": "Custom items and blocks", "description": "Made by " + Name, "uuid": id, "version": []int{1, 0, 0}, "min_engine_version": []int{1, 20, 0}},
		"modules": []any{map[string]any{"type": "resources", "uuid": uuid.NewSHA1(id, []byte("resources")), "version": []int{1, 0, 0}}}})

	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, n := range append([]string{"manifest.json"}, list...) {
		w, err := z.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Deflate, Modified: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return nil, err
		}
		if _, err = w.Write(files[n]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// addCustomPack offers the pack to the players, under the ones in the folder resource_packs.
func (s *Server) addCustomPack(path string) error {
	data, err := customPack()
	if err != nil || data == nil {
		return err
	}
	file := filepath.Join(path, customPackFile)
	if old, err := os.ReadFile(file); err != nil || !bytes.Equal(old, data) {
		if err := os.WriteFile(file, data, 0o644); err != nil {
			return err
		}
	}
	p, err := loadPack(file)
	if err != nil {
		return fmt.Errorf("%s: %w", customPackFile, err)
	}
	s.packs.list = append(s.packs.list, p)
	return nil
}

// hasCustoms tells whether there are custom blocks or items. The client only draws them with an experiment switched on.
func hasCustoms() bool { return len(block.Customs())+len(item.Customs()) > 0 }
