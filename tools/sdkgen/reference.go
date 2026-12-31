package main

import (
	"strings"

	"corelight/pluginapi"
)

func reference(a *pluginapi.API) string {
	t := text{}
	t.f("<!-- %s -->\n\n# API reference\n\n", generated)
	t.f("This is version %s of the plugin API: everything that a plugin can call. [Events](events.md) have a page of their own.\n\n", a.Version)
	t.f("Names are written here as in Rust. In Go they are in camel case: `held_item` is `HeldItem`, and `player.held_item()?` is `player.HeldItem()`. ")
	t.f("`T?` may be missing, which is `Option<T>` in Rust and a second result `ok` in Go. `[]T` is a list. ")
	t.f("**fails** means that the Go function returns an error as well; in Rust every function returns a `Result`.\n\n")
	t.f("The column *Where* tells where a function can be used ([Where code runs](guide.md#where-code-runs)):\n\n")
	t.f("| Where | Meaning |\n|---|---|\n| here | only where the player, world or entity is |\n| any | everywhere |\n| server | only in the server's own loop |\n| load | only while the plugin is loaded |\n\n")
	t.f("## Contents\n\n")
	for _, c := range a.Classes {
		t.f("- [%s](#%s)\n", c.Name, strings.ToLower(c.Name))
	}
	t.f("- [Values](#values)\n- [Constants](#constants)\n\n")
	for _, c := range a.Classes {
		t.f("## %s\n\n%s\n\n| Function | Where | |\n|---|---|---|\n", c.Name, c.Doc)
		for _, f := range c.Functions {
			if f.Import() == "server_listen" {
				continue // the SDKs have on_... instead
			}
			doc := f.Doc
			if f.Fails {
				doc = strings.TrimSpace("**fails** " + doc)
			}
			if f.Since != "" {
				doc += " *Since " + f.Since + ".*"
			}
			t.f("| `%s` | %s | %s |\n", signature(f), f.Place, cell(doc))
		}
		t.f("\n")
	}
	t.f("## Values\n\n")
	for _, r := range a.Records {
		t.f("### %s\n\n%s\n\n| Field | Type | |\n|---|---|---|\n", r.Name, r.Doc)
		for _, f := range r.Fields {
			t.f("| `%s` | `%s` | %s |\n", f.Name, typeText(f.Type), cell(since(f)))
		}
		t.f("\n")
	}
	t.f("## Constants\n\nIn Rust they are written `GameMode::Creative`, in Go `GameModeCreative`.\n\n")
	for _, e := range a.Enums {
		var names []string
		for _, v := range e.Values {
			names = append(names, "`"+v.Name+"`")
		}
		t.f("### %s\n\n%s\n\n%s\n\n", e.Name, e.Doc, strings.Join(names, ", "))
	}
	return strings.TrimRight(t.String(), "\n") + "\n"
}

func eventReference(a *pluginapi.API) string {
	t := text{}
	t.f("<!-- %s -->\n\n# Events\n\n", generated)
	t.f("All events of version %s of the plugin API. How to use them is explained in the [guide](guide.md#events).\n\n", a.Version)
	t.f("In Rust the event `PlayerJoin` is handled with `on_player_join(|e| ...)`, in Go with `corelight.OnPlayerJoin(func(e *corelight.PlayerJoinEvent) { ... })`. ")
	t.f("Fields marked *can be changed* have an effect if the handler changes them; changes of others are ignored. An event that *can be cancelled* has `cancel()`.\n\n")
	for _, e := range a.Events {
		t.f("## %s\n\n", e.Name)
		if e.Doc != "" {
			t.f("%s", e.Doc)
		}
		if e.Cancellable {
			t.f("%sIt can be cancelled.", map[bool]string{true: " "}[e.Doc != ""])
		}
		if e.Since != "" {
			t.f(" *Since %s.*", e.Since)
		}
		if e.Doc != "" || e.Cancellable {
			t.f("\n\n")
		}
		t.f("| Field | Type | |\n|---|---|---|\n")
		for _, f := range e.Fields {
			doc := since(f)
			if f.Mutable {
				doc = strings.TrimSuffix("*can be changed*; "+doc, "; ")
			}
			t.f("| `%s` | `%s` | %s |\n", f.Name, typeText(f.Type), cell(doc))
		}
		t.f("\n")
	}
	return strings.TrimRight(t.String(), "\n") + "\n"
}

func since(f pluginapi.Field) string {
	if f.Since != "" {
		return strings.TrimSpace(f.Doc + " *Since " + f.Since + ".*")
	}
	return f.Doc
}

func cell(s string) string { return strings.ReplaceAll(s, "|", "\\|") }

func signature(f *pluginapi.Function) string {
	s := f.Name + "(" + params(f.Params) + ")"
	if f.Returns != nil {
		s += " " + typeText(*f.Returns)
	}
	return s
}

func params(list []pluginapi.Field) string {
	var out []string
	for _, p := range list {
		out = append(out, p.Name+" "+typeText(p.Type))
	}
	return strings.Join(out, ", ")
}

func typeText(t pluginapi.Type) string {
	if t.Func {
		s := "func(" + params(t.Params) + ")"
		if t.Returns != "" {
			s += " " + t.Returns
		}
		return s
	}
	s := t.Name
	if t.List {
		s = "[]" + s
	}
	if t.Optional {
		s += "?"
	}
	return s
}
