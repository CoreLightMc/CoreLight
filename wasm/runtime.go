// Package wasm runs plugins that are WebAssembly modules. It knows how to load one, how to call it, and how to stop it when it uses
// too much memory or time. It knows nothing about the game; that's what package pluginhost is for.
//
// A module can only reach what the host gives it: there are no files, no network and no environment, and its memory is its own. So
// whatever happens in it, the server goes on. docs/api/abi.md describes how the two talk to each other.
package wasm

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
)

// Names that a module and the host agree on. They belong to the major version of the ABI, so a later one can exist beside it.
const (
	ImportModule   = "corelight_v1"
	exportBuffer   = "corelight_v1_buffer"
	exportDispatch = "corelight_v1_dispatch"
	importResult   = "result"
)

// Limits are what a plugin may use.
type Limits struct {
	Memory int           // MiB
	Call   time.Duration // for one call; the time in which it waits for other plugins doesn't count
	Start  time.Duration // the same for starting, loading, enabling and disabling
}

// Function is something that a plugin can call. It gets the arguments and returns the result. An error goes to the plugin.
// args are only valid during the call, and the result until the next one.
type Function func(i *Instance, args []byte) ([]byte, error)

// Module is a compiled plugin.
type Module struct {
	name     string
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
	limits   Limits
	log      *slog.Logger
}

var none = context.Background()

// Cache keeps compiled modules in a folder, so that a plugin that hasn't changed starts at once.
type Cache struct{ c wazero.CompilationCache }

// OpenCache opens or makes the folder.
func OpenCache(dir string) (*Cache, error) {
	c, err := wazero.NewCompilationCacheWithDir(dir)
	if err != nil {
		return nil, err
	}
	return &Cache{c}, nil
}

// Close must be called after all modules are closed.
func (c *Cache) Close() error { return c.c.Close(none) }

// Compile makes a module ready. functions are all that there are; the module only imports those that it uses. cache may be nil.
func Compile(name string, code []byte, functions map[string]Function, limits Limits, cache *Cache, log *slog.Logger) (_ *Module, err error) {
	code, err = metered(code)
	if err != nil {
		return nil, err
	}
	conf := wazero.NewRuntimeConfig().WithMemoryLimitPages(uint32(limits.Memory) << 4).WithDebugInfoEnabled(false)
	if cache != nil {
		conf = conf.WithCompilationCache(cache.c)
	}
	m := &Module{name: name, limits: limits, log: log, runtime: wazero.NewRuntimeWithConfig(none, conf)}
	defer func() {
		if err != nil {
			m.Close()
		}
	}()
	if m.compiled, err = m.runtime.CompileModule(none, code); err != nil {
		return nil, err
	}
	if err := m.check(functions); err != nil {
		return nil, err
	}
	if _, err := wasi_snapshot_preview1.Instantiate(none, m.runtime); err != nil {
		return nil, err
	}
	pause := func(ctx context.Context, _ api.Module, _ []uint64) { ctx.Value(instanceKey{}).(*Instance).pause() }
	_, err = m.runtime.NewHostModuleBuilder(meterModule).NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(pause), nil, nil).Export(meterFunction).Instantiate(none)
	if err != nil {
		return nil, err
	}
	i32 := api.ValueTypeI32
	b := m.runtime.NewHostModuleBuilder(ImportModule)
	b.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(ctx context.Context, _ api.Module, stack []uint64) {
		ctx.Value(instanceKey{}).(*Instance).fetch(stack)
	}), []api.ValueType{i32, i32}, nil).Export(importResult)
	for _, d := range m.compiled.ImportedFunctions() {
		from, name, _ := d.Import()
		if from != ImportModule || name == importResult {
			continue
		}
		f := functions[name]
		b.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(ctx context.Context, _ api.Module, stack []uint64) {
			ctx.Value(instanceKey{}).(*Instance).serve(f, stack)
		}), []api.ValueType{i32, i32, i32, i32}, []api.ValueType{i32}).Export(name)
	}
	_, err = b.Instantiate(none)
	return m, err
}

// ErrOutdated is returned for a plugin that needs a newer version of the server.
var ErrOutdated = errors.New("it needs functions that this version of the server doesn't have")

func (m *Module) check(functions map[string]Function) error {
	have := m.compiled.ExportedFunctions()
	for _, n := range []string{exportBuffer, exportDispatch} {
		if have[n] == nil {
			return fmt.Errorf("the module has no function %s, so it isn't a plugin for this version of the API", n)
		}
	}
	if !signature(have[exportBuffer], []api.ValueType{api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}) ||
		!signature(have[exportDispatch], []api.ValueType{api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32}, []api.ValueType{api.ValueTypeI64}) {
		return errors.New("the module's functions for the server have the wrong types")
	}
	if len(m.compiled.ExportedMemories()) == 0 {
		return errors.New("the module doesn't export its memory")
	}
	var missing []string
	for _, d := range m.compiled.ImportedFunctions() {
		from, name, _ := d.Import()
		switch {
		case from == meterModule || from == wasi_snapshot_preview1.ModuleName:
		case from != ImportModule:
			return fmt.Errorf("the module wants %s from %q, which the server doesn't have", name, from)
		case name == importResult:
			if !signature(d, []api.ValueType{api.ValueTypeI32, api.ValueTypeI32}, nil) {
				return fmt.Errorf("the module uses the function %s with wrong types", name)
			}
		case functions[name] == nil:
			missing = append(missing, name)
		case !signature(d, []api.ValueType{api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}):
			return fmt.Errorf("the module uses the function %s with wrong types", name)
		}
	}
	if missing != nil {
		return fmt.Errorf("%w: %s", ErrOutdated, strings.Join(missing, ", "))
	}
	return nil
}

