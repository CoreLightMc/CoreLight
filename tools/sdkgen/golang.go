package main

import (
	"strings"

	"corelight/pluginapi"
)

type goGen struct {
	text
	a *pluginapi.API
}

func goImports(a *pluginapi.API) string {
	var t text
	t.f("//go:build wasip1\n\n// %s\n\npackage corelight\n\nimport \"unsafe\"\n", generated)
	for _, f := range a.Functions() {
		t.f("\n//go:wasmimport corelight_v1 %s\nfunc host%s(args unsafe.Pointer, length uint32, result unsafe.Pointer, room uint32) int32\n", f.Import(), pluginapi.Camel(f.Import()))
	}
	return t.String()
}

// goStubs lets editors, vet and tests work with plugins outside the server.
func goStubs(a *pluginapi.API) string {
	var t text
	t.f("//go:build !wasip1\n\n// %s\n\npackage corelight\n\nimport \"unsafe\"\n\n", generated)
	t.f("func outside(unsafe.Pointer, uint32, unsafe.Pointer, uint32) int32 {\n\tpanic(&Error{\"the server's functions only work inside the server\"})\n}\n\n")
	t.f("func hostResult(unsafe.Pointer, uint32) { outside(nil, 0, nil, 0) }\n\nvar (\n")
	for _, f := range a.Functions() {
		t.f("\thost%s hostFunction = outside\n", pluginapi.Camel(f.Import()))
	}
	t.f(")\n")
	return t.String()
}

func goSDK(a *pluginapi.API) string {
	g := goGen{a: a}
	g.f("// %s\n\npackage corelight\n\n", generated)
	g.f("// APIVersion is the version of the plugin API that this SDK was made for.\nconst APIVersion = %q\n\n", a.Version)
	for _, e := range a.Enums {
		g.comment("//", e.Name+": "+e.Doc)
		g.f("type %s int\n\nconst (\n", e.Name)
		for _, v := range e.Values {
			g.f("\t%s%s %s = %d\n", e.Name, v.Name, e.Name, v.Number)
		}
		g.f(")\n\n")
	}
	for _, r := range a.Records {
		g.record(r)
	}
	for _, c := range a.Classes {
		if c.Name == "Server" {
			g.comment("//", "Server is "+lowerFirst(c.Doc))
			g.f("var Server server\n\ntype server struct{}\n\n")
		} else {
			g.comment("//", c.Name+": "+c.Doc)
			g.f("type %s int64\n\n// Exists tells whether this is one at all. The zero value stands for none.\nfunc (h %s) Exists() bool { return h != 0 }\n\n", c.Name, c.Name)
		}
		for _, f := range c.Functions {
			g.function(f)
		}
	}
	for _, e := range a.Events {
		g.event(e)
	}
	return g.String()
}

// typ is the type of a value. Optional ones of a class are just zero.
func (g *goGen) typ(t pluginapi.Type) string {
	s, ok := map[string]string{"int": "int", "float": "float64", "bool": "bool", "string": "string", "bytes": "[]byte"}[t.Name]
	if !ok {
		s = t.Name
	}
	switch {
	case t.List:
		return "[]" + s
	case t.Optional && g.a.Kind(t.Name) != pluginapi.ClassKind:
		return "*" + s
	}
	return s
}

func (g *goGen) read(t pluginapi.Type) string {
	one := t
	one.List, one.Optional = false, false
	switch {
	case t.List:
		return "readList(r, func() " + g.typ(one) + " { return " + g.read(one) + " })"
	case t.Optional && g.a.Kind(t.Name) != pluginapi.ClassKind:
		return "readOptional(r, func() " + g.typ(one) + " { return " + g.read(one) + " })"
	case g.a.Kind(t.Name) == pluginapi.RecordKind:
		return "read" + t.Name + "(r)"
	case g.a.Kind(t.Name) != pluginapi.Basic:
		return t.Name + "(r.int())"
	case t.Name == "string":
		return "r.str()"
	}
	return "r." + t.Name + "()"
}

