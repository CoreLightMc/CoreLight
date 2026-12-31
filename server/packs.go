package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	protocol "github.com/CoreLightMc/BedrockProtocol"
	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

const packPiece = 256 << 10

type pack struct {
	id      uuid.UUID
	version string
	key     string
	hash    string
	data    []byte
}

// packs are the resource packs in the folder resource_packs. An encrypted pack has its key next to it:
// Pack.zip and Pack.zip.key.
type packs struct {
	list  []*pack // the first has the highest priority
	force bool
}

func loadPacks(dir string) (*packs, error) {
	conf := struct {
		Force bool     `yaml:"force_resources"`
		Stack []string `yaml:"resource_stack"`
	}{}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	file := filepath.Join(dir, "resource_packs.yml")
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		b = []byte("# Whether players must accept the packs to join.\nforce_resources: false\n# The packs to use, the most important first, for example:\n# resource_stack:\n#   - Textures.zip\nresource_stack: []\n")
		err = os.WriteFile(file, b, 0o644)
	}
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(b, &conf); err != nil {
		return nil, fmt.Errorf("resource_packs.yml: %w", err)
	}
	ps := &packs{force: conf.Force}
	for _, name := range conf.Stack {
		p, err := loadPack(filepath.Join(dir, filepath.Base(name)))
		if err != nil {
			return nil, fmt.Errorf("resource pack %s: %w", name, err)
		}
		if slices.ContainsFunc(ps.list, func(o *pack) bool { return o.id == p.id }) {
			return nil, fmt.Errorf("resource pack %s has the same ID as another one", name)
		}
		ps.list = append(ps.list, p)
	}
	return ps, nil
}

func loadPack(path string) (*pack, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p, err := readPack(data)
	if err != nil {
		return nil, err
	}
	if key, err := os.ReadFile(path + ".key"); err == nil {
		if p.key = strings.TrimSpace(string(key)); len(p.key) != 32 {
			return nil, errors.New("the key must have 32 characters")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return p, nil
}

func readPack(data []byte) (*pack, error) {
	h := sha256.Sum256(data)
	p := &pack{data: data, hash: string(h[:])}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	// The manifest isn't always at the top. The one with the shortest path is the pack's.
	var manifest *zip.File
	for _, f := range z.File {
		if n := strings.ReplaceAll(f.Name, "\\", "/"); (n == "manifest.json" || strings.HasSuffix(n, "/manifest.json")) && (manifest == nil || len(f.Name) < len(manifest.Name)) {
			manifest = f
		}
	}
	if manifest == nil {
		return nil, errors.New("there is no manifest.json")
	}
	r, err := manifest.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		return nil, err
	}
	var m struct {
		Header struct {
			UUID    string
			Version any
		}
	}
	if err := json.Unmarshal(withoutComments(b), &m); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	if p.id, err = uuid.Parse(m.Header.UUID); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	switch v := m.Header.Version.(type) {
	case string:
		p.version = v
	case []any:
		parts := make([]string, len(v))
		for i, n := range v {
			parts[i] = fmt.Sprint(n)
		}
		p.version = strings.Join(parts, ".")
	default:
		return nil, errors.New("manifest.json has no version")
	}
	return p, nil
}

// withoutComments removes // and /* */ comments, which many packs have in their JSON files, and a byte order mark.
func withoutComments(b []byte) []byte {
	b = []byte(strings.TrimPrefix(string(b), "\ufeff"))
	out := make([]byte, 0, len(b))
	inString := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case inString:
			if c == '\\' && i+1 < len(b) {
				out = append(out, c)
				i++
				c = b[i]
			} else if c == '"' {
				inString = false
			}
		case c == '"':
			inString = true
		case c == '/' && i+1 < len(b) && b[i+1] == '/':
			for i < len(b) && b[i] != '\n' {
				i++
			}
			i-- // the line break stays
			continue
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			end := strings.Index(string(b[i+2:]), "*/")
			if end < 0 {
				return out
			}
			i += end + 3
			continue
		}
		out = append(out, c)
	}
	return out
}

func (ps *packs) info() packet.Packet {
	var entries []*types.ResourcePackInfoEntry
	for _, p := range ps.list {
		entries = append(entries, types.NewResourcePackInfoEntry(p.id, p.version, int64(len(p.data)), p.key, "", p.id.String(), false, false, false, ""))
	}
	return packet.ResourcePacksInfoPacket_Create(entries, nil, ps.force && len(ps.list) > 0, false, false, false, nil, uuid.Nil, "", false)
}

func (ps *packs) find(id string) *pack {
	id, _, _ = strings.Cut(strings.ToLower(id), "_") // the client may add the version
	for _, p := range ps.list {
		if p.id.String() == id {
			return p
		}
	}
	return nil
}

