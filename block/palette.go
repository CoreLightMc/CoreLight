package block

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"sync"

	"corelight/gamedata"
	"corelight/nbt"
)

// Palette translates block IDs to the ones a version of the client uses.
type Palette struct {
	toNetwork []uint32
	toServer  []ID
	metas     []int
	idMeta    map[string]map[int]uint32
	fallback  uint32
	missing   int
	changed   map[uint32]StateData // those that this version calls something else
}

// LatestProtocol is the newest version of the game the data files are for.
const LatestProtocol = 2259

// dataVersions says from which protocol on each palette file is used, newest first.
var dataVersions = []struct {
	protocol int32
	suffix   string
}{
	{2259, ""}, {2225, "-1.26.60"}, {2193, "-1.26.50"}, {2167, "-1.26.40"}, {1001, "-1.26.30"},
	{975, "-1.26.20"}, {944, "-1.26.10"}, {844, "-1.26.0"}, {827, "-1.21.100"}, {800, "-1.21.93"},
	{786, "-1.21.70"}, {776, "-1.21.60"}, {766, "-1.21.50"}, {748, "-1.21.40"}, {729, "-1.21.30"},
	{712, "-1.21.20"}, {685, "-1.21.2"}, {671, "-1.20.80"}, {662, "-1.20.70"}, {649, "-1.20.60"},
	{630, "-1.20.50"}, {622, "-1.20.40"}, {618, "-1.20.30"}, {594, "-1.20.10"}, {589, "-1.20.0"},
}

var palettes sync.Map // suffix -> func() *Palette

// ForProtocol returns the palette of a client version. It's built once, when first needed.
func ForProtocol(protocol int32) *Palette {
	for _, v := range dataVersions {
		if protocol >= v.protocol {
			f, ok := palettes.Load(v.suffix)
			if !ok {
				f, _ = palettes.LoadOrStore(v.suffix, sync.OnceValue(func() *Palette { return newPalette(v.suffix) }))
			}
			return f.(func() *Palette)()
		}
	}
	panic(fmt.Sprintf("no block palette for protocol %d", protocol))
}

var skulls = []string{"wither_skeleton_skull", "zombie_head", "player_head", "creeper_head", "dragon_head", "piglin_head"}

func newPalette(suffix string) *Palette {
	r := blocks()
	old := readPalette(suffix)
	p := &Palette{toNetwork: make([]uint32, len(r.states)), idMeta: map[string]map[int]uint32{}, changed: map[uint32]StateData{}}
	gamedata.JSON("block_state_meta_map"+suffix+".json", &p.metas)
	if len(p.metas) != len(old) {
		panic(fmt.Sprintf("palette %q has %d states but %d meta values", suffix, len(old), len(p.metas)))
	}
	old, p.metas = withCustoms(old, p.metas)
	p.toServer = make([]ID, len(old))

	byKey := make(map[string]uint32, len(old))
	byName := map[string][]uint32{}
	added := map[string]map[string]nbt.Tag{} // properties the upgrade adds with one value to all states of a block
	for i, o := range old {
		s := o
		if suffix != "" && strings.HasPrefix(o.Name, "minecraft:") {
			s = Upgrades().Upgrade(o)
		}
		net := uint32(i)
		p.toServer[i], _ = FromData(s)
		if !s.same(o) {
			p.changed[net] = o
		}
		byKey[s.key()] = net
		byName[s.Name] = append(byName[s.Name], net)
		if p.idMeta[s.Name] == nil {
			p.idMeta[s.Name] = map[int]uint32{}
		}
		p.idMeta[s.Name][p.metas[i]] = net

		if def, ok := added[s.Name]; !ok {
			def = map[string]nbt.Tag{}
			for k, v := range s.States {
				if _, had := o.States[k]; !had {
					def[k] = v
				}
			}
			added[s.Name] = def
		} else {
			for k, v := range def {
				_, had := o.States[k]
				if now, ok := s.States[k]; had || !ok || !nbt.Equal(now, v) {
					delete(def, k)
				}
			}
		}
	}
	p.fallback = byName["minecraft:info_update"][0]
	for _, n := range skulls {
		if n = "minecraft:" + n; byName[n] == nil {
			byName[n] = byName["minecraft:skeleton_skull"]
			for _, id := range byName[n] {
				s := r.states[p.toServer[id]].data
				s.Name = n
				byKey[s.key()] = id
			}
		}
	}

	for i, s := range r.states {
		net, ok := p.fallback, false
		if same := byName[s.data.Name]; len(same) == 1 {
			net, ok = same[0], true
		} else if len(same) > 1 {
			if net, ok = byKey[s.data.key()]; !ok && len(added[s.data.Name]) > 0 {
				// The version is older than some properties of the block, such as stair corners: use their defaults.
				st := make(map[string]nbt.Tag, len(s.data.States))
				for k, v := range s.data.States {
					st[k] = v
				}
				for k, v := range added[s.data.Name] {
					st[k] = v
				}
				net, ok = byKey[(StateData{Name: s.data.Name, States: st}).key()]
			}
			if !ok {
				net = p.fallback
			}
		}
		if !ok {
			p.missing++
		}
		p.toNetwork[i] = net
	}
	return p
}

