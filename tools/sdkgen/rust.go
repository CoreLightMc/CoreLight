package main

import (
	"strings"

	"corelight/pluginapi"
)

type rustGen struct {
	text
	a *pluginapi.API
}

func rustSDK(a *pluginapi.API) string {
	g := rustGen{a: a}
	g.f("// %s\n\nuse crate::wire::*;\nuse crate::{Listen, Result};\n\n", generated)
	g.f("/// The version of the plugin API that this SDK was made for.\npub const API_VERSION: &str = %q;\n\n", a.Version)
	g.f("#[link(wasm_import_module = \"corelight_v1\")]\nextern \"C\" {\n")
	for _, f := range a.Functions() {
		g.f("    fn %s(args: *const u8, length: u32, result: *mut u8, room: u32) -> i32;\n", f.Import())
	}
	g.f("}\n\n")
	for _, e := range a.Enums {
		g.comment("///", e.Doc)
		g.f("#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Hash)]\npub struct %s(pub i64);\n\n#[allow(non_upper_case_globals)]\nimpl %s {\n", e.Name, e.Name)
		for _, v := range e.Values {
			g.f("    pub const %s: %s = %s(%d);\n", v.Name, e.Name, e.Name, v.Number)
		}
		g.f("}\n\n")
	}
	for _, r := range a.Records {
		g.record(r)
	}
	for _, c := range a.Classes {
		g.comment("///", c.Doc)
		if c.Name == "Server" {
			g.f("pub struct Server;\n\n")
		} else {
			g.f("#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Hash)]\npub struct %s(pub(crate) i64);\n\n", c.Name)
		}
		g.f("impl %s {\n", c.Name)
		for i, f := range c.Functions {
			if i > 0 {
				g.f("\n")
			}
			g.function(f)
		}
		g.f("}\n\n")
	}
	for _, e := range a.Events {
		g.event(e)
	}
	return strings.TrimRight(g.String(), "\n") + "\n"
}

// typ is the type of a value that the plugin gets.
func (g *rustGen) typ(t pluginapi.Type) string {
	s, ok := map[string]string{"int": "i64", "float": "f64", "bool": "bool", "string": "String", "bytes": "Vec<u8>"}[t.Name]
	if !ok {
		s = t.Name
	}
	switch {
	case t.List:
		return "Vec<" + s + ">"
	case t.Optional:
		return "Option<" + s + ">"
	}
	return s
}

func (g *rustGen) copied(name string) bool {
	switch g.a.Kind(name) {
	case pluginapi.Basic:
		return name != "string" && name != "bytes"
	case pluginapi.RecordKind:
		return g.a.Record(name).Fixed
	}
	return true
}

// given is the type of a value that the plugin hands over.
func (g *rustGen) given(t pluginapi.Type) string {
	switch {
	case t.List && t.Name == "string":
		return "&[&str]"
	case t.List:
		return "&[" + g.typ(pluginapi.Type{Name: t.Name}) + "]"
	case t.Name == "string":
		return "&str"
	case t.Name == "bytes":
		return "&[u8]"
	case t.Optional:
		return "Option<" + t.Name + ">"
	case !g.copied(t.Name):
		return "&" + t.Name
	}
	return g.typ(t)
}

func (g *rustGen) read(t pluginapi.Type) string {
	one := t
	one.List, one.Optional = false, false
	switch {
	case t.List:
		return "r.list(|r| Ok(" + g.read(one) + "))?"
	case t.Optional && g.a.Kind(t.Name) == pluginapi.ClassKind:
		return "Some(" + g.read(one) + ").filter(|v| v.0 != 0)"
	case t.Optional:
		return "r.optional(|r| Ok(" + g.read(one) + "))?"
	case g.a.Kind(t.Name) == pluginapi.RecordKind:
		return t.Name + "::read(r)?"
	case g.a.Kind(t.Name) != pluginapi.Basic:
		return t.Name + "(r.int()?)"
	case t.Name == "string":
		return "r.str()?"
	}
	return "r." + t.Name + "()?"
}

