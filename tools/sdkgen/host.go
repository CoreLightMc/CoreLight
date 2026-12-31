package main

import (
	"regexp"
	"slices"
	"strings"

	"corelight/pluginapi"
)

var usesServer = regexp.MustCompile(`\bs[.,)]`)

func host(a *pluginapi.API) string {
	h := hostGen{a: a}
	h.f("// %s\n\npackage pluginhost\n\nimport (\n", generated)
	h.f("\t\"time\"\n\n\t\"corelight/block\"\n\t\"corelight/effect\"\n\t\"corelight/item\"\n\t\"corelight/server\"\n\t\"corelight/world\"\n)\n\n")
	h.f("// APIVersion is the version of the plugin API.\nconst APIVersion = %q\n\n", a.Version)
	for _, e := range a.Enums {
		h.f("func (c *call) read%s() %s {\n\tv := c.r.int()\n\tswitch v {\n\tcase ", e.Name, e.Native)
		for i, v := range e.Values {
			if i > 0 {
				h.f(", ")
			}
			h.f("%d", v.Number)
		}
		h.f(":\n\tdefault:\n\t\tc.impossible(%q, v)\n\t}\n\treturn %s(v)\n}\n\n", e.Name, e.Native)
	}
	for _, r := range a.Records {
		h.record(r)
	}
	h.f("var functions = map[string]func(c *call){\n")
	for _, c := range a.Classes {
		for _, f := range c.Functions {
			if f.Import() != "server_listen" { // is written by hand
				h.function(f)
			}
		}
	}
	h.f("}\n\nvar listeners = map[string]func(l *life, priority server.Priority, all bool, cb *callback){\n")
	for _, e := range a.Events {
		h.event(e)
	}
	h.f("}\n")
	return h.String()
}

type hostGen struct {
	text
	a *pluginapi.API
}

// typ is the type of a value in the server.
func (h *hostGen) typ(t pluginapi.Type) string {
	var s string
	switch h.a.Kind(t.Name) {
	case pluginapi.EnumKind:
		s = h.a.Enum(t.Name).Native
	case pluginapi.RecordKind:
		if s = h.a.Record(t.Name).Native; s == "" {
			s = "wire" + t.Name
		}
	case pluginapi.ClassKind:
		if t.Name == "Block" && t.Optional {
			return "*block.ID"
		}
		return map[bool]string{true: "[]"}[t.List] + map[string]string{"Player": "*server.Player", "World": "*server.World", "Entity": "server.Entity",
			"Inventory": "*server.Inventory", "Menu": "*menu", "Task": "*task", "Block": "block.ID"}[t.Name]
	default:
		s = map[string]string{"int": "int", "float": "float64", "bool": "bool", "string": "string", "bytes": "[]byte"}[t.Name]
	}
	switch {
	case t.List:
		return "[]" + s
	case t.Optional:
		return "*" + s
	}
	return s
}

func (h *hostGen) read(t pluginapi.Type) string {
	one := t
	one.List, one.Optional = false, false
	switch {
	case t.List:
		return "readList(c, func() " + h.typ(one) + " { return " + h.read(one) + " })"
	case t.Name == "Block" && t.Optional:
		return "c.readBlockOrNone()"
	case h.a.Kind(t.Name) == pluginapi.ClassKind:
		if t.Name == "Player" || t.Name == "World" {
			return "c.read" + t.Name + "(" + map[bool]string{true: "true", false: "false"}[t.Optional] + ")"
		}
		return "c.read" + t.Name + "()"
	case t.Optional:
		return "readOptional(c, func() " + h.typ(one) + " { return " + h.read(one) + " })"
	case h.a.Kind(t.Name) != pluginapi.Basic:
		return "c.read" + t.Name + "()"
	case t.Name == "string":
		return "c.r.str()"
	}
	return "c.r." + t.Name + "()"
}

func (h *hostGen) write(t pluginapi.Type, v string) string {
	one := t
	one.List, one.Optional = false, false
	switch {
	case t.List:
		return "writeList(c, " + v + ", func(v " + h.typ(one) + ") { " + h.write(one, "v") + " })"
	case t.Name == "Block" && t.Optional:
		return "c.writeBlockOrNone(" + v + ")"
	case t.Optional && h.a.Kind(t.Name) != pluginapi.ClassKind:
		return "writeOptional(c, " + v + ", func(v " + h.typ(one) + ") { " + h.write(one, "v") + " })"
	case h.a.Kind(t.Name) == pluginapi.EnumKind:
		return "c.w.int(int(" + v + "))"
	case h.a.Kind(t.Name) != pluginapi.Basic:
		return "c.write" + t.Name + "(" + v + ")"
	case t.Name == "string":
		return "c.w.str(" + v + ")"
	}
	return "c.w." + t.Name + "(" + v + ")"
}

