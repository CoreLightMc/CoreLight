// Package corelight is for writing CoreLight plugins in Go. A plugin is a program that is built to WebAssembly and runs inside
// the server:
//
//	package main
//
//	import corelight "corelight/sdk/go"
//
//	func init() {
//		corelight.Register(corelight.Plugin{Enable: enable})
//	}
//
//	func enable() error {
//		corelight.OnPlayerJoin(func(e *corelight.PlayerJoinEvent) {
//			e.Player.Message("Hello, " + e.Player.Name())
//		})
//		return nil
//	}
//
//	func main() {}
//
// The guide is in docs/api of the server's source.
package corelight

import (
	"errors"
	"fmt"
	"runtime/debug"
	"strings"
)

// Plugin is what the server calls. All of it may be nil.
type Plugin struct {
	// Load is called before the server starts. Only here custom items, custom blocks and resource packs can be added.
	// There are no worlds and players yet.
	Load func() error
	// Enable starts the plugin. If it returns an error, the plugin stays off.
	Enable func() error
	// Disable is called when the server stops. What was made with the API ends by itself.
	Disable func()
}

var plugin Plugin

// Register tells the server about the plugin. Call it in an init function.
func Register(p Plugin) { plugin = p }

// Error is what went wrong in the server. Functions that return no error panic with it if they are used wrongly, for example for
// a player who is in another world. Such a panic ends the handler and is written to the log; the plugin goes on.
type Error struct{ Message string }

func (e *Error) Error() string { return e.Message }

// ErrUsage can be returned by commands that were used wrongly. The sender sees how it's done.
var ErrUsage = errors.New("\x00usage")

// Cancellable is part of events that can be stopped.
type Cancellable struct{ cancelled bool }

// Cancel stops what the event is about.
func (c *Cancellable) Cancel() { c.cancelled = true }

// Uncancel lets it happen after all.
func (c *Cancellable) Uncancel() { c.cancelled = false }

// Cancelled tells whether the event is stopped.
func (c *Cancellable) Cancelled() bool { return c.cancelled }

// ListenOption is something special about a handler.
type ListenOption func(*listener)

type listener struct {
	priority  Priority
	cancelled bool
}

// At gives a handler another place in the order of all plugins. The usual one is PriorityNormal.
func At(p Priority) ListenOption { return func(l *listener) { l.priority = p } }

// AlsoCancelled is for handlers that also want the events that others have cancelled.
func AlsoCancelled() ListenOption { return func(l *listener) { l.cancelled = true } }

func listen(event string, options []ListenOption, f func(r *reader, w *writer)) {
	l := listener{priority: PriorityNormal}
	for _, o := range options {
		o(&l)
	}
	w := arguments()
	w.str(event)
	w.int(int(l.priority))
	w.bool(l.cancelled)
	w.callback(false, f)
	call(hostServerListen, w)
}

// Log writes a line to the server's log.
func Log(a ...any) { Server.Log(LogLevelInfo, fmt.Sprint(a...)) }

// Logf is Log with a format.
func Logf(format string, a ...any) { Server.Log(LogLevelInfo, fmt.Sprintf(format, a...)) }

// ---- small things that make life easier

// Messagef is Message with a format.
func (h Player) Messagef(format string, a ...any) { h.Message(fmt.Sprintf(format, a...)) }

// Name is the player's name, or CONSOLE.
func (s Sender) Name() string {
	if s.Player.Exists() {
		return s.Player.Name()
	}
	return "CONSOLE"
}

// Message answers the sender.
func (s Sender) Message(text string) {
	if s.Player.Exists() {
		s.Player.Message(text)
	} else {
		Server.ConsoleMessage(text)
	}
}

// Messagef is Message with a format.
func (s Sender) Messagef(format string, a ...any) { s.Message(fmt.Sprintf(format, a...)) }

// HasPermission is always true for the console.
func (s Sender) HasPermission(name string) bool {
	return !s.Player.Exists() || s.Player.HasPermission(name)
}

// Add moves a point.
func (v Vec3) Add(o Vec3) Vec3 { return Vec3{v.X + o.X, v.Y + o.Y, v.Z + o.Z} }

// Sub is the way from o to v.
func (v Vec3) Sub(o Vec3) Vec3 { return Vec3{v.X - o.X, v.Y - o.Y, v.Z - o.Z} }

// Mul makes a way longer or shorter.
func (v Vec3) Mul(f float64) Vec3 { return Vec3{v.X * f, v.Y * f, v.Z * f} }

// Block is the block in which the point is.
func (v Vec3) Block() BlockPos { return BlockPos{floor(v.X), floor(v.Y), floor(v.Z)} }