func signature(f api.FunctionDefinition, in, out []api.ValueType) bool {
	return bytes.Equal(f.ParamTypes(), in) && bytes.Equal(f.ResultTypes(), out)
}

// Close frees everything. No instance may be running.
func (m *Module) Close() { m.runtime.Close(none) }

// ---- instances

type instanceKey struct{}

// Instance is a running plugin.
type Instance struct {
	// Data is for the host.
	Data any

	m        *Module
	ctx      context.Context
	mod      api.Module
	turn     turn
	calls    []api.Function // one for each call that lies on top of others
	depth    int
	caller   *Caller // who is in it now
	deadline time.Time
	buffer   api.Function
	at, room uint32 // the module's buffer for messages
	pending  []byte // a result that the module has yet to fetch
	dead     error
	output   output
}

// Crash is the error of a plugin that can't go on: it has panicked, or it was stopped.
type Crash struct {
	Reason string
	Trace  string // may be empty
}

func (c *Crash) Error() string { return c.Reason }

// ErrDead is returned for calls after a crash.
var ErrDead = errors.New("the plugin has crashed")

// maxDepth is how many calls can lie on top of each other: a plugin causes an event, whose handler causes another one, ...
const maxDepth = 24

// Start makes an instance. Its memory is fresh.
func (m *Module) Start(data any, by *Caller) (*Instance, error) {
	i := &Instance{m: m, Data: data}
	i.ctx = context.WithValue(none, instanceKey{}, i)
	i.output = output{log: m.log}
	i.deadline = time.Now().Add(m.limits.Start)
	i.caller = by
	conf := wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize").
		WithStdout(&i.output).WithStderr(&i.output).WithRandSource(rand.Reader).WithSysWalltime().WithSysNanotime()
	mod, err := m.runtime.InstantiateModule(i.ctx, m.compiled, conf)
	if err != nil {
		return nil, i.crash(err)
	}
	i.mod = mod
	i.buffer = mod.ExportedFunction(exportBuffer)
	return i, nil
}

// Close ends the instance. It must not be in a call.
func (i *Instance) Close() {
	if i.dead == nil {
		i.dead = ErrDead
	}
	i.output.flush()
	i.mod.Close(none)
}

// Dead tells whether the plugin has crashed or was closed.
func (i *Instance) Dead() bool { return i.dead != nil }

// Caller is who is in the plugin now. It's for functions that the plugin calls.
func (i *Instance) Caller() *Caller { return i.caller }

// Depth is how many calls lie on top of each other now.
func (i *Instance) Depth() int { return i.depth }

// Enter waits until nobody else is in the plugin. It can be entered again by the same Caller. After it Leave must be called.
func (i *Instance) Enter(by *Caller) error { return i.turn.take(by) }

// TryEnter is Enter without waiting. If somebody else is in the plugin, it returns the name of that Caller, or of the one that it waits
// for in turn.
func (i *Instance) TryEnter(by *Caller) (in string, ok bool) { return i.turn.try(by) }

// Leave lets others in.
func (i *Instance) Leave() { i.turn.leave() }

// Call gives the plugin a message and returns its answer, which is valid until the next call. The Caller must have entered.
// kind and id tell what the message is about; the two sides agree on that. start is for the longer limit.
func (i *Instance) Call(by *Caller, start bool, kind, id uint32, message []byte) (answer []byte, err error) {
	if i.dead != nil {
		return nil, ErrDead
	}
	if i.depth >= maxDepth {
		return nil, fmt.Errorf("%d calls lie on top of each other; the plugin seems to cause the same event again and again", i.depth)
	}
	begin := time.Now()
	limit := i.m.limits.Call
	if start {
		limit = i.m.limits.Start
	}
	was, caller := i.deadline, i.caller
	i.deadline, i.caller = begin.Add(limit), by
	i.depth++
	defer func() {
		i.depth--
		// Whoever is below hasn't used this time.
		i.deadline, i.caller = was.Add(time.Since(begin)), caller
	}()
	n := uint32(len(message))
	if n > i.room {
		size := max(4096, n+n/2)
		r, err := i.buffer.Call(i.ctx, uint64(size))
		if err != nil {
			return nil, i.crash(err)
		}
		if i.at, i.room = uint32(r[0]), size; uint64(i.at)+uint64(size) > uint64(i.mod.Memory().Size()) || i.at == 0 {
			return nil, i.crash(errors.New("the plugin has no room for messages"))
		}
	}
	if n > 0 {
		i.mod.Memory().Write(i.at, message)
	}
	if i.depth > len(i.calls) {
		i.calls = append(i.calls, i.mod.ExportedFunction(exportDispatch))
	}
	var stack [3]uint64
	stack[0], stack[1], stack[2] = uint64(kind), uint64(id), uint64(n)
	if err := i.calls[i.depth-1].CallWithStack(i.ctx, stack[:]); err != nil {
		return nil, i.crash(err)
	}
	if stack[0] == 0 {
		return nil, nil
	}
	answer, ok := i.mod.Memory().Read(uint32(stack[0]>>32), uint32(stack[0]))
	if !ok {
		return nil, i.crash(errors.New("the plugin's answer isn't in its memory"))
	}
	return answer, nil
}

