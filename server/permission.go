package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// Default tells who has a permission without further ado.
type Default int

const (
	ForOps Default = iota
	ForEveryone
	ForNobody
	// AsParent is for a part of another permission: who has "shop.sell" also has "shop.sell.other", unless that is taken away.
	AsParent
)

func (d Default) String() string {
	return [...]string{"operators", "everyone", "nobody", "whoever has the permission above"}[min(max(0, d), AsParent)]
}

// commandPermission is the beginning of the permissions of CoreLight's own commands.
const commandPermission = "corelight.command."

// permissionKey makes one name of all ways to write a permission. Up to v0.8.9 those of the commands began with "pocketmine.".
func permissionKey(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if rest, ok := strings.CutPrefix(name, "pocketmine."); ok && (rest == "*" || strings.HasPrefix(rest, "command.")) {
		return "corelight." + rest
	}
	return name
}

// AddPermission says who has a permission if nothing else was set. Unknown permissions are for operators.
func (s *Server) AddPermission(name string, d Default) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.permissions[permissionKey(name)] = d
}

// Permissions returns the permissions that were added, and who has them if nothing else was set.
func (s *Server) Permissions() map[string]Default {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return maps.Clone(s.permissions)
}

// HasPermission tells whether the player may do something. What was set for the player with SetPermission counts first, then the
// file permissions.yml, then the default.
func (p *Player) HasPermission(name string) bool {
	on, _ := p.permission(permissionKey(name))
	return on
}

// permission also tells why.
func (p *Player) permission(name string) (on bool, why string) {
	p.s.mu.RLock()
	d := p.s.permissions[name]
	p.s.mu.RUnlock()
	above := ""
	if d == AsParent {
		above = name[:max(0, strings.LastIndexByte(name, '.'))]
	}
	if on, rule := findPermission(p.attachments, name, above); rule != "" {
		return on, rule + " was set by a plugin"
	}
	op := p.IsOp()
	if on, rule, list := p.s.grants.find(strings.ToLower(p.Name()), op, name, above); rule != "" {
		return on, rule + " is in " + permissionsFile + " under " + list
	}
	switch d {
	case ForEveryone:
		return true, "everyone has it"
	case ForNobody:
		return false, "nobody has it"
	case AsParent:
		return p.permission(above)
	}
	if op {
		return true, "operators have it"
	}
	return false, "only operators have it"
}

// findPermission looks for the rule that fits best: "shop.buy" itself, then "shop.*", then "*". Only rules below above count.
func findPermission(set map[string]bool, name, above string) (on bool, rule string) {
	if len(set) == 0 {
		return false, ""
	}
	if on, ok := set[name]; ok {
		return on, name
	}
	for i := strings.LastIndexByte(name, '.'); i > 0 && i >= len(above); i = strings.LastIndexByte(name[:i], '.') {
		if on, ok := set[name[:i]+".*"]; ok {
			return on, name[:i] + ".*"
		}
	}
	if on, ok := set["*"]; ok && above == "" {
		return on, "*"
	}
	return false, ""
}

// SetPermission gives the player a permission or takes it away, until they leave.
func (p *Player) SetPermission(name string, on bool) {
	p.attachments[permissionKey(name)] = on
	p.sendCommands()
}

// UnsetPermission undoes SetPermission.
func (p *Player) UnsetPermission(name string) {
	delete(p.attachments, permissionKey(name))
	p.sendCommands()
}

// IsOp tells whether the player is an operator, who may do nearly everything.
func (p *Player) IsOp() bool { return p.s.lists.isOp(p.Name()) }

// SetOp makes someone an operator, or not any more. They needn't be online.
func (s *Server) SetOp(name string, on bool) error {
	err := s.lists.change(func() { s.lists.ops = toggleName(s.lists.ops, name, on) })
	s.showPermissions(s.Player(name))
	return err
}

// showPermissions tells a player's client what has changed. The player may be nil.
func (s *Server) showPermissions(p *Player) {
	if p != nil {
		p.Do(func() { p.sendAbilities(); p.sendCommands() })
	}
}

// ---- the file

const permissionsFile = "permissions.yml"

const permissionsHeader = `# Who may do what, without a plugin. The command /permission changes this file; after changes by hand, use /permission reload.
# Every line is a permission, such as corelight.command.kick or corelight.command.* for all commands. With a minus in front it's
# taken away: "-corelight.command.me". docs/06-commands.md has the list. What a plugin sets for a player counts more than this file.
#
# everyone: for all players. What is taken away here doesn't matter for operators.
# operators: for the players in ops.txt.
# players: for single players. This counts more than the two above.
#
# players:
#   Steve:
#     - corelight.command.kick
#     - corelight.command.gamemode
#     - -corelight.command.gamemode.other

`

// grants is what the file says.
type grants struct {
	mu   sync.RWMutex
	path string

	everyone, operators map[string]bool
	players             map[string]map[string]bool // by lower-case name
}

type grantsFile struct {
	Everyone  []string            `yaml:"everyone"`
	Operators []string            `yaml:"operators"`
	Players   map[string][]string `yaml:"players"`
}

