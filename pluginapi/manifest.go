package pluginapi

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Names of the files of a plugin.
const (
	ManifestFile = "plugin.yml"
	ModuleFile   = "plugin.wasm"
)

// Sections of a module in which the build tool leaves something: the manifest, so that the module is a whole plugin on its own, and
// a sum of the source that it was made from.
const (
	ManifestSection = "corelight:manifest"
	SourceSection   = "corelight:source"
)

// Manifest is what a plugin says about itself in plugin.yml.
type Manifest struct {
	Name        string                `yaml:"name"`
	Version     string                `yaml:"version"`
	API         string                `yaml:"api"`
	Main        string                `yaml:"main"` // the module; plugin.wasm if it's empty
	Description string                `yaml:"description"`
	Authors     []string              `yaml:"authors"`
	Website     string                `yaml:"website"`
	Depends     Dependencies          `yaml:"depends"`
	Optional    Dependencies          `yaml:"optional"`
	Permissions map[string]Permission `yaml:"permissions"`
	Build       string                `yaml:"build"` // go, rust or empty
}

// Permission is something that a plugin asks for before it does what it does.
type Permission struct {
	Description string `yaml:"description"`
	Default     string `yaml:"default"` // operators, everyone or nobody
}

// Defaults are the possible values of Permission.Default, in the order of PermissionDefault.
var Defaults = []string{"operators", "everyone", "nobody"}

// Dependencies are names of plugins with the versions that will do, such as ">=1.2". They can also be written as a list of names.
type Dependencies map[string]Constraint

// UnmarshalYAML reads both forms.
func (d *Dependencies) UnmarshalYAML(v *yaml.Node) error {
	*d = Dependencies{}
	if v.Kind == yaml.SequenceNode {
		var names []string
		if err := v.Decode(&names); err != nil {
			return err
		}
		for _, n := range names {
			(*d)[n] = nil
		}
		return nil
	}
	var texts map[string]string
	if err := v.Decode(&texts); err != nil {
		return err
	}
	for n, t := range texts {
		c, err := ParseConstraint(t)
		if err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		(*d)[n] = c
	}
	return nil
}

