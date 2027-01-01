package pluginhost

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"weak"

	"corelight/item"
	"corelight/server"
	"corelight/wasm"
)

// What a message to a plugin is about. The numbers belong to the ABI.
const (
	kindLoad = iota
	kindEnable
	kindDisable
	kindCallback
	kindForget
)

// Limits for what a plugin can make the server remember. They are far beyond what plugins need, and only there because a mistake in
// a plugin mustn't use up the memory of the server.
const (
	mostCallbacks = 200_000
	mostTasks     = 100_000
	mostMenus     = 10_000
)

// life is a plugin from its start to its end. After a crash a new one begins, with fresh memory.
type life struct {
	p       *Plugin
	i       *wasm.Instance
	ctx     *server.Context // nil while the plugin is loaded, before there's a server
	loading bool
	over    atomic.Bool
	enabled atomic.Bool

	// Only used by who is in the instance.
	frames  []*call // one for each call that lies on top of others
	hosting []*call // the same for what the plugin calls
	seen    map[int64]seenEntity
	bags    []seenInventory
	bagBase int64
	menus   map[int64]*menu
	last    int64 // number of a menu
	recipes []*item.Recipe
	leaves  []left
	lookAt  int
	packs   int

	provided map[string]provided // for other plugins; Host.mu

	callbacks atomic.Int64 // that the server still has
	mu        sync.Mutex
	forgotten []uint32 // callbacks that the plugin can forget
	tasks     map[int64]weak.Pointer[server.Task]
	lastTask  int64
}

type seenEntity struct {
	e  server.Entity
	at server.Spot
}

type seenInventory struct {
	inv *server.Inventory
	at  server.Spot
}

type provided func(at server.Spot, from string, data []byte) ([]byte, error)

func isCrash(err error) bool { return errors.As(err, new(*wasm.Crash)) || errors.Is(err, wasm.ErrDead) }

// caller is what is kept for each loop: it is in one plugin at a time, or in several that lie on top of each other.
type caller struct {
	wasm.Caller
	in *life
}

func callerAt(at server.Spot) *caller {
	kept := at.Kept()
	if kept == nil {
		return &caller{}
	}
	c, ok := (*kept).(*caller)
	if !ok {
		c = &caller{Caller: wasm.Caller{Name: at.Name()}}
		*kept = c
	}
	return c
}

// call is one call in one direction: a message to the plugin with its answer, or a function that the plugin calls.
type call struct {
	l       *life
	at      server.Spot
	r       reader
	w       writer
	err     error
	refused bool
	marks   []int // where in the message the fields begin that the plugin may change
	field   int
}

func (c *call) failed() bool { return c.err != nil || c.r.err != nil }

func (c *call) fail(err error) {
	if c.err == nil {
		c.err = err
	}
}

// refuse is for functions that can fail even if they are used as they should be. Players may read such errors, so they don't get the
// name of the function.
func (c *call) refuse(err error) {
	c.refused = c.refused || c.err == nil
	c.fail(err)
}

func (c *call) failf(format string, a ...any) { c.fail(fmt.Errorf(format, a...)) }

// mark is called before and after each field that the plugin may change.
func (c *call) mark() { c.marks = append(c.marks, len(c.w.b)) }

// same skips the next of these fields in the answer if the plugin hasn't changed it. So what the server had stays exactly as it was,
// and nothing needs to be read.
func (c *call) same() bool {
	was := c.w.b[c.marks[c.field]:c.marks[c.field+1]]
	c.field += 2
	if len(c.r.b) >= len(was) && string(c.r.b[:len(was)]) == string(was) {
		c.r.b = c.r.b[len(was):]
		return true
	}
	return false
}

func frame(list *[]*call, depth int) *call {
	for len(*list) <= depth {
		*list = append(*list, &call{})
	}
	c := (*list)[depth]
	if cap(c.w.b) > 1<<20 {
		c.w.b = nil
	}
	*c = call{w: writer{c.w.b[:0]}, marks: c.marks[:0]}
	return c
}

var (
	errOver   = errors.New("the plugin has ended")
	errAnswer = errors.New("the plugin's function has failed; the reason is in the log")
)

