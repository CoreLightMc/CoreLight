package wasm

import (
	"bytes"
	"errors"
	"fmt"
)

// Native code can't be interrupted from outside, so a plugin that never returns would stop a world for good, and the garbage
// collector with it. That's why every module gets a counter before it's compiled: each round of a loop and each call of a function
// takes one from it, and when it reaches zero the module calls the host, which looks at the clock.
//
// The runtime has something like it built in, but leaves the module for the host in every single round. Measured with loops that
// do little, that makes them 15 to 30 times slower, the counter about 1.2 times.

const (
	meterModule   = "corelight_meter"
	meterFunction = "pause"
	// meterSteps is how many rounds and calls there are between two looks at the clock: usually less than a millisecond.
	meterSteps = 1 << 17
)

const (
	sectionCustom   = 0
	sectionType     = 1
	sectionImport   = 2
	sectionFunction = 3
	sectionGlobal   = 6
	sectionExport   = 7
	sectionStart    = 8
	sectionElement  = 9
	sectionCode     = 10
)

type section struct {
	id   byte
	body []byte
}

var magic = []byte("\x00asm\x01\x00\x00\x00")

func sections(module []byte) ([]section, error) {
	if !bytes.HasPrefix(module, magic) {
		return nil, errors.New("this isn't a WebAssembly module")
	}
	r := &reader{b: module[len(magic):]}
	var out []section
	for len(r.b) > 0 && r.err == nil {
		id := r.byte()
		out = append(out, section{id, r.take(r.u32())})
	}
	return out, r.err
}

func join(list []section) []byte {
	out := bytes.Clone(magic)
	for _, s := range list {
		out = append(out, s.id)
		out = appendU32(out, uint32(len(s.body)))
		out = append(out, s.body...)
	}
	return out
}

// CustomSection returns the content of a custom section, or nil.
func CustomSection(module []byte, name string) []byte {
	list, err := sections(module)
	if err != nil {
		return nil
	}
	for _, s := range list {
		if s.id == sectionCustom {
			r := &reader{b: s.body}
			if string(r.take(r.u32())) == name && r.err == nil {
				return r.b
			}
		}
	}
	return nil
}

// WithCustomSection returns the module with a custom section, in place of one with the same name.
func WithCustomSection(module []byte, name string, content []byte) ([]byte, error) {
	list, err := sections(module)
	if err != nil {
		return nil, err
	}
	out := list[:0:0]
	for _, s := range list {
		r := &reader{b: s.body}
		if s.id != sectionCustom || string(r.take(r.u32())) != name {
			out = append(out, s)
		}
	}
	body := append(appendU32(nil, uint32(len(name))), name...)
	return join(append(out, section{sectionCustom, append(body, content...)})), nil
}

// metered adds the counter to a module.
func metered(module []byte) (_ []byte, err error) {
	defer func() { // the module comes from outside, so nothing in it can be relied upon
		if r := recover(); r != nil {
			err = fmt.Errorf("broken module: %v", r)
		}
	}()
	list, err := sections(module)
	if err != nil {
		return nil, err
	}
	m := &meter{}
	if err := m.count(list); err != nil {
		return nil, err
	}
	var out []section
	added := map[byte]bool{}
	add := func(id byte) { // sections must be in order
		for _, n := range []byte{sectionType, sectionImport, sectionGlobal} {
			if !added[n] && id > n {
				added[n] = true
				out = append(out, section{n, m.extend(n, []byte{0})})
			}
		}
	}
	for _, s := range list {
		if s.id == sectionCustom {
			if n := (&reader{b: s.body}); string(n.take(n.u32())) == "name" {
				if b, err := m.names(n.b); err == nil {
					out = append(out, section{sectionCustom, append([]byte("\x04name"), b...)})
				}
				continue
			}
			out = append(out, s)
			continue
		}
		order := s.id
		if s.id > sectionCode+2 {
			return nil, fmt.Errorf("unknown section %d", s.id)
		}
		if s.id == 12 { // the count of data segments, which comes before the code
			order = sectionElement
		}
		add(order)
		switch s.id {
		case sectionType, sectionImport, sectionGlobal:
			added[s.id] = true
			s.body = m.extend(s.id, s.body)
		case sectionExport:
			s.body = m.exports(s.body)
		case sectionStart:
			s.body = appendU32(nil, m.function((&reader{b: s.body}).u32()))
		case sectionElement:
			s.body = m.elements(s.body)
		case sectionCode:
			s.body = m.code(s.body)
		}
		if m.err != nil {
			return nil, m.err
		}
		out = append(out, s)
	}
	return join(out), nil
}