var (
	pluginName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)
	reservedNames = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)$`) // Windows can't have such folders
)

// ParseManifest reads a plugin.yml. Everything wrong with it is in the error.
func ParseManifest(b []byte) (*Manifest, error) {
	var m Manifest
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true) // or else nobody notices a typo
	if err := d.Decode(&m); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	var bad error
	wrong := func(format string, a ...any) {
		bad = errors.Join(bad, fmt.Errorf(ManifestFile+": "+format, a...))
	}
	if !pluginName.MatchString(m.Name) || reservedNames.MatchString(m.Name) {
		wrong("the name %q must have 1 to 32 letters, digits, _ or -", m.Name)
	}
	if _, err := ParseVersion(m.Version); err != nil {
		wrong("version: %w", err)
	}
	if _, err := ParseVersion(m.API); err != nil {
		wrong("api: %w", err)
	}
	if m.Main == "" {
		m.Main = ModuleFile
	}
	if !filepath.IsLocal(m.Main) || filepath.Ext(m.Main) != ".wasm" {
		wrong("main must be a .wasm file in the plugin's folder, not %q", m.Main)
	}
	if m.Build != "" && m.Build != "go" && m.Build != "rust" {
		wrong("build must be go or rust, not %q", m.Build)
	}
	for n := range m.Depends {
		if _, ok := m.Optional[n]; ok {
			wrong("%s can't be in both depends and optional", n)
		}
		if strings.EqualFold(n, m.Name) {
			wrong("the plugin can't depend on itself")
		}
	}
	for n, p := range m.Permissions {
		if p.Default != "" && !slices.Contains(Defaults, p.Default) {
			wrong("the default of the permission %s must be %s, not %q", n, strings.Join(Defaults, ", "), p.Default)
		}
	}
	if bad != nil {
		return nil, bad
	}
	return &m, nil
}

// Compatible tells whether a plugin can work with a version of the API that the server has: the first number must be the same, and
// the second one not newer than the server's.
func Compatible(plugin, server string) error {
	p, err := ParseVersion(plugin)
	if err != nil {
		return err
	}
	s, err := ParseVersion(server)
	if err != nil {
		return err
	}
	switch {
	case p[0] < s[0]:
		return fmt.Errorf("it was made for version %s of the plugin API, but this server has %s, which is a new generation; it must be changed for that", plugin, server)
	case p[0] > s[0] || p[1] > s[1]:
		return fmt.Errorf("it needs version %s of the plugin API, but this server has %s; the server must be updated", plugin, server)
	}
	return nil
}

// IsFolder tells whether a folder holds a WebAssembly plugin: there's a plugin.yml for one. Folders with plugins that
// are built into the server may have a plugin.yml as well, but not with these keys.
func IsFolder(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return false
	}
	var m struct{ API, Main, Build string }
	if yaml.Unmarshal(b, &m) == nil && (strings.HasSuffix(m.Main, ".wasm") || m.Build != "" || m.API != "") {
		return true
	}
	_, err = os.Stat(filepath.Join(dir, ModuleFile))
	return err == nil
}

// ---- versions

// Version is up to three numbers: 1.2.3.
type Version [3]int

// ParseVersion reads a version. What is missing is 0, and what comes after a "-" or "+" doesn't count.
func ParseVersion(s string) (v Version, err error) {
	number, _, _ := strings.Cut(s, "+")
	number, _, _ = strings.Cut(number, "-")
	parts := strings.Split(number, ".")
	if len(parts) > 3 {
		return v, fmt.Errorf("%q must be a version such as 1.0 or 1.2.3", s)
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 31)
		if err != nil {
			return v, fmt.Errorf("%q must be a version such as 1.0 or 1.2.3", s)
		}
		v[i] = int(n)
	}
	return v, nil
}

// Compare is negative if v is older than o, and positive if it's newer.
func (v Version) Compare(o Version) int {
	return cmp.Or(cmp.Compare(v[0], o[0]), cmp.Compare(v[1], o[1]), cmp.Compare(v[2], o[2]))
}

// Constraint tells which versions will do. All its parts must be true; none means any version.
type Constraint []Bound

// Bound is a part of a Constraint.
type Bound struct {
	Operator string
	Version  Version
}

// ParseConstraint reads something like ">=1.2", ">=1.2, <2", "^1.2" (from 1.2 up to, but not, 2) or "*".
func ParseConstraint(s string) (Constraint, error) {
	var c Constraint
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p == "" || p == "*" {
			continue
		}
		op := p[:len(p)-len(strings.TrimLeft(p, "<>=^"))]
		v, err := ParseVersion(strings.TrimSpace(p[len(op):]))
		if err != nil {
			return nil, err
		}
		switch op {
		case "":
			op = "="
		case "=", "<", ">", "<=", ">=":
		case "^":
			next := Version{v[0] + 1}
			if v[0] == 0 { // before 1.0 every second number may change something
				next = Version{0, v[1] + 1}
			}
			c = append(c, Bound{"<", next})
			op = ">="
		default:
			return nil, fmt.Errorf("%q isn't a version or a range such as >=1.2", p)
		}
		c = append(c, Bound{op, v})
	}
	return c, nil
}

// Allows tells whether a version will do.
func (c Constraint) Allows(version string) bool {
	if len(c) == 0 {
		return true
	}
	v, err := ParseVersion(version)
	if err != nil {
		return false
	}
	for _, b := range c {
		n := v.Compare(b.Version)
		if ok := map[string]bool{"=": n == 0, "<": n < 0, ">": n > 0, "<=": n <= 0, ">=": n >= 0}[b.Operator]; !ok {
			return false
		}
	}
	return true
}

func (c Constraint) String() string {
	var parts []string
	for _, b := range c {
		parts = append(parts, fmt.Sprintf("%s%d.%d.%d", b.Operator, b.Version[0], b.Version[1], b.Version[2]))
	}
	return strings.Join(parts, ", ")
}