func (g *goGen) write(t pluginapi.Type, v string) string {
	one := t
	one.List, one.Optional = false, false
	switch {
	case t.List:
		return "writeList(w, " + v + ", func(v " + g.typ(one) + ") { " + g.write(one, "v") + " })"
	case t.Optional && g.a.Kind(t.Name) != pluginapi.ClassKind:
		return "writeOptional(w, " + v + ", func(v " + g.typ(one) + ") { " + g.write(one, "v") + " })"
	case g.a.Kind(t.Name) == pluginapi.RecordKind:
		return v + ".write(w)"
	case g.a.Kind(t.Name) != pluginapi.Basic:
		return "w.int(int(" + v + "))"
	case t.Name == "string":
		return "w.str(" + v + ")"
	}
	return "w." + t.Name + "(" + v + ")"
}

func (g *goGen) record(r *pluginapi.Record) {
	g.comment("//", r.Name+": "+r.Doc)
	g.f("type %s struct {\n", r.Name)
	for _, f := range r.Fields {
		g.f("\t%s %s", pluginapi.Camel(f.Name), g.typ(f.Type))
		if f.Doc != "" {
			g.f(" // %s", f.Doc)
		}
		g.f("\n")
	}
	g.f("}\n\nfunc read%s(r *reader) (v %s) {\n", r.Name, r.Name)
	if !r.Fixed {
		g.f("\tend := r.begin()\n")
	}
	for i, f := range r.Fields {
		if !r.Fixed && i > 0 && f.Since != "" {
			g.f("\tif r.more(end) {\n\t\tv.%s = %s\n\t}\n", pluginapi.Camel(f.Name), g.read(f.Type))
			continue
		}
		g.f("\tv.%s = %s\n", pluginapi.Camel(f.Name), g.read(f.Type))
	}
	if !r.Fixed {
		g.f("\tr.end(end)\n")
	}
	g.f("\treturn v\n}\n\nfunc (v %s) write(w *writer) {\n", r.Name)
	if !r.Fixed {
		g.f("\tat := w.begin()\n")
	}
	for _, f := range r.Fields {
		g.f("\t%s\n", g.write(f.Type, "v."+pluginapi.Camel(f.Name)))
	}
	if !r.Fixed {
		g.f("\tw.end(at)\n")
	}
	g.f("}\n\n")
}

func (g *goGen) funcType(t pluginapi.Type) string {
	var parts []string
	for _, p := range t.Params {
		parts = append(parts, param(p.Name, true)+" "+g.typ(p.Type))
	}
	s := "func(" + strings.Join(parts, ", ") + ")"
	switch t.Returns {
	case "":
	case "error":
		s += " error"
	default:
		s += " " + g.typ(pluginapi.Type{Name: t.Returns})
	}
	return s
}

