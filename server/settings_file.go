package server

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	settingsFile    = "corelight.yml"
	oldSettingsFile = "server.yml" // until v0.6.7
)

// readSettings returns the content of corelight.yml. If there's only a server.yml from an older version, corelight.yml is made
// from it: all values and comments stay, and the settings that are new since then are added. notes are for the log.
func readSettings(path string) (b []byte, notes []string, err error) {
	file, old := filepath.Join(path, settingsFile), filepath.Join(path, oldSettingsFile)
	b, err = os.ReadFile(file)
	if err == nil {
		if _, e := os.Stat(old); e == nil {
			notes = append(notes, oldSettingsFile+" isn't used any more, because there is a "+settingsFile)
		}
		return b, notes, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	was, err := os.ReadFile(old)
	if errors.Is(err, os.ErrNotExist) {
		b, err = fileOr(file, defaultYAML)
		return b, nil, err
	} else if err != nil {
		return nil, nil, err
	}
	if b, err = renewSettings(was); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", oldSettingsFile, err)
	}
	mode := os.FileMode(0o644)
	if i, e := os.Stat(old); e == nil {
		mode = i.Mode().Perm() // there may be passwords in it
	}
	tmp := file + ".tmp"
	if err = os.WriteFile(tmp, b, mode); err == nil {
		err = os.Rename(tmp, file)
	}
	if err != nil {
		os.Remove(tmp)
		return nil, nil, fmt.Errorf("%s couldn't be made from %s: %w", settingsFile, oldSettingsFile, err)
	}
	notes = append(notes, "the settings of "+oldSettingsFile+" are in "+settingsFile+" now")
	if err := os.Rename(old, old+".old"); err != nil {
		notes = append(notes, oldSettingsFile+" couldn't be renamed: "+err.Error())
	}
	return b, notes, nil
}

// renewSettings adds the settings that are missing to those of an older version.
func renewSettings(old []byte) ([]byte, error) {
	var before Config
	if err := yaml.Unmarshal(old, &before); err != nil {
		return nil, err
	}
	var have, all yaml.Node
	if err := yaml.Unmarshal(old, &have); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal([]byte(defaultYAML), &all); err != nil {
		return nil, err
	}
	if len(have.Content) == 0 || have.Content[0].Kind != yaml.MappingNode { // nothing but comments
		return append(append(bytes.TrimRight(old, "\r\n"), '\n'), defaultYAML...), nil
	}
	addSettings(have.Content[0], all.Content[0])
	var out bytes.Buffer
	e := yaml.NewEncoder(&out)
	e.SetIndent(2)
	if err := e.Encode(&have); err != nil {
		return nil, err
	}
	// Whatever was set must mean the same. If anything went wrong, better keep the file as it is: what's missing has a default.
	var after Config
	if yaml.Unmarshal(out.Bytes(), &after) != nil || !sameSettings(old, before, after) {
		return old, nil
	}
	return out.Bytes(), nil
}

// sameSettings tells whether after is before, with defaults for all that isn't in the old file.
func sameSettings(old []byte, before, after Config) bool {
	var want Config
	if yaml.Unmarshal([]byte(defaultYAML), &want) != nil {
		return false
	}
	if yaml.Unmarshal(old, &want) != nil {
		return false
	}
	return reflect.DeepEqual(want, after)
}

func addSettings(to, from *yaml.Node) {
	for i := 0; i+1 < len(from.Content); i += 2 {
		k, v := from.Content[i], from.Content[i+1]
		at := -1
		for j := 0; j+1 < len(to.Content); j += 2 {
			if to.Content[j].Value == k.Value {
				at = j + 1
			}
		}
		switch {
		case at < 0:
			to.Content = append(to.Content, k, v)
		case k.Value == "workers" && v.Kind == yaml.MappingNode && to.Content[at].Kind == yaml.ScalarNode: // it was only about chunks
			v.Content[1].Value, v.Content[1].Tag = to.Content[at].Value, ""
			v.HeadComment, v.LineComment = "", to.Content[at].LineComment
			to.Content[at-1].HeadComment = k.HeadComment
			to.Content[at] = v
		case v.Kind == yaml.MappingNode && to.Content[at].Kind == yaml.MappingNode:
			addSettings(to.Content[at], v)
		}
	}
}

