// Package pluginapi knows the plugin API: its functions, events and types, as they are written in v1.api. The server's side, the
// SDKs and the reference are made from it by tools/sdkgen.
package pluginapi

import (
	_ "embed"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

//go:embed v1.api
var source string

// API is a version of the plugin API.
type API struct {
	Version string
	Enums   []*Enum
	Records []*Record
	Classes []*Class
	Events  []*Event
	kinds   map[string]Kind
	enums   map[string]*Enum
	records map[string]*Record
}

// Kind is what a name in the file stands for.
type Kind int

// The kinds of types.
const (
	Basic Kind = iota
	EnumKind
	RecordKind
	ClassKind
)

// Type is the type of a value.
type Type struct {
	Name     string // of what is in the list
	List     bool
	Optional bool
	// Of a function that the plugin hands over:
	Func    bool
	Once    bool // it's called once at the most
	Params  []Field
	Returns string // "", "error" or a type
}

// Enum is a number with names.
type Enum struct {
	Name, Native, Doc string
	Values            []Value
}

// Value is one of the names of an Enum.
type Value struct {
	Name   string
	Number int
}

// Record is several values together.
type Record struct {
	Name, Native, Doc string
	Fixed             bool // it can never get more fields, so its length isn't sent
	Fields            []Field
}

// Field is a value in a Record, an Event or the arguments of a function.
type Field struct {
	Name    string
	Type    Type
	Doc     string
	Since   string
	Mutable bool   // in an Event
	Native  string // how the server gets it
}

// Class is something in the server that plugins only have a handle of.
type Class struct {
	Name, Doc string
	Functions []*Function
}

// Function is something a plugin can call.
type Function struct {
	Class   string
	Name    string
	Place   string // "any", "here", "server" or "load"
	Params  []Field
	Returns *Type // nil for nothing
	Fails   bool
	Doc     string
	Since   string
	Native  string
}

// Import is the name by which modules know the function.
func (f *Function) Import() string { return strings.ToLower(f.Class) + "_" + f.Name }

// Event is something that plugins are told about.
type Event struct {
	Name, Native, Doc, Since string
	Cancellable, Anywhere    bool
	Fields                   []Field
}

// Key is the name by which modules know the event.
func (e *Event) Key() string { return Snake(e.Name) }

// V1 returns version 1 of the API.
func V1() (*API, error) { return Parse(source) }

// Kind tells what a type's name stands for.
func (a *API) Kind(name string) Kind { return a.kinds[name] }

// Record returns a record by its name, or nil.
func (a *API) Record(name string) *Record { return a.records[name] }

// Enum returns an enum by its name, or nil.
func (a *API) Enum(name string) *Enum { return a.enums[name] }

// Functions returns all functions.
func (a *API) Functions() (out []*Function) {
	for _, c := range a.Classes {
		out = append(out, c.Functions...)
	}
	return out
}

var identifier = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// Parse reads a definition.
func Parse(text string) (*API, error) {
	a := &API{kinds: map[string]Kind{"int": Basic, "float": Basic, "bool": Basic, "string": Basic, "bytes": Basic}, enums: map[string]*Enum{}, records: map[string]*Record{}}
	var (
		doc   *string
		enum  *Enum
		rec   *Record
		event *Event
		class *Class
	)
	know := func(name string, k Kind) error {
		if _, ok := a.kinds[name]; ok || !identifier.MatchString(name) {
			return fmt.Errorf("the name %q is taken or not possible", name)
		}
		a.kinds[name] = k
		return nil
	}
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \r")
		if line == "" || line[0] == '#' {
			continue
		}
		err := func() error {
			switch {
			case strings.HasPrefix(line, "    "):
				if doc == nil {
					return fmt.Errorf("this belongs to nothing")
				}
				*doc = strings.TrimSpace(*doc + " " + strings.TrimSpace(line))
				return nil
			case strings.HasPrefix(line, "  "):
				line = strings.TrimSpace(line)
				if enum != nil {
					name, number, _ := strings.Cut(line, " ")
					v, err := strconv.Atoi(number)
					enum.Values = append(enum.Values, Value{name, v})
					return err
				}
				line, comment, _ := strings.Cut(line, "  ")
				line, native, _ := strings.Cut(line, " = ")
				f := Field{Doc: strings.TrimSpace(comment), Native: native}
				if rest, ok := strings.CutPrefix(line, "since "); ok {
					f.Since, line, _ = strings.Cut(rest, " ")
				}
				line, f.Mutable = strings.CutPrefix(line, "mut ")
				name, typ, _ := strings.Cut(line, " ")
				t, err := parseType(typ)
				if err != nil {
					return err
				}
				f.Name, f.Type = name, t
				switch {
				case rec != nil:
					rec.Fields = append(rec.Fields, f)
				case event != nil:
					event.Fields = append(event.Fields, f)
				default:
					return fmt.Errorf("this belongs to nothing")
				}
				return nil
			}
			since := ""
			if rest, ok := strings.CutPrefix(line, "since "); ok {
				since, line, _ = strings.Cut(rest, " ")
			}
			word, rest, _ := strings.Cut(line, " ")
			place := "here"
			if word == "any" || word == "server" || word == "load" {
				place = word
				word, rest, _ = strings.Cut(rest, " ")
			}
			enum, rec, event = nil, nil, nil
			name, native, _ := strings.Cut(rest, " ")
			switch word {
			case "version":
				a.Version = rest
			case "enum":
				enum = &Enum{Name: name, Native: native}
				a.Enums, a.enums[name], doc = append(a.Enums, enum), enum, &enum.Doc
				return know(name, EnumKind)
			case "record", "fixed":
				rec = &Record{Name: name, Native: native, Fixed: word == "fixed"}
				a.Records, a.records[name], doc = append(a.Records, rec), rec, &rec.Doc
				return know(name, RecordKind)
			case "class":
				class = &Class{Name: name}
				a.Classes, doc = append(a.Classes, class), &class.Doc
				return know(name, ClassKind)
			case "event":
				event = &Event{Since: since}
				event.Name, event.Cancellable = strings.CutSuffix(name, "!")
				event.Native, event.Anywhere = strings.CutSuffix(native, " anywhere")
				a.Events, doc = append(a.Events, event), &event.Doc
			case "fn":
				if class == nil {
					return fmt.Errorf("a function needs a class")
				}
				f, err := parseFunction(rest)
				if err != nil {
					return err
				}
				f.Class, f.Place, f.Since = class.Name, place, since
				class.Functions, doc = append(class.Functions, f), &f.Doc
			default:
				return fmt.Errorf("unknown word %q", word)
			}
			return nil
		}()
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n+1, err)
		}
	}
	return a, a.check()
}