func (h *hostGen) record(r *pluginapi.Record) {
	if r.Fixed {
		return // they are written by hand
	}
	wire := "wire" + r.Name
	h.f("type %s struct {\n", wire)
	for _, f := range r.Fields {
		h.f("\t%s %s\n", pluginapi.Camel(f.Name), h.typ(f.Type))
	}
	h.f("}\n\n")
	native, result, from := wire, "v", "v"
	if r.Native != "" {
		native, result, from = r.Native, "c.from"+r.Name+"(v)", "c.to"+r.Name+"(from)"
	}
	h.f("func (c *call) read%s() %s {\n\tvar v %s\n\tend := c.r.begin()\n", r.Name, native, wire)
	for i, f := range r.Fields {
		if i > 0 && f.Since != "" { // a plugin that was made before doesn't send it
			h.f("\tif c.r.more(end) {\n\t\tv.%s = %s\n\t}\n", pluginapi.Camel(f.Name), h.read(f.Type))
			continue
		}
		h.f("\tv.%s = %s\n", pluginapi.Camel(f.Name), h.read(f.Type))
	}
	h.f("\tc.r.end(end)\n\treturn %s\n}\n\n", result)
	if r.Native != "" {
		h.f("func (c *call) write%s(from %s) {\n\tv := %s\n", r.Name, native, from)
	} else {
		h.f("func (c *call) write%s(v %s) {\n", r.Name, native)
	}
	h.f("\tat := c.w.begin()\n")
	for _, f := range r.Fields {
		h.f("\t%s\n", h.write(f.Type, "v."+pluginapi.Camel(f.Name)))
	}
	h.f("\tc.w.end(at)\n}\n\n")
}

var receivers = map[string]string{"Player": "p", "World": "w", "Entity": "e", "Inventory": "inv", "Menu": "m", "Task": "t", "Block": "b"}

func (h *hostGen) function(f *pluginapi.Function) {
	h.f("\t%q: func(c *call) {\n", f.Import())
	if usesServer.MatchString(f.Native) {
		h.f("\t\ts := c.server()\n")
	}
	if v := receivers[f.Class]; v != "" {
		if f.Place == "here" && (f.Class == "Player" || f.Class == "World") {
			h.f("\t\t%s := c.read%sHere()\n", v, f.Class)
		} else {
			h.f("\t\t%s := %s\n", v, h.read(pluginapi.Type{Name: f.Class}))
		}
	}
	for _, p := range f.Params {
		name := param(p.Name, true)
		if p.Type.Func {
			h.f("\t\t%s := %s\n", name, h.callback(p.Type))
		} else {
			h.f("\t\t%s := %s\n", name, h.read(p.Type))
		}
	}
	switch f.Place {
	case "server":
		h.f("\t\tc.needServer()\n")
	case "load":
		h.f("\t\tc.needLoad()\n")
	}
	h.f("\t\tif c.failed() {\n\t\t\treturn\n\t\t}\n")
	switch {
	case f.Returns == nil && f.Fails:
		h.f("\t\tif err := %s; err != nil {\n\t\t\tc.refuse(err)\n\t\t}\n", f.Native)
	case f.Returns == nil:
		h.f("\t\t%s\n", f.Native)
	case f.Fails:
		h.f("\t\tv, err := %s\n\t\tif err != nil {\n\t\t\tc.refuse(err)\n\t\t\treturn\n\t\t}\n\t\t%s\n", f.Native, h.write(*f.Returns, "v"))
	case f.Returns.Optional && f.Returns.Name == "Block":
		h.f("\t\tif v, ok := %s; ok {\n\t\t\tc.writeBlock(v)\n\t\t} else {\n\t\t\tc.w.int(0)\n\t\t}\n", f.Native)
	case f.Returns.Optional && h.a.Kind(f.Returns.Name) != pluginapi.ClassKind:
		one := *f.Returns
		one.Optional = false
		h.f("\t\tv, ok := %s\n\t\tc.w.bool(ok)\n\t\tif ok {\n\t\t\t%s\n\t\t}\n", f.Native, h.write(one, "v"))
	default:
		h.f("\t\t%s\n", h.write(*f.Returns, f.Native))
	}
	h.f("\t},\n")
}