// send gives the plugin a message. write makes it and read, which may be nil, takes the answer.
func (l *life) send(at server.Spot, kind, id uint32, write, read func(c *call)) error {
	if l.over.Load() {
		return errOver
	}
	by := callerAt(at)
	below, begin := by.in, time.Now()
	if err := l.enter(at, by); err != nil {
		l.p.log.Error("the plugin was busy for too long, so a call to it is left out", "err", err)
		return err
	}
	by.in = l
	defer func() {
		by.in = below
		if below != nil && below != l { // the other plugin isn't to blame for the time
			below.i.Waited(time.Since(begin))
		}
		if l.i.Depth() == 0 {
			l.settle()
		}
		l.i.Leave()
	}()
	if l.over.Load() { // it may have crashed in the meantime
		return errOver
	}
	c := frame(&l.frames, l.i.Depth())
	c.l, c.at = l, at
	if write != nil {
		write(c)
	}
	answer, err := l.i.Call(&by.Caller, kind != kindCallback && kind != kindForget, kind, id, c.w.b)
	if err != nil {
		l.trouble(err)
		return err
	}
	if read != nil {
		c.r = reader{b: answer}
		read(c)
	}
	if c.r.err != nil && c.err == nil {
		c.err = c.r.err
	}
	return c.err
}

// enter waits until no other world is in the plugin, and has the timings show for how long.
func (l *life) enter(at server.Spot, by *caller) error {
	in, ok := l.i.TryEnter(&by.Caller)
	if ok {
		return nil
	}
	defer at.Waits(l.p.Name, in)()
	return l.i.Enter(&by.Caller)
}

// settle is called when nothing of the plugin runs any more.
func (l *life) settle() {
	clear(l.seen)
	l.bagBase += int64(len(l.bags))
	clear(l.bags)
	l.bags = l.bags[:0]
	if l.i.Dead() {
		l.i.Close()
		return
	}
	l.mu.Lock()
	ids := l.forgotten
	l.forgotten = nil
	l.mu.Unlock()
	for _, id := range ids {
		if _, err := l.i.Call(l.i.Caller(), false, kindForget, id, nil); err != nil {
			l.trouble(err)
			return
		}
	}
}

func (l *life) trouble(err error) {
	crash := new(wasm.Crash)
	if !errors.As(err, &crash) {
		if !errors.Is(err, wasm.ErrDead) {
			l.p.log.Error("a call to the plugin wasn't possible", "err", err)
		}
		return
	}
	if l.over.Swap(true) {
		return
	}
	args := []any{"reason", crash.Reason}
	if t := trace(crash.Trace); t != "" {
		args = append(args, "stack", t)
	}
	l.p.log.Error("the plugin has crashed", args...)
	if l.ctx != nil {
		l.p.crashed(l)
	}
}

// trace is where in the plugin it happened, if the module has names.
func trace(t string) string {
	var out []string
	for _, f := range strings.Split(t, "\n") {
		f, _, _ = strings.Cut(strings.TrimSpace(f), "(i") // the types of the arguments are no help
		f = strings.TrimSuffix(strings.TrimPrefix(f, "."), "()")
		if f != "" && !strings.HasPrefix(f, "$") && !strings.HasPrefix(f, "corelight_") && !strings.HasPrefix(f, "runtime.") && len(out) < 12 {
			out = append(out, f)
		}
	}
	return strings.Join(out, " < ")
}

// end is called when the plugin was disabled.
func (l *life) end() {
	if l.over.Swap(true) {
		return
	}
	by := callerAt(server.CurrentSpot())
	if l.i.Enter(&by.Caller) == nil {
		if l.i.Depth() == 0 {
			l.i.Close()
		}
		l.i.Leave()
	}
}

// ---- functions of the plugin that the server can call

// callback is one of them. The plugin keeps it under a number. When nothing in the server has it any more, the plugin is told to
// forget it as well.
type callback struct {
	l    *life
	id   uint32
	once bool
	used *atomic.Bool
}