func floor(f float64) int {
	n := int(f)
	if float64(n) > f {
		n--
	}
	return n
}

// Add moves the position.
func (p BlockPos) Add(x, y, z int) BlockPos { return BlockPos{p.X + x, p.Y + y, p.Z + z} }

// Middle is the point in the middle of the block's floor.
func (p BlockPos) Middle() Vec3 { return Vec3{float64(p.X) + 0.5, float64(p.Y), float64(p.Z) + 0.5} }

// Empty tells whether there's no item.
func (v Item) Empty() bool { return v.Count <= 0 || v.Name == "" }

// TagValue returns what a plugin has written on the item under a key.
func (v Item) TagValue(key string) (string, bool) {
	for _, t := range v.Tags {
		if t.Key == key {
			return t.Value, true
		}
	}
	return "", false
}

// WithTag returns the item with something written on it.
func (v Item) WithTag(key, value string) Item {
	tags := make([]Tag, 0, len(v.Tags)+1)
	for _, t := range v.Tags {
		if t.Key != key {
			tags = append(tags, t)
		}
	}
	v.Tags = append(tags, Tag{key, value})
	return v
}

// Fields of forms, for Player.SendForm.

// LabelField is a text.
func LabelField(text string) FormField { return FormField{Kind: FieldKindLabel, Text: text} }

// InputField is a field for text.
func InputField(text, hint, value string) FormField {
	return FormField{Kind: FieldKindInput, Text: text, Hint: hint, DefaultText: value}
}

// ToggleField is a switch.
func ToggleField(text string, on bool) FormField {
	return FormField{Kind: FieldKindToggle, Text: text, DefaultOn: on}
}

// SliderField chooses a number.
func SliderField(text string, min, max, step, value float64) FormField {
	return FormField{Kind: FieldKindSlider, Text: text, Min: min, Max: max, Step: step, DefaultNumber: value}
}

// DropdownField chooses from a list.
func DropdownField(text string, options []string, chosen int) FormField {
	return FormField{Kind: FieldKindDropdown, Text: text, Options: options, DefaultOption: chosen}
}

// ---- what the server calls

const (
	kindLoad = iota
	kindEnable
	kindDisable
	kindCallback
	kindForget
)

type callback struct {
	f    func(r *reader, w *writer)
	once bool
}

var (
	callbacks    = map[uint32]callback{}
	lastCallback uint32
)

func (w *writer) callback(once bool, f func(r *reader, w *writer)) {
	lastCallback++
	callbacks[lastCallback] = callback{f, once}
	w.int(int(lastCallback))
}

func handle(kind, id uint32, message []byte) (answer []byte) {
	w := &writer{}
	switch kind {
	case kindLoad:
		w.error(lifecycle("Load", plugin.Load))
	case kindEnable:
		w.error(lifecycle("Enable", plugin.Enable))
	case kindDisable:
		if plugin.Disable != nil {
			w.error(lifecycle("Disable", func() error { plugin.Disable(); return nil }))
		}
	case kindForget:
		delete(callbacks, id)
	case kindCallback:
		c, ok := callbacks[id]
		if !ok {
			return nil
		}
		if c.once {
			delete(callbacks, id)
		}
		// The message is in a buffer that calls on top of this one use as well, so a handler must have read it before it does
		// anything. The generated code does so.
		if !guard(func() { c.f(&reader{b: message}, w) }) {
			return nil // as if there was no handler
		}
	}
	return w.b
}

func lifecycle(what string, f func() error) (err error) {
	if f == nil {
		return nil
	}
	err = errors.New(what + " has panicked; the reason is in the log")
	guard(func() { err = f() })
	return err
}

// guard keeps a panic from ending the whole plugin.
func guard(f func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			Server.Log(LogLevelError, fmt.Sprintf("a function of the plugin has panicked: %v\n%s", r, stack()))
		}
	}()
	f()
	return true
}

// stack is where the panic was, without what the SDK and Go itself were doing.
func stack() string {
	var out []string
	lines := strings.Split(strings.TrimSpace(string(debug.Stack())), "\n")
	for i := 1; i+1 < len(lines); i += 2 {
		f := lines[i]
		if !strings.HasPrefix(f, "runtime") && !strings.HasPrefix(f, "panic(") && !strings.HasPrefix(f, "corelight/sdk/go.") {
			at, _, _ := strings.Cut(strings.TrimSpace(lines[i+1]), " +0x")
			out = append(out, "    "+f+" "+at)
		}
	}
	return strings.Join(out, "\n")
}