// write is a statement that writes the place v: a variable or a field, or if ref is set, a reference.
func (g *rustGen) write(t pluginapi.Type, v string, ref bool) string {
	one := t
	one.List, one.Optional = false, false
	and := "&"
	if ref {
		and = ""
	}
	switch {
	case t.List && t.Name == "string":
		return "w.list(" + and + v + ", |w, v| w.str(v))"
	case t.List:
		return "w.list(" + and + v + ", |w, v| " + g.write(one, "v", true) + ")"
	case t.Optional && g.a.Kind(t.Name) == pluginapi.ClassKind:
		return "w.int(" + v + ".map_or(0, |v| v.0))"
	case t.Optional:
		return "w.optional(" + and + v + ", |w, v| " + g.write(one, "v", true) + ")"
	case g.a.Kind(t.Name) == pluginapi.RecordKind:
		return v + ".write(w)"
	case g.a.Kind(t.Name) != pluginapi.Basic:
		return "w.int(" + v + ".0)"
	case t.Name == "string" || t.Name == "bytes":
		return "w." + map[string]string{"string": "str", "bytes": "bytes"}[t.Name] + "(" + and + v + ")"
	case ref:
		return "w." + t.Name + "(*" + v + ")"
	}
	return "w." + t.Name + "(" + v + ")"
}

func (g *rustGen) record(r *pluginapi.Record) {
	g.comment("///", r.Doc)
	derive := "Clone, Debug, Default, PartialEq"
	if r.Fixed {
		derive = "Clone, Copy, Debug, Default, PartialEq"
	}
	g.f("#[derive(%s)]\npub struct %s {\n", derive, r.Name)
	for _, f := range r.Fields {
		if f.Doc != "" {
			g.f("    /// %s\n", f.Doc)
		}
		g.f("    pub %s: %s,\n", f.Name, g.typ(f.Type))
	}
	g.f("}\n\nimpl %s {\n    #[allow(dead_code)]\n    pub(crate) fn read(r: &mut Reader) -> Result<Self> {\n", r.Name)
	if !r.Fixed {
		g.f("        let end = r.begin()?;\n")
	}
	g.f("        let v = Self {\n")
	for i, f := range r.Fields {
		if !r.Fixed && i > 0 && f.Since != "" {
			g.f("            %s: if r.more(end) { %s } else { Default::default() },\n", f.Name, g.read(f.Type))
			continue
		}
		g.f("            %s: %s,\n", f.Name, g.read(f.Type))
	}
	g.f("        };\n")
	if !r.Fixed {
		g.f("        r.end(end)?;\n")
	}
	g.f("        Ok(v)\n    }\n\n    #[allow(dead_code)]\n    pub(crate) fn write(&self, w: &mut Writer) {\n")
	if !r.Fixed {
		g.f("        let at = w.begin();\n")
	}
	for _, f := range r.Fields {
		g.f("        %s;\n", g.write(f.Type, "self."+f.Name, false))
	}
	if !r.Fixed {
		g.f("        w.end(at);\n")
	}
	g.f("    }\n}\n\n")
}

func (g *rustGen) function(f *pluginapi.Function) {
	if f.Import() == "server_listen" { // only the functions of the events use it
		g.f("    pub(crate) fn listen(event: &str, listen: Listen, f: impl Fn(&mut Reader, &mut Writer) -> Result + 'static) -> Result {\n        call(\n            server_listen,\n            |w| {\n                w.str(event);\n                w.int(listen.priority.0);\n                w.bool(listen.cancelled);\n                w.callback(f);\n            },\n            |_| Ok(()),\n        )\n    }\n\n")
		return
	}
	doc := f.Doc
	if doc != "" {
		g.comment("    ///", doc)
	}
	var args []string
	if f.Class != "Server" {
		args = append(args, "self")
	}
	for _, p := range f.Params {
		n := param(p.Name, false)
		if !p.Type.Func {
			args = append(args, n+": "+g.given(p.Type))
			continue
		}
		var in []string
		for _, q := range p.Type.Params {
			in = append(in, g.typ(q.Type))
		}
		out := "Result"
		if p.Type.Returns != "" && p.Type.Returns != "error" {
			out = "Result<" + g.typ(pluginapi.Type{Name: p.Type.Returns}) + ">"
		}
		args = append(args, n+": impl "+map[bool]string{true: "FnOnce", false: "Fn"}[p.Type.Once]+"("+strings.Join(in, ", ")+") -> "+out+" + 'static")
	}
	out := "Result"
	if f.Returns != nil {
		out = "Result<" + g.typ(*f.Returns) + ">"
	}
	if len(args) > 7 {
		g.f("    #[allow(clippy::too_many_arguments)]\n")
	}
	g.f("    pub fn %s(%s) -> %s {\n        call(\n            %s,\n            |w| {\n", f.Name, strings.Join(args, ", "), out, f.Import())
	if f.Class != "Server" {
		g.f("                w.int(self.0);\n")
	} else if len(f.Params) == 0 {
		g.f("                let _ = w;\n")
	}
	for _, p := range f.Params {
		n := param(p.Name, false)
		if !p.Type.Func {
			ref := p.Type.List || !g.copied(p.Type.Name)
			g.f("                %s;\n", g.write(p.Type, n, ref))
			continue
		}
		g.f("                w.callback%s(move |r, w| {\n", map[bool]string{true: "_once"}[p.Type.Once])
		var in []string
		for _, q := range p.Type.Params {
			m := param(q.Name, false)
			g.f("                    let %s = %s;\n", m, g.read(q.Type))
			in = append(in, m)
		}
		if len(in) == 0 {
			g.f("                    let _ = r;\n")
		}
		call := n + "(" + strings.Join(in, ", ") + ")"
		switch p.Type.Returns {
		case "":
			g.f("                    let _ = w;\n                    %s\n", call)
		case "error":
			g.f("                    w.error(%s);\n                    Ok(())\n", call)
		default:
			g.f("                    let result = %s?;\n                    %s;\n                    Ok(())\n", call, g.write(pluginapi.Type{Name: p.Type.Returns}, "result", false))
		}
		g.f("                });\n")
	}
	g.f("            },\n            |r| {\n")
	if f.Returns == nil {
		g.f("                let _ = r;\n                Ok(())\n")
	} else {
		g.f("                Ok(%s)\n", g.read(*f.Returns))
	}
	g.f("            },\n        )\n    }\n")
}