type meter struct {
	types, functions, globals uint32 // how many there are, the last two with the imported ones
	imported                  uint32 // functions
	err                       error
}

func (m *meter) fail(format string, a ...any) {
	if m.err == nil {
		m.err = fmt.Errorf(format, a...)
	}
}

// function is the new number of a function: the added import comes before all functions of the module's own.
func (m *meter) function(n uint32) uint32 {
	if n >= m.imported {
		n++
	}
	return n
}

func (m *meter) count(list []section) error {
	for _, s := range list {
		r := &reader{b: s.body}
		switch s.id {
		case sectionType:
			m.types = r.u32()
		case sectionImport:
			for range r.u32() {
				r.take(r.u32())
				r.take(r.u32())
				switch r.importType() {
				case 0:
					m.imported++
				case 3:
					m.globals++
				}
				if r.err != nil {
					return r.err
				}
			}
		case sectionGlobal:
			m.globals += r.u32()
		}
		if r.err != nil {
			return r.err
		}
	}
	return nil
}

// importType skips what is said about an import, and returns its kind: function, table, memory or global.
func (r *reader) importType() byte {
	kind := r.byte()
	switch kind {
	case 0:
		r.u32()
	case 1:
		r.byte()
		r.limits()
	case 2:
		r.limits()
	case 3:
		r.take(2)
	default:
		if r.err == nil {
			r.err = fmt.Errorf("unknown kind of import %d", kind)
		}
	}
	return kind
}

// extend puts one more thing at the end of a section that is a list.
func (m *meter) extend(id byte, body []byte) []byte {
	r := &reader{b: body}
	n := r.u32()
	out := append(appendU32(nil, n+1), r.b...)
	switch id {
	case sectionType:
		return append(out, 0x60, 0, 0)
	case sectionImport:
		out = append(appendU32(out, uint32(len(meterModule))), meterModule...)
		out = append(appendU32(out, uint32(len(meterFunction))), meterFunction...)
		return appendU32(append(out, 0), m.types)
	default: // a global: i32, can change
		out = append(out, 0x7f, 1, 0x41)
		return append(appendS32(out, meterSteps), 0x0b)
	}
}

func (m *meter) exports(body []byte) []byte {
	r := &reader{b: body}
	n := r.u32()
	out := appendU32(nil, n)
	for range n {
		name := r.take(r.u32())
		out = append(appendU32(out, uint32(len(name))), name...)
		kind, at := r.byte(), r.u32()
		if kind == 0 {
			at = m.function(at)
		}
		out = appendU32(append(out, kind), at)
	}
	m.done(r)
	return out
}

func (m *meter) done(r *reader) {
	if r.err != nil {
		m.fail("broken module: %w", r.err)
	}
}

func (m *meter) elements(body []byte) []byte {
	r := &reader{b: body}
	n := r.u32()
	out := appendU32(nil, n)
	for range n {
		kind := r.u32()
		if kind > 7 {
			m.fail("unknown kind of element segment %d", kind)
			return nil
		}
		out = appendU32(out, kind)
		if kind&1 == 0 { // it's put into a table at once
			if kind&2 != 0 {
				out = appendU32(out, r.u32())
			}
			out = m.constant(r, out)
		}
		if kind&3 != 0 {
			out = append(out, r.byte()) // what the elements are
		}
		count := r.u32()
		out = appendU32(out, count)
		for range count {
			if r.err != nil {
				break
			}
			if kind&4 != 0 {
				out = m.constant(r, out)
			} else {
				out = appendU32(out, m.function(r.u32()))
			}
		}
	}
	m.done(r)
	return out
}