var permissionName = regexp.MustCompile(`^(\*|[a-z0-9_-]+(\.[a-z0-9_-]+)*(\.\*)?)$`)

func parseGrants(list []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, l := range list {
		name, off := strings.CutPrefix(strings.TrimSpace(l), "-")
		if name = permissionKey(name); !permissionName.MatchString(name) {
			return nil, fmt.Errorf("%q isn't a permission", l)
		}
		out[name] = !off
	}
	return out, nil
}

func (g *grants) load(dir string) error {
	path := filepath.Join(dir, permissionsFile)
	b, err := fileOr(path, permissionsHeader+"everyone: []\noperators: []\nplayers: {}\n")
	if err != nil {
		return err
	}
	var f grantsFile
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if err := d.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%s: %w", permissionsFile, err)
	}
	everyone, err1 := parseGrants(f.Everyone)
	operators, err2 := parseGrants(f.Operators)
	players := map[string]map[string]bool{}
	err = errors.Join(err1, err2)
	for name, list := range f.Players {
		m, err3 := parseGrants(list)
		players[strings.ToLower(name)] = m
		err = errors.Join(err, err3)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", permissionsFile, err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.path, g.everyone, g.operators, g.players = path, everyone, operators, players
	return nil
}

func (g *grants) find(player string, op bool, name, above string) (on bool, rule, list string) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if on, rule = findPermission(g.players[player], name, above); rule != "" {
		return on, rule, "players"
	}
	if op {
		if on, rule = findPermission(g.operators, name, above); rule != "" {
			return on, rule, "operators"
		}
	}
	if on, rule = findPermission(g.everyone, name, above); rule != "" && (on || !op) {
		return on, rule, "everyone"
	}
	return false, "", ""
}

// set changes a permission of a player, or removes it from the file if on is nil.
func (g *grants) set(player, name string, on *bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	player = strings.ToLower(player)
	m := maps.Clone(g.players[player])
	if m == nil {
		m = map[string]bool{}
	}
	if on == nil {
		delete(m, name)
	} else {
		m[name] = *on
	}
	players := maps.Clone(g.players)
	if len(m) == 0 {
		delete(players, player)
	} else {
		players[player] = m
	}
	lines := func(m map[string]bool) []string {
		out := []string{}
		for _, name := range slices.Sorted(maps.Keys(m)) {
			if !m[name] {
				name = "-" + name
			}
			out = append(out, name)
		}
		return out
	}
	f := grantsFile{lines(g.everyone), lines(g.operators), map[string][]string{}}
	for name, m := range players {
		f.Players[name] = lines(m)
	}
	b, err := yaml.Marshal(f)
	if err != nil {
		return err
	}
	if err := writeSafely(g.path, append([]byte(permissionsHeader), b...)); err != nil {
		return err
	}
	g.players = players
	return nil
}

// permissionCommand is /permission.
func (s *Server) permissionCommand(by CommandSender, args []string) error {
	if len(args) == 0 {
		return ErrUsage
	}
	action := strings.ToLower(args[0])
	switch {
	case action == "list" && len(args) <= 2:
		part := ""
		if len(args) == 2 {
			part = strings.ToLower(args[1])
		}
		all := s.Permissions()
		var lines []string
		for _, name := range slices.Sorted(maps.Keys(all)) {
			if strings.Contains(name, part) {
				lines = append(lines, "§2"+name+"§f: "+all[name].String())
			}
		}
		by.SendMessage(fmt.Sprintf("Permissions and who has them by default (%d):\n%s", len(lines), strings.Join(lines, "\n")))
		return nil
	case action == "reload" && len(args) == 1:
		if err := s.grants.load(s.Path); err != nil {
			return err
		}
		for _, p := range s.Players() {
			s.showPermissions(p)
		}
		by.SendMessage("The permissions are as in " + permissionsFile + " now")
		return nil
	case len(args) != 3:
		return ErrUsage
	}
	player, name := args[1], permissionKey(args[2])
	if !permissionName.MatchString(name) {
		return fmt.Errorf("%q isn't a permission", Clean(args[2]))
	}
	on := true
	switch action {
	case "check":
		p := s.Player(player)
		if p == nil {
			return ErrNoPlayer
		}
		return s.With(by, p, func() error {
			on, why := p.permission(name)
			answer := "§cno"
			if on {
				answer = "§ayes"
			}
			by.SendMessage(fmt.Sprintf("%s for %s: %s§f (%s)", name, p.Name(), answer, why))
			return nil
		})
	case "give", "take", "reset":
		// Nobody can give away more than they have.
		if p, ok := by.(*Player); ok && !p.IsOp() && (strings.HasSuffix(name, "*") || !p.HasPermission(name)) {
			return errors.New("you can only change permissions that you have yourself")
		}
		set := &on
		if on = action == "give"; action == "reset" {
			set = nil
		}
		if err := s.grants.set(player, name, set); err != nil {
			return err
		}
		s.showPermissions(s.Player(player))
		text := map[string]string{"give": "%s has the permission %s now", "take": "%s doesn't have the permission %s any more", "reset": "%[1]s has the default again for %[2]s"}[action]
		by.SendMessage(fmt.Sprintf(text, Clean(player), name))
		return nil
	}
	return ErrUsage
}