func (a *API) check() error {
	see := func(where string, fields []Field) error {
		names := map[string]bool{}
		for _, f := range fields {
			if names[f.Name] || !identifier.MatchString(f.Name) {
				return fmt.Errorf("%s: the name %q is taken or not possible", where, f.Name)
			}
			names[f.Name] = true
			if !f.Type.Func {
				if _, ok := a.kinds[f.Type.Name]; !ok {
					return fmt.Errorf("%s: unknown type %q", where, f.Type.Name)
				}
			}
		}
		return nil
	}
	for _, r := range a.Records {
		if err := see(r.Name, r.Fields); err != nil {
			return err
		}
	}
	for _, e := range a.Events {
		if err := see(e.Name, e.Fields); err != nil {
			return err
		}
	}
	names := map[string]bool{"result": true}
	for _, f := range a.Functions() {
		if names[f.Import()] {
			return fmt.Errorf("there are two functions %s", f.Import())
		}
		names[f.Import()] = true
		fields := f.Params
		if f.Returns != nil {
			fields = append(fields[:len(fields):len(fields)], Field{Name: "returned", Type: *f.Returns})
		}
		for _, p := range f.Params {
			if p.Type.Func {
				if err := see(f.Import(), p.Type.Params); err != nil {
					return err
				}
			}
		}
		if err := see(f.Import(), fields); err != nil {
			return err
		}
	}
	return nil
}

func parseType(s string) (t Type, err error) {
	s = strings.TrimSpace(s)
	s, t.Once = strings.CutPrefix(s, "once ")
	if rest, ok := strings.CutPrefix(s, "func("); ok {
		t.Func = true
		end := closing(rest)
		if end < 0 {
			return t, fmt.Errorf("the function type %q has no end", s)
		}
		t.Returns = strings.TrimSpace(rest[end+1:])
		t.Params, err = parseParams(rest[:end])
		return t, err
	}
	s, t.List = strings.CutPrefix(s, "[]")
	t.Name, t.Optional = strings.CutSuffix(s, "?")
	if !identifier.MatchString(t.Name) {
		return t, fmt.Errorf("%q isn't a type", s)
	}
	return t, nil
}

// closing finds the bracket that ends what has begun before s.
func closing(s string) int {
	depth := 0
	for i, c := range s {
		switch c {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return -1
}

func parseParams(s string) (out []Field, err error) {
	for s = strings.TrimSpace(s); s != ""; {
		end, depth := len(s), 0
	search:
		for i, c := range s {
			switch c {
			case '(':
				depth++
			case ')':
				depth--
			case ',':
				if depth == 0 {
					end = i
					break search
				}
			}
		}
		name, typ, _ := strings.Cut(strings.TrimSpace(s[:end]), " ")
		t, err := parseType(typ)
		if err != nil {
			return nil, err
		}
		out = append(out, Field{Name: name, Type: t})
		s = strings.TrimSpace(strings.TrimPrefix(s[end:], ","))
	}
	return out, nil
}

func parseFunction(s string) (*Function, error) {
	s, native, _ := strings.Cut(s, " = ")
	name, rest, _ := strings.Cut(s, "(")
	end := closing(rest)
	if end < 0 || !identifier.MatchString(name) {
		return nil, fmt.Errorf("%q isn't a function", s)
	}
	f := &Function{Name: name, Native: native}
	var err error
	if f.Params, err = parseParams(rest[:end]); err != nil {
		return nil, err
	}
	var out string
	out, f.Fails = strings.CutSuffix(strings.TrimSpace(rest[end+1:]), "!")
	if out = strings.TrimSpace(out); out != "" {
		t, err := parseType(out)
		if err != nil {
			return nil, err
		}
		f.Returns = &t
	}
	return f, nil
}

// Camel makes "HeldItem" from "held_item".
func Camel(s string) string {
	var b strings.Builder
	for _, w := range strings.Split(s, "_") {
		if w != "" {
			b.WriteString(strings.ToUpper(w[:1]) + w[1:])
		}
	}
	return b.String()
}

// Snake makes "held_item" from "HeldItem".
func Snake(s string) string {
	var b strings.Builder
	for i, c := range s {
		if c >= 'A' && c <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			c += 'a' - 'A'
		}
		b.WriteRune(c)
	}
	return b.String()
}