// constant copies an expression that can be worked out before the module starts.
func (m *meter) constant(r *reader, out []byte) []byte {
	for r.err == nil {
		before := r.b
		op := r.byte()
		switch op {
		case 0x0b:
			return append(out, op)
		case 0xd2:
			out = appendU32(append(out, op), m.function(r.u32()))
			continue
		case 0x23:
			r.u32()
		case 0x41, 0x42:
			r.skipLEB()
		case 0x43:
			r.take(4)
		case 0x44:
			r.take(8)
		case 0xd0:
			r.byte()
		default:
			m.fail("instruction %#x in a constant", op)
			return out
		}
		out = append(out, before[:len(before)-len(r.b)]...)
	}
	return out
}

func (m *meter) code(body []byte) []byte {
	r := &reader{b: body}
	n := r.u32()
	out := appendU32(make([]byte, 0, len(body)+len(body)/4), n)
	// One less, and at zero start again and tell the host.
	tick := appendU32([]byte{0x23}, m.globals)                     // global.get
	tick = append(tick, 0x41, 1, 0x6b)                             // i32.const 1, i32.sub
	tick = appendU32(append(tick, 0x24), m.globals)                // global.set
	tick = appendU32(append(tick, 0x23), m.globals)                // global.get
	tick = append(tick, 0x45, 0x04, 0x40)                          // i32.eqz, if
	tick = appendS32(append(tick, 0x41), meterSteps)               // i32.const
	tick = appendU32(append(tick, 0x24), m.globals)                // global.set
	tick = append(appendU32(append(tick, 0x10), m.imported), 0x0b) // call, end
	var f []byte
	for range n {
		if r.err != nil {
			break
		}
		f = m.body(r.take(r.u32()), f[:0], tick)
		if m.err != nil {
			return nil
		}
		out = append(appendU32(out, uint32(len(f))), f...)
	}
	m.done(r)
	return out
}

func (m *meter) body(body, out, tick []byte) []byte {
	r := &reader{b: body}
	for range r.u32() { // the kinds of local variables
		r.u32()
		r.byte()
	}
	out = append(out, body[:len(body)-len(r.b)]...)
	start := len(out)
	calls := false
	copied := r.b // from here on it still has to be copied
	for len(r.b) > 0 && r.err == nil {
		at := r.b
		op := r.byte()
		switch {
		case op == 0x02 || op == 0x04 || op == 0x03: // block, if, loop
			if b := r.peek(); b == 0x40 || b >= 0x6f && b <= 0x7f {
				r.byte()
			} else {
				r.skipLEB()
			}
			if op == 0x03 {
				out = append(append(out, copied[:len(copied)-len(r.b)]...), tick...)
				copied = r.b
			}
		case op == 0x10 || op == 0xd2: // call, ref.func
			calls = calls || op == 0x10
			out = append(append(out, copied[:len(copied)-len(at)]...), op)
			out = appendU32(out, m.function(r.u32()))
			copied = r.b
		case op == 0x11: // call_indirect
			calls = true
			r.u32()
			r.u32()
		case op == 0x0c || op == 0x0d || op >= 0x20 && op <= 0x26 || op == 0xd0: // branches, variables, tables, ref.null
			r.skipLEB()
		case op == 0x0e: // br_table
			for range r.u32() {
				if r.err != nil {
					break
				}
				r.u32()
			}
			r.u32()
		case op == 0x1c: // select with types
			r.take(r.u32())
		case op >= 0x28 && op <= 0x3e: // memory
			r.u32()
			r.skipLEB()
		case op == 0x3f || op == 0x40:
			r.byte()
		case op == 0x41 || op == 0x42:
			r.skipLEB()
		case op == 0x43:
			r.take(4)
		case op == 0x44:
			r.take(8)
		case op <= 0x01 || op == 0x05 || op == 0x0b || op == 0x0f || op == 0x1a || op == 0x1b || op >= 0x45 && op <= 0xc4 || op == 0xd1:
		case op == 0xfc:
			switch sub := r.u32(); {
			case sub <= 7: // numbers
			case sub == 8 || sub == 10 || sub == 12 || sub == 14:
				r.u32()
				r.u32()
			case sub == 9 || sub == 11 || sub == 13 || sub <= 17:
				r.u32()
			default:
				m.fail("unknown instruction 0xfc %d", sub)
				return nil
			}
		case op == 0xfd:
			switch sub := r.u32(); {
			case sub <= 11 || sub == 92 || sub == 93:
				r.u32()
				r.skipLEB()
			case sub == 12 || sub == 13:
				r.take(16)
			case sub >= 21 && sub <= 34:
				r.byte()
			case sub >= 84 && sub <= 91:
				r.u32()
				r.skipLEB()
				r.byte()
			case sub > 255:
				m.fail("unknown instruction 0xfd %d", sub)
				return nil
			}
		default:
			m.fail("instruction %#x isn't supported", op)
			return nil
		}
	}
	m.done(r)
	out = append(out, copied...)
	if !calls { // it can only run on in a loop
		return out
	}
	out = append(out, tick...)
	copy(out[start+len(tick):], out[start:len(out)-len(tick)])
	copy(out[start:], tick)
	return out
}