// addProperties writes the settings that are missing at the end of server.properties, so that they can be found there. It
// doesn't matter if that fails, because they have a default.
func addProperties(file string, have []byte) {
	set := map[string]bool{}
	for line := range strings.Lines(string(have)) {
		if k, _, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(k, "#") {
			set[strings.TrimSpace(k)] = true
		}
	}
	var add, comment strings.Builder
	for line := range strings.Lines(defaultProperties) {
		if strings.HasPrefix(line, "#") {
			comment.WriteString(line)
			continue
		}
		if k, _, _ := strings.Cut(line, "="); !set[k] {
			if k == "sub-motd" || k == "protocol" { // others were always there, so someone took them out
				add.WriteString(comment.String() + line)
			}
		}
		comment.Reset()
	}
	if add.Len() == 0 {
		return
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer f.Close()
	if len(have) > 0 && have[len(have)-1] != '\n' {
		f.WriteString("\n")
	}
	f.WriteString(add.String())
}

// autoNumber is a number in corelight.yml that can also be "auto", which is 0.
type autoNumber int

func isAuto(v *yaml.Node) bool { return strings.EqualFold(v.Value, "auto") || v.Value == "" }

func (n *autoNumber) UnmarshalYAML(v *yaml.Node) error {
	if v.Kind == yaml.ScalarNode && isAuto(v) {
		*n = 0
		return nil
	}
	i, err := strconv.Atoi(v.Value)
	if err != nil || i < 1 || i > 1<<20 {
		return fmt.Errorf("line %d: must be auto or a number from 1, not %q", v.Line, v.Value)
	}
	*n = autoNumber(i)
	return nil
}

func (n autoNumber) or(auto int) int {
	if n > 0 {
		return int(n)
	}
	return auto
}

// memorySize is an amount of memory in corelight.yml: 2048 or 2048M are megabytes, 2G gigabytes, and 50% is a share. "auto" is 0.
type memorySize struct {
	bytes int64
	share float64
}

func (m *memorySize) UnmarshalYAML(v *yaml.Node) error {
	*m = memorySize{}
	if v.Kind == yaml.ScalarNode && isAuto(v) {
		return nil
	}
	s := strings.ToUpper(strings.TrimSpace(v.Value))
	bad := fmt.Errorf("line %d: must be auto, or an amount of memory such as 2048M, 2G or 50%%, not %q", v.Line, v.Value)
	if p, ok := strings.CutSuffix(s, "%"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || !(f >= 1 && f <= 100) {
			return bad
		}
		m.share = f / 100
		return nil
	}
	s = strings.TrimSuffix(s, "B")
	unit := float64(1 << 20)
	if p, ok := strings.CutSuffix(s, "G"); ok {
		s, unit = p, 1<<30
	} else {
		s = strings.TrimSuffix(s, "M")
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || !(f*unit >= 1<<20 && f*unit <= 1<<50) {
		return bad
	}
	m.bytes = int64(f * unit)
	return nil
}

// of is the amount in bytes, or auto if nothing is set.
func (m memorySize) of(all, auto int64) int64 {
	switch {
	case m.bytes > 0:
		return m.bytes
	case m.share > 0:
		return int64(m.share * float64(all))
	}
	return auto
}

// workerNumbers is how much background work goes on at the same time. Until v0.6.7 it was a single number for chunks.
type workerNumbers struct {
	Chunks       autoNumber `yaml:"chunks"`
	Calculations autoNumber `yaml:"calculations"`
	Files        autoNumber `yaml:"files"`
}

func (w *workerNumbers) UnmarshalYAML(v *yaml.Node) error {
	if v.Kind == yaml.ScalarNode {
		return w.Chunks.UnmarshalYAML(v)
	}
	type plain workerNumbers
	return v.Decode((*plain)(w))
}