func nameHash(name string) uint64 {
	h := fnv.New64()
	h.Write([]byte(name))
	return h.Sum64()
}

// withCustoms puts the custom blocks where the client has them in its own list: that is ordered by a hash of the names.
func withCustoms(old []StateData, metas []int) ([]StateData, []int) {
	own := byHash(Customs())
	if len(own) == 0 {
		return old, metas
	}
	var states []StateData
	var numbers []int
	add := func(t *Type) {
		for n, id := range t.States {
			states, numbers = append(states, id.Data()), append(numbers, n)
		}
	}
	last := ""
	for i, o := range old {
		if o.Name != last {
			last = o.Name
			for h := nameHash(o.Name); len(own) > 0 && nameHash(own[0].Name) < h; own = own[1:] {
				add(own[0])
			}
		}
		states, numbers = append(states, o), append(numbers, metas[i])
	}
	for _, t := range own {
		add(t)
	}
	return states, numbers
}

func byHash(list []*Type) []*Type {
	slices.SortFunc(list, func(a, b *Type) int { return cmp.Compare(nameHash(a.Name), nameHash(b.Name)) })
	return list
}

// Network returns the client's ID of a block, or that of info_update if the client doesn't know it.
func (p *Palette) Network(id ID) uint32 {
	if int(id) >= len(p.toNetwork) {
		return p.fallback
	}
	return p.toNetwork[id]
}

// State returns the name and properties that this version knows a block by. ok is false if it doesn't have the block.
func (p *Palette) State(id ID) (s StateData, ok bool) {
	n := p.Network(id)
	if n == p.fallback && id != Unknown() {
		return s, false
	}
	if s, ok = p.changed[n]; ok {
		return s, true
	}
	return p.toServer[n].Data(), true
}

// Server returns the block a client's ID stands for.
func (p *Palette) Server(network uint32) (ID, bool) {
	if int(network) >= len(p.toServer) {
		return Unknown(), false
	}
	return p.toServer[network], true
}

// Meta returns the old meta value of a client's block ID, which items and recipes still use.
func (p *Palette) Meta(network uint32) int {
	if int(network) >= len(p.metas) {
		return 0
	}
	return p.metas[network]
}

// FromMeta returns the client's ID of a block name and meta value.
func (p *Palette) FromMeta(name string, meta int) (uint32, bool) {
	metas := p.idMeta[name]
	if len(metas) == 1 {
		for _, id := range metas {
			return id, true
		}
	}
	id, ok := metas[meta]
	return id, ok
}