// names keeps the functions' names right, for the reports about crashes. The names of variables are left out.
func (m *meter) names(body []byte) ([]byte, error) {
	r := &reader{b: body}
	var out []byte
	for len(r.b) > 0 && r.err == nil {
		id := r.byte()
		part := &reader{b: r.take(r.u32())}
		if id != 1 {
			continue
		}
		n := part.u32()
		list := appendU32(nil, n)
		for range n {
			if part.err != nil {
				return nil, part.err
			}
			list = appendU32(list, m.function(part.u32()))
			name := part.take(part.u32())
			list = append(appendU32(list, uint32(len(name))), name...)
		}
		out = append(appendU32(append(out, id), uint32(len(list))), list...)
	}
	return out, r.err
}

// ---- numbers and lists

type reader struct {
	b   []byte
	err error
}

var errShort = errors.New("it ends too soon")

func (r *reader) take(n uint32) []byte {
	if uint64(n) > uint64(len(r.b)) {
		r.b, r.err = nil, errShort
		return nil
	}
	out := r.b[:n:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) byte() byte {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *reader) peek() byte {
	if len(r.b) == 0 {
		return 0
	}
	return r.b[0]
}

func (r *reader) u32() uint32 {
	var v uint32
	for shift := 0; shift < 35; shift += 7 {
		b := r.byte()
		v |= uint32(b&0x7f) << shift
		if b < 0x80 {
			return v
		}
	}
	r.err = errors.New("a number is too long")
	return 0
}

func (r *reader) skipLEB() {
	for range 10 {
		if r.byte() < 0x80 {
			return
		}
	}
	r.err = errors.New("a number is too long")
}

func (r *reader) limits() {
	kind := r.byte()
	r.u32()
	if kind&1 != 0 {
		r.u32()
	}
}

func appendU32(b []byte, v uint32) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

func appendS32(b []byte, v int32) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v == 0 && c&0x40 == 0 || v == -1 && c&0x40 != 0 {
			return append(b, c)
		}
		b = append(b, c|0x80)
	}
}

// Imports returns the names of the host's functions that a module uses.
func Imports(module []byte) (names []string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("broken module: %v", r)
		}
	}()
	list, err := sections(module)
	if err != nil {
		return nil, err
	}
	for _, s := range list {
		if s.id != sectionImport {
			continue
		}
		r := &reader{b: s.body}
		for range r.u32() {
			from, name := string(r.take(r.u32())), string(r.take(r.u32()))
			r.importType()
			if from == ImportModule && name != importResult {
				names = append(names, name)
			}
			if r.err != nil {
				return nil, r.err
			}
		}
	}
	return names, nil
}