func (g *rustGen) event(e *pluginapi.Event) {
	name := e.Name + "Event"
	g.comment("///", e.Doc)
	g.f("#[derive(Clone, Debug)]\npub struct %s {\n", name)
	if e.Cancellable {
		g.f("    cancelled: bool,\n")
	}
	changes := false
	for _, f := range e.Fields {
		d := f.Doc
		if f.Mutable {
			changes = true
			d = strings.TrimSuffix("can be changed; "+d, "; ")
		}
		if d != "" {
			g.f("    /// %s\n", d)
		}
		g.f("    pub %s: %s,\n", f.Name, g.typ(f.Type))
	}
	g.f("}\n\n")
	if e.Cancellable {
		g.f("impl %s {\n    /// Stops what the event is about.\n    pub fn cancel(&mut self) {\n        self.cancelled = true;\n    }\n\n    /// Lets it happen after all.\n    pub fn uncancel(&mut self) {\n        self.cancelled = false;\n    }\n\n    /// Tells whether the event is stopped.\n    pub fn cancelled(&self) -> bool {\n        self.cancelled\n    }\n}\n\n", name)
	}
	key := e.Key()
	g.f("/// Calls `f` for every [`%s`].\npub fn on_%s(f: impl Fn(&mut %s) -> Result + 'static) -> Result {\n    on_%s_at(Listen::default(), f)\n}\n\n", name, key, name, key)
	g.f("/// Is [`on_%s`] with another place in the order of all plugins.\npub fn on_%s_at(listen: Listen, f: impl Fn(&mut %s) -> Result + 'static) -> Result {\n    Server::listen(%q, listen, move |r, w| {\n", key, key, name, key)
	if e.Cancellable {
		g.f("        let cancelled = r.bool()?;\n")
	} else {
		g.f("        r.bool()?;\n")
	}
	g.f("        let mut e = %s {\n", name)
	if e.Cancellable {
		g.f("            cancelled,\n")
	}
	for i, f := range e.Fields {
		if i > 0 && f.Since != "" {
			g.f("            %s: if r.left() > 0 { %s } else { Default::default() },\n", f.Name, g.read(f.Type))
			continue
		}
		g.f("            %s: %s,\n", f.Name, g.read(f.Type))
	}
	g.f("        };\n        f(&mut e)?;\n")
	if changes || e.Cancellable {
		g.f("        w.bool(%s);\n", map[bool]string{true: "e.cancelled", false: "false"}[e.Cancellable])
		for _, f := range e.Fields {
			if f.Mutable {
				g.f("        %s;\n", g.write(f.Type, "e."+f.Name, false))
			}
		}
	} else {
		g.f("        let _ = w;\n")
	}
	g.f("        Ok(())\n    })\n}\n\n")
}