// readCallback reads the number of a function that the plugin hands over.
func (c *call) readCallback(once bool) *callback {
	id := c.r.int()
	if c.failed() {
		return nil
	}
	if id <= 0 || id > 1<<32-1 {
		c.failf("%d isn't the number of a function", id)
		return nil
	}
	if c.l.callbacks.Add(1) > mostCallbacks {
		c.l.callbacks.Add(-1)
		c.failf("the plugin has left %d functions with the server, which is too much", mostCallbacks)
		return nil
	}
	used := new(atomic.Bool)
	cb := &callback{l: c.l, id: uint32(id), once: once, used: used}
	l := c.l
	runtime.AddCleanup(cb, func(id uint32) {
		l.callbacks.Add(-1)
		if l.over.Load() || used.Load() { // the plugin forgets what runs only once by itself
			return
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		l.forgotten = append(l.forgotten, id)
	}, cb.id)
	return cb
}

func (cb *callback) call(at server.Spot, write, read func(c *call)) error {
	if cb.once && cb.used.Swap(true) {
		return nil
	}
	return cb.l.send(at, kindCallback, cb.id, write, read)
}

// readError reads what a function of the plugin that can fail returns.
func readError(c *call) {
	switch {
	case len(c.r.b) == 0:
		c.fail(errAnswer)
	case c.r.bool():
		if text := c.r.str(); text == usage {
			c.fail(server.ErrUsage)
		} else {
			c.fail(errors.New(text))
		}
	}
}

// usage is how plugins say that a command was used wrongly.
const usage = "\x00usage"

// listen connects a function of the plugin with an event.
func listen[E any](l *life, p server.Priority, all bool, cb *callback, spot func(*E) server.Spot, write, change func(*call, *E)) {
	f := func(e *E) {
		at := server.Spot{}
		if spot != nil {
			at = spot(e)
		} else {
			at = server.CurrentSpot()
		}
		can, _ := any(e).(interface {
			Cancel()
			Uncancel()
			Cancelled() bool
		})
		cb.call(at, func(c *call) {
			c.w.bool(can != nil && can.Cancelled())
			write(c, e)
		}, func(c *call) {
			if len(c.r.b) == 0 { // the handler has changed nothing, or it has failed
				return
			}
			cancelled := c.r.bool()
			if change != nil {
				old := *e
				change(c, e)
				if c.failed() {
					*e = old
					l.p.log.Error("the answer to an event can't be used", "event", fmt.Sprintf("%T", e), "err", errors.Join(c.err, c.r.err))
					return
				}
			}
			switch {
			case can == nil || cancelled == can.Cancelled():
			case cancelled:
				can.Cancel()
			default:
				can.Uncancel()
			}
		})
	}
	if all {
		server.OnAll(l.ctx, p, f)
	} else {
		server.On(l.ctx, p, f)
	}
}

// ---- functions of the server that the plugin can call

// Functions are all functions that the server has for plugins.
func Functions() map[string]wasm.Function {
	out := make(map[string]wasm.Function, len(functions))
	for name, f := range functions {
		early := early[name]
		out[name] = func(i *wasm.Instance, args []byte) (_ []byte, err error) {
			l := i.Data.(*life)
			by := l.by()
			c := frame(&l.hosting, i.Depth())
			c.l, c.at, c.r = l, by, reader{b: args}
			if l.ctx == nil && !early {
				return nil, errors.New("this can't be used before the plugin is enabled")
			}
			defer func() {
				if r := recover(); r != nil { // for example a slot that doesn't exist
					err = fmt.Errorf("%s: %v", name, r)
				}
			}()
			f(c)
			if c.r.err != nil {
				c.fail(c.r.err)
			}
			if c.refused {
				return nil, c.err
			}
			if c.err != nil {
				return nil, fmt.Errorf("%s: %w", name, c.err)
			}
			return c.w.b, nil
		}
	}
	return out
}

// by is where the plugin runs now.
func (l *life) by() server.Spot { return l.frames[l.i.Depth()-1].at }

func (c *call) server() *server.Server {
	if c.l.ctx == nil {
		return nil // Functions has seen to it that nobody uses it
	}
	return c.l.ctx.Server
}

func (c *call) impossible(what string, v int) { c.failf("there is no %s with the number %d", what, v) }

func (c *call) needServer() {
	if !c.at.Server() {
		c.failf("this is only possible in the server's own loop; use Server.run")
	}
}

func (c *call) needLoad() {
	if !c.l.loading {
		c.failf("this is only possible while the plugin is loaded, before the server starts")
	}
}