func (g *goGen) function(f *pluginapi.Function) {
	if f.Import() == "server_listen" { // the functions of the events do it
		return
	}
	name := pluginapi.Camel(f.Name)
	doc := f.Doc
	if doc == "" {
		doc = "See the reference."
	}
	g.comment("//", name+": "+doc)
	receiver := "(h " + f.Class + ")"
	if f.Class == "Server" {
		receiver = "(server)"
	}
	g.f("func %s %s(", receiver, name)
	for i, p := range f.Params {
		if i > 0 {
			g.f(", ")
		}
		if p.Type.Func {
			g.f("%s %s", param(p.Name, true), g.funcType(p.Type))
		} else {
			g.f("%s %s", param(p.Name, true), g.typ(p.Type))
		}
	}
	g.f(") ")
	class := f.Returns != nil && g.a.Kind(f.Returns.Name) == pluginapi.ClassKind
	optional := f.Returns != nil && f.Returns.Optional
	var out string
	if f.Returns != nil {
		one := *f.Returns
		one.Optional = false
		out = g.typ(one)
	}
	switch {
	case f.Fails && out == "":
		g.f("error ")
	case f.Fails:
		g.f("(%s, error) ", out)
	case optional:
		g.f("(%s, bool) ", out)
	default:
		g.f("%s ", out)
	}
	g.f("{\n\tw := arguments()\n")
	if f.Class != "Server" {
		g.f("\tw.int(int(h))\n")
	}
	for _, p := range f.Params {
		n := param(p.Name, true)
		if !p.Type.Func {
			g.f("\t%s\n", g.write(p.Type, n))
			continue
		}
		g.f("\tw.callback(%v, func(r *reader, w *writer) {\n", p.Type.Once)
		var args []string
		for _, q := range p.Type.Params {
			g.f("\t\t%s := %s\n", param(q.Name, true), g.read(q.Type))
			args = append(args, param(q.Name, true))
		}
		call := n + "(" + strings.Join(args, ", ") + ")"
		switch p.Type.Returns {
		case "":
			g.f("\t\t%s\n", call)
		case "error":
			g.f("\t\tw.error(%s)\n", call)
		default:
			g.f("\t\tresult := %s\n\t\t%s\n", call, g.write(pluginapi.Type{Name: p.Type.Returns}, "result"))
		}
		g.f("\t})\n")
	}
	host := "host" + pluginapi.Camel(f.Import())
	switch {
	case f.Fails && f.Returns == nil:
		g.f("\t_, err := try(%s, w)\n\treturn err\n", host)
	case f.Fails:
		g.f("\tr, err := try(%s, w)\n\tif err != nil {\n\t\tvar none %s\n\t\treturn none, err\n\t}\n\treturn %s, nil\n", host, out, g.read(*f.Returns))
	case f.Returns == nil:
		g.f("\tcall(%s, w)\n", host)
	case optional && class:
		g.f("\tr := call(%s, w)\n\tv := %s\n\treturn v, v != 0\n", host, g.read(*f.Returns))
	case optional:
		one := *f.Returns
		one.Optional = false
		g.f("\tr := call(%s, w)\n\tif !r.bool() {\n\t\tvar none %s\n\t\treturn none, false\n\t}\n\treturn %s, true\n", host, out, g.read(one))
	default:
		g.f("\tr := call(%s, w)\n\treturn %s\n", host, g.read(*f.Returns))
	}
	g.f("}\n\n")
}

func (g *goGen) event(e *pluginapi.Event) {
	name := e.Name + "Event"
	doc := e.Doc
	if doc == "" {
		doc = "See the reference."
	}
	g.comment("//", name+": "+doc)
	g.f("type %s struct {\n", name)
	if e.Cancellable {
		g.f("\tCancellable\n")
	}
	for _, f := range e.Fields {
		d := f.Doc
		if f.Mutable {
			d = strings.TrimSuffix("can be changed; "+d, "; ")
		}
		g.f("\t%s %s", pluginapi.Camel(f.Name), g.typ(f.Type))
		if d != "" {
			g.f(" // %s", d)
		}
		g.f("\n")
	}
	g.f("}\n\n// On%s calls f for every %s.\nfunc On%s(f func(e *%s), options ...ListenOption) {\n\tlisten(%q, options, func(r *reader, w *writer) {\n\t\te := &%s{}\n", e.Name, name, e.Name, name, e.Key(), name)
	if e.Cancellable {
		g.f("\t\te.cancelled = r.bool()\n")
	} else {
		g.f("\t\tr.bool()\n")
	}
	changes := false
	for i, f := range e.Fields {
		changes = changes || f.Mutable
		if i > 0 && f.Since != "" {
			g.f("\t\tif len(r.b) > 0 {\n\t\t\te.%s = %s\n\t\t}\n", pluginapi.Camel(f.Name), g.read(f.Type))
			continue
		}
		g.f("\t\te.%s = %s\n", pluginapi.Camel(f.Name), g.read(f.Type))
	}
	g.f("\t\tf(e)\n")
	if !changes && !e.Cancellable {
		g.f("\t})\n}\n\n")
		return
	}
	g.f("\t\tw.bool(%s)\n", map[bool]string{true: "e.cancelled", false: "false"}[e.Cancellable])
	for _, f := range e.Fields {
		if f.Mutable {
			g.f("\t\t%s\n", g.write(f.Type, "e."+pluginapi.Camel(f.Name)))
		}
	}
	g.f("\t})\n}\n\n")
}