// educationPacks belong to the game itself. Education blocks and items have no textures without them.
var educationPacks = [][2]string{
	{"b41c2785-c512-4a49-af56-3a87afd47c57", "1.21.30"}, {"a4df0cb3-17be-4163-88d7-fcf7002b935d", "1.21.20"},
	{"d19adffe-a2e1-4b02-8436-ca4583368c89", "1.21.10"}, {"85d5603d-2824-4b21-8044-34f441f4fce1", "1.21.0"},
	{"e977cd13-0a11-4618-96fb-03dfe9c43608", "1.20.60"}, {"0674721c-a0aa-41a1-9ba8-1ed33ea3e7ed", "1.20.50"},
	{"0fba4063-dba1-4281-9b89-ff9390653530", "1.0.0"},
}

func (ps *packs) stack() packet.Packet {
	var entries []*types.ResourcePackStackEntry
	for _, p := range ps.list {
		entries = append(entries, types.NewResourcePackStackEntry(p.id.String(), p.version, ""))
	}
	for _, e := range educationPacks {
		entries = append(entries, types.NewResourcePackStackEntry(e[0], e[1], ""))
	}
	return packet.ResourcePackStackPacket_Create(entries, nil, false, protocol.MINECRAFT_VERSION_NETWORK, experiments(), types.EditorPackType_NONE)
}

// experiments are parts of the game that are switched on for custom items and blocks.
func experiments() *types.Experiments {
	if hasCustoms() {
		return types.NewExperiments(map[string]bool{"data_driven_items": true}, true)
	}
	return types.NewExperiments(map[string]bool{}, false)
}

// packDownload sends packs to one player, one piece at a time so that the connection isn't flooded.
type packDownload struct {
	offered, stacked, busy bool
	queue                  []piece
	sent                   map[piece]bool
}

type piece struct {
	pack  *pack
	index int64
}

func (p *Player) packResponse(pk *packet.ResourcePackClientResponsePacket) {
	d, ps := &p.packWork, p.s.packs
	switch pk.Status {
	case types.ResourcePackClientResponseStatus_REFUSED:
		p.Disconnect("You must accept resource packs to join this server.")
	case types.ResourcePackClientResponseStatus_SEND_PACKS:
		if d.offered || d.stacked || len(pk.PackIds) > len(ps.list) {
			p.Disconnect("Error downloading resource packs")
			return
		}
		d.offered = true
		for _, id := range pk.PackIds {
			k := ps.find(id)
			if k == nil {
				p.Disconnect("Error downloading resource packs")
				return
			}
			size := int64(len(k.data))
			p.Send(packet.ResourcePackDataInfoPacket_Create(k.id.String(), packPiece, (size+packPiece-1)/packPiece, size, k.hash, false, types.ResourcePackType_RESOURCES))
		}
	case types.ResourcePackClientResponseStatus_HAVE_ALL_PACKS:
		if !d.stacked {
			d.stacked = true
			p.Send(ps.stack())
		}
	case types.ResourcePackClientResponseStatus_COMPLETED:
		if d.stacked {
			p.spawn()
		}
	}
}

func (d *packDownload) request(p *Player, pk *packet.ResourcePackChunkRequestPacket) {
	k := p.s.packs.find(pk.PackId)
	if k == nil || pk.ChunkIndex < 0 || pk.ChunkIndex > int64(len(k.data))/packPiece || pk.ChunkIndex*packPiece >= int64(len(k.data)) || d.sent[piece{k, pk.ChunkIndex}] {
		p.Disconnect("Error downloading resource packs")
		return
	}
	if d.sent == nil {
		d.sent = map[piece]bool{}
	}
	d.sent[piece{k, pk.ChunkIndex}] = true
	d.queue = append(d.queue, piece{k, pk.ChunkIndex})
	d.next(p)
}

func (d *packDownload) next(p *Player) {
	if d.busy || len(d.queue) == 0 || p.closed.Load() {
		return
	}
	d.busy = true
	n := d.queue[0]
	d.queue = d.queue[1:]
	off := n.index * packPiece
	data := n.pack.data[off:min(int64(len(n.pack.data)), off+packPiece)]
	b, err := packetBatch(p, packet.ResourcePackChunkDataPacket_Create(n.pack.id.String(), n.index, off, string(data)))
	if err != nil {
		p.s.Log.Error("resource pack couldn't be sent", "err", err)
		p.Disconnect("Error downloading resource packs")
		return
	}
	p.conn.SendBatch(b, func() { p.Do(func() { d.busy = false; d.next(p) }) })
}