// callback is a function of the plugin that the server can call. It needs to know where it is.
func (h *hostGen) callback(t pluginapi.Type) string {
	var b strings.Builder
	var out string
	if t.Returns != "" && t.Returns != "error" {
		out = h.typ(pluginapi.Type{Name: t.Returns})
	}
	b.WriteString("func() func(at server.Spot")
	for _, p := range t.Params {
		b.WriteString(", " + param(p.Name, true) + " " + h.typ(p.Type))
	}
	signature := b.String()[len("func() "):]
	result := ") error"
	if out != "" {
		result = ") (result " + out + ", err error)"
	}
	b.WriteString(result + " {\n\t\t\tcb := c.readCallback(" + map[bool]string{true: "true", false: "false"}[t.Once] + ")\n\t\t\treturn " + signature + result + " {\n")
	if out != "" {
		b.WriteString("\t\t\t\terr = ")
	} else {
		b.WriteString("\t\t\t\treturn ")
	}
	b.WriteString("cb.call(at, func(c *call) {\n")
	for _, p := range t.Params {
		b.WriteString("\t\t\t\t\t" + h.write(p.Type, param(p.Name, true)) + "\n")
	}
	b.WriteString("\t\t\t\t}, ")
	switch {
	case out != "":
		b.WriteString("func(c *call) { result = " + h.read(pluginapi.Type{Name: t.Returns}) + " })\n\t\t\t\treturn result, err\n")
	case t.Returns == "error":
		b.WriteString("readError)\n")
	default:
		b.WriteString("nil)\n")
	}
	b.WriteString("\t\t\t}\n\t\t}()")
	return b.String()
}

func (h *hostGen) event(e *pluginapi.Event) {
	native := func(f pluginapi.Field) string {
		if f.Native != "" {
			return f.Native
		}
		return "e." + pluginapi.Camel(f.Name)
	}
	h.f("\t%q: func(l *life, priority server.Priority, all bool, cb *callback) {\n\t\tlisten(l, priority, all, cb,\n", e.Key())
	spot := "nil"
	if !e.Anywhere {
		i := slices.IndexFunc(e.Fields, func(f pluginapi.Field) bool {
			return !f.Type.Optional && !f.Type.List && (f.Type.Name == "Player" || f.Type.Name == "World" || f.Type.Name == "Entity")
		})
		if i >= 0 {
			f := e.Fields[i]
			spot = "func(e *" + e.Native + ") server.Spot { return " + map[string]string{"Player": "server.SpotOf(", "World": "server.SpotOf(", "Entity": "spotOfEntity("}[f.Type.Name] + native(f) + ") }"
		}
	}
	h.f("\t\t\t%s,\n\t\t\tfunc(c *call, e *%s) {\n", spot, e.Native)
	changes := false
	for _, f := range e.Fields {
		changes = changes || f.Mutable
		v := native(f)
		if f.Mutable {
			h.f("\t\t\t\tc.mark()\n")
		}
		switch {
		case f.Type.Optional && f.Type.Name == "Entity":
			h.f("\t\t\t\tif %s != nil {\n\t\t\t\t\tc.writeEntity(%s)\n\t\t\t\t} else {\n\t\t\t\t\tc.w.int(0)\n\t\t\t\t}\n", v, v)
		default:
			h.f("\t\t\t\t%s\n", h.write(f.Type, v))
		}
		if f.Mutable {
			h.f("\t\t\t\tc.mark()\n")
		}
	}
	h.f("\t\t\t},\n")
	if !changes {
		h.f("\t\t\tnil)\n\t},\n")
		return
	}
	h.f("\t\t\tfunc(c *call, e *%s) {\n", e.Native)
	for _, f := range e.Fields {
		if !f.Mutable {
			continue
		}
		if name, ok := strings.CutPrefix(native(f), "c."); ok { // c.chatFormat(e) has a c.setChatFormat(e, v)
			name = strings.TrimSuffix(name, "(e)")
			h.f("\t\t\t\tif !c.same() {\n\t\t\t\t\tc.set%s(e, %s)\n\t\t\t\t}\n", strings.ToUpper(name[:1])+name[1:], h.read(f.Type))
			continue
		}
		h.f("\t\t\t\tif !c.same() {\n\t\t\t\t\t%s = %s\n\t\t\t\t}\n", native(f), h.read(f.Type))
	}
	h.f("\t\t\t})\n\t},\n")
}