var errTime = errors.New("it took too long")

// pause is called by the module now and then.
func (i *Instance) pause() {
	if time.Now().After(i.deadline) {
		panic(errTime)
	}
}

// Waited gives the plugin time back that it had to wait through no fault of its own.
func (i *Instance) Waited(d time.Duration) { i.deadline = i.deadline.Add(d) }

// MostMessage is how long arguments may be: enough for a resource pack, and too little to use up the memory of the server.
const MostMessage = 64 << 20

// serve runs a function for the module: (address, length, address for the result, room there) -> length of the result, or for an
// error minus its length, minus one. If the result is longer than the room, the module fetches it.
func (i *Instance) serve(f Function, stack []uint64) {
	if i.mod == nil {
		panic(errors.New("the server's functions can't be used before the plugin is loaded"))
	}
	i.pause()
	args, ok := i.mod.Memory().Read(uint32(stack[0]), uint32(stack[1]))
	if !ok || len(args) > MostMessage {
		panic(errors.New("the arguments of a function aren't in the plugin's memory"))
	}
	to, room := uint32(stack[2]), uint32(stack[3])
	result, err := f(i, args)
	if i.dead != nil { // it crashed in a call that this one has caused
		panic(ErrDead)
	}
	if err != nil {
		result = []byte(err.Error())
	}
	if uint32(len(result)) > room {
		i.pending = append(i.pending[:0], result...)
	} else if len(result) > 0 && !i.mod.Memory().Write(to, result) {
		panic(errors.New("the place for a result isn't in the plugin's memory"))
	}
	n := int32(len(result))
	if err != nil {
		n = -n - 1
	}
	stack[0] = api.EncodeI32(n)
}

func (i *Instance) fetch(stack []uint64) {
	b := i.pending
	if n := uint32(stack[1]); n < uint32(len(b)) {
		b = b[:n]
	}
	if !i.mod.Memory().Write(uint32(stack[0]), b) {
		panic(errors.New("the place for a result isn't in the plugin's memory"))
	}
	if i.pending = i.pending[:0]; cap(i.pending) > 1<<20 {
		i.pending = nil
	}
}

func (i *Instance) crash(err error) error {
	i.output.flush()
	reason, trace, _ := strings.Cut(err.Error(), "wasm stack trace:")
	c := &Crash{Reason: strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(reason), "(recovered by wazero)")), Trace: strings.TrimRight(trace, "\n")}
	var exit *sys.ExitError
	switch {
	case errors.Is(err, errTime):
		limit := i.m.limits.Call
		if i.depth == 0 {
			limit = i.m.limits.Start
		}
		c.Reason = fmt.Sprintf("it was stopped because it needed more than %v", limit)
	case errors.As(err, &exit):
		c.Reason = "it has ended itself"
		if last := i.output.last; last != "" {
			c.Reason += ": " + last
		}
	case errors.Is(err, ErrDead):
		return ErrDead
	case i.output.last != "": // the module has said why
		c.Reason = i.output.last
	default:
		c.Reason = strings.TrimPrefix(c.Reason, "wasm error: ")
	}
	if i.dead == nil {
		i.dead = c
	}
	return c
}

// output writes what the module prints to the log, line by line.
type output struct {
	log  *slog.Logger
	line []byte
	last string
}

const longestLine = 4096

func (o *output) Write(b []byte) (int, error) {
	n := len(b)
	for len(b) > 0 {
		end := bytes.IndexByte(b, '\n')
		if end < 0 {
			end = len(b)
		}
		if room := longestLine - len(o.line); room > 0 {
			o.line = append(o.line, b[:min(room, end)]...)
		}
		if end == len(b) {
			break
		}
		o.flush()
		b = b[end+1:]
	}
	return n, nil
}

func (o *output) flush() {
	line := strings.TrimRight(string(o.line), "\r")
	o.line = o.line[:0]
	if strings.TrimSpace(line) == "" {
		return
	}
	if strings.HasPrefix(line, "panic: ") || strings.HasPrefix(line, "fatal error: ") {
		o.last = line
	}
	o.log.Info(line)
}
