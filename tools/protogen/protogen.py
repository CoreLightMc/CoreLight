"""Translates the PHP of NetherGamesMC/BedrockProtocol into the Go package `protocol`.

Usage: python protogen.py <BedrockProtocol/src> <output dir>
Needs: pip install tree-sitter tree-sitter-php

Inheritance and traits are flattened: every concrete class gets its own copy of what it inherits, so a
method of an abstract class that calls an overridden method needs no virtual dispatch in Go.
Classes in MANUAL and methods in MANUAL_METHODS are written by hand in protocol/*.go.
"""
import functools, io, os, re, subprocess, sys, tempfile, collections
import tree_sitter_php as tsphp
from tree_sitter import Language, Parser

PARSER = Parser(Language(tsphp.language_php()))
MANUAL = {
    'BitSet', 'PacketBatch', 'NetworkNbtSerializer', 'CacheableNbt', 'ItemTypeDictionary', 'PacketPool', 'DataPacket',
    'Packet', 'ClientboundPacket', 'ServerboundPacket', 'PacketHandlerInterface', 'PacketHandlerDefaultImplTrait',
    'PacketDecodeException', 'AvailableCommandsPacketAssembler', 'AvailableCommandsPacketDisassembler',
    'DisassembledAvailableCommandsData', 'EntityMetadataCollection', 'ItemStackExtraData', 'ItemStackExtraDataShield',
}
MANUAL_DIRS = ('types/login/',)
KEEP_LOGIN = {'AuthenticationType'}
MANUAL_METHODS = {
    ('CommonTypes', m) for m in ('getUUID', 'putUUID', 'getNbtRoot', 'getNbtCompoundRoot', 'readOptional', 'writeOptional',
    'readDoubleOptional', 'writeDoubleOptional', 'readList', 'writeList', 'legacyReadList', 'legacyColorFromString',
    'readMetadataProperty')
} | {('ItemStackRequestActionType', m) for m in ('fromLegacyId', 'fromPre1_26_60OuterId')} | {
    ('PersonaSkinPieceType', 'toJsonString'), ('RequestAbilityPacket', 'encodePayload'), ('LevelEventGenericPacket', 'decodePayload'),
    ('LevelEventGenericPacket', 'encodePayload'), ('LevelSoundEvent', 'toId'), ('LevelSoundEvent', 'toString'),
    ('CameraPreset', 'write'), ('CameraPresetsPacket', 'fromNBT'), ('CameraSetInstruction', 'parseVec3'), ('BiomeDefinitionListPacket', 'fromDefinitions'), ('BiomeDefinitionListPacket', 'buildDefinitionsFromData'), ('ShapedRecipe', 'decode')}
SKIP_METHODS = {'handle', '__get', '__set', 'jsonSerialize'}
RENAME = {('PrimitiveShapeTextPayload', 'write'): 'WriteFor'}  # has one argument more than the interface
KEYWORDS = set('type range map func len string package import default var int float64 int64 bool any cap new make copy append '
               'select chan go defer interface struct fallthrough const p in_ min max error byte rune true false nil uuid nbt math fmt ptr is'.split())
EXT = {  # PHP classes that are Go types written by hand
    'Vector3': ('val', 'Vector3'), 'Vector2': ('val', 'Vector2'), 'Color': ('val', 'Color'),
    'UuidInterface': ('val', 'uuid.UUID'), 'Uuid': ('val', 'uuid.UUID'),
    'CompoundTag': ('ref', '*nbt.Compound'), 'ListTag': ('ref', '*nbt.List'), 'Tag': ('ref', 'nbt.Tag'), 'TreeRoot': ('ref', 'nbt.Tag'),
    'ByteBufferReader': ('ref', '*Reader'), 'ByteBufferWriter': ('ref', '*Writer'),
    'CacheableNbt': ('ref', '*CacheableNbt'), 'BitSet': ('ref', '*BitSet'),
    'ItemStackExtraData': ('ref', '*ItemStackExtraData'),
}
EXT_PROPS = {'Vector3': {'x': 'float', 'y': 'float', 'z': 'float'}, 'Vector2': {'x': 'float', 'y': 'float'}}
EXT_METHODS = {
    ('*CacheableNbt', 'getEncodedNbt'): ('string',), ('*CacheableNbt', 'getRoot'): ('ref', 'nbt.Tag'),
    ('*BitSet', 'get'): ('bool',), ('*BitSet', 'getParts'): ('list', ('int',)), ('*BitSet', 'getLength'): ('int',),
    ('*BitSet', 'write'): ('void',), ('*BitSet', 'set'): ('void',), ('*BitSet', 'equals'): ('bool',),
    ('uuid.UUID', 'toString'): ('string',), ('uuid.UUID', 'equals'): ('bool',),
    ('Color', 'toARGB'): ('int',), ('Color', 'toRGBA'): ('int',), ('Color', 'getR'): ('int',), ('Color', 'getG'): ('int',), ('Color', 'getB'): ('int',), ('Color', 'getA'): ('int',),
    ('Vector3', 'getX'): ('float',), ('Vector3', 'getY'): ('float',), ('Vector3', 'getZ'): ('float',), ('Vector3', 'equals'): ('bool',),
    ('*Reader', 'readByteArray'): ('string',), ('*Reader', 'getUnreadLength'): ('int',), ('*Reader', 'getOffset'): ('int',),
    ('*Writer', 'writeByteArray'): ('void',), ('*Writer', 'getData'): ('string',),
    ('*nbt.Compound', 'equals'): ('bool',), ('nbt.Tag', 'equals'): ('bool',),
    ('Vector2', 'getX'): ('float',), ('Vector2', 'getY'): ('float',), ('Vector3', 'asVector3'): ('val', 'Vector3'),
    ('Vector3', 'getFloorX'): ('int',), ('Vector3', 'getFloorY'): ('int',), ('Vector3', 'getFloorZ'): ('int',), ('*Reader', 'setOffset'): ('void',),
    ('*nbt.Compound', 'getTag'): ('opt', ('ref', 'nbt.Tag')), ('*nbt.Compound', 'getCompoundTag'): ('opt', ('ref', '*nbt.Compound')),
    ('*nbt.Compound', 'setTag'): ('ref', '*nbt.Compound'),
}
for _k, _t in (('Byte', 'int'), ('Short', 'int'), ('Int', 'int'), ('Long', 'int'), ('Float', 'float'), ('Double', 'float'), ('String', 'string')):
    EXT_METHODS['*nbt.Compound', 'get' + _k] = (_t,); EXT_METHODS['*nbt.Compound', 'set' + _k] = ('ref', '*nbt.Compound')
LIMITS = {'UINT32_MAX': 0xffffffff, 'INT32_MIN': -0x80000000, 'INT32_MAX': 0x7fffffff, 'INT8_MIN': -128, 'INT8_MAX': 127, 'UINT8_MAX': 255, 'UINT16_MAX': 65535, 'INT16_MIN': -32768, 'INT16_MAX': 32767}
EXT_STATIC = {
    ('Color', 'fromARGB'): ('Color_FromARGB', ('val', 'Color')), ('Color', 'fromRGBA'): ('Color_FromRGBA', ('val', 'Color')),
    ('Uuid', 'fromString'): ('uuidFromString', ('val', 'uuid.UUID')), ('Uuid', 'isValid'): ('uuidIsValid', ('bool',)),
    ('Binary', 'signInt'): ('signInt', ('int',)), ('Binary', 'unsignInt'): ('unsignInt', ('int',)),
    ('Binary', 'signShort'): ('signShort', ('int',)), ('Binary', 'unsignShort'): ('unsignShort', ('int',)),
    ('Binary', 'signByte'): ('signByte', ('int',)), ('Binary', 'unsignByte'): ('unsignByte', ('int',)),
    ('Binary', 'flipIntEndianness'): ('flipIntEndianness', ('int',)),
    ('BitSet', 'read'): ('BitSet_Read', ('ref', '*BitSet')),
    ('CompoundTag', 'create'): ('nbt.NewCompound', ('ref', '*nbt.Compound')),
}
RW = {'Byte', 'LE', 'BE', 'VarInt'}
CLASSES = {}
WARN = collections.Counter()

def txt(n): return n.text.decode()
def up(s): return s[:1].upper() + s[1:]
def named(n): return [c for c in n.children if c.is_named and c.type != 'comment']

class Cls: pass
class Method: pass

# ---------------------------------------------------------------- types
UNK = ('unk',)
def nilable(t): return t[0] in ('obj', 'iface', 'ref', 'mixed', 'opt', 'null', 'func')
def opt(t):
    if t[0] in ('opt', 'null', 'mixed'): return t
    return ('opt', t)
def strip(t): return t[1] if t[0] == 'opt' else t
def go(t):
    k = t[0]
    if k == 'opt': return go(t[1]) if nilable(t[1]) else '*' + go(t[1])
    if k in ('obj',): return '*' + t[1]
    if k in ('iface', 'enum', 'ref', 'val'): return t[1]
    if k == 'list': return '[]' + go(t[1])
    if k == 'map': return 'map[%s]%s' % (go(t[1]), go(t[2]))
    if k == 'func': return 'func(%s) %s' % (', '.join(go(x) for x in t[1]), '' if t[2][0] == 'void' else go(t[2]))
    return {'int': 'int64', 'float': 'float64', 'string': 'string', 'bool': 'bool', 'void': '', 'never': '', 'mixed': 'any', 'null': 'any', 'unk': 'any'}[k]

@functools.lru_cache(None)
def ancestors(name):
    out, todo = [], [name]
    while todo:
        c = CLASSES.get(todo.pop(0))
        if not c: continue
        for x in ([c.parent] if c.parent else []) + c.ifaces:
            if x not in out: out.append(x); todo.append(x)
    return out
def common(a, b):
    if a == b: return a
    if a[0] in ('obj', 'iface') and b[0] in ('obj', 'iface'):
        for x in [a[1]] + ancestors(a[1]):
            if x in [b[1]] + ancestors(b[1]) and x in CLASSES and CLASSES[x].kind in ('abstract', 'interface'): return ('iface', x)
    return ('mixed',)
def join(a, b):
    if a == b or b[0] in ('unk', 'never'): return a
    if a[0] in ('unk', 'never'): return b
    if a[0] == 'null': return opt(b)
    if b[0] == 'null': return opt(a)
    if a[0] == 'opt' or b[0] == 'opt': return opt(join(strip(a), strip(b)))
    if {a[0], b[0]} == {'int', 'float'}: return ('float',)
    if a[0] == b[0] == 'list': return ('list', join(a[1], b[1]))
    if a[0] == b[0] == 'map': return ('map', join(a[1], b[1]), join(a[2], b[2]))
    if a == ('list', UNK) and b[0] == 'map': return b
    if b == ('list', UNK) and a[0] == 'map': return a
    return common(a, b)

def split_top(s, seps):
    out, d, cur = [], 0, ''
    for ch in s:
        if ch in '<({[': d += 1
        if ch in '>)}]': d -= 1
        if ch in seps and d == 0: out.append(cur); cur = ''
        else: cur += ch
    return out + [cur]
def parse_type(s, cls, tmpl=()):
    s = s.strip()
    if s.startswith('?'): return opt(parse_type(s[1:], cls, tmpl))
    parts = [x.strip() for x in split_top(s, '|')]
    if len(parts) > 1:
        t = UNK
        for x in parts: t = join(t, parse_type(x, cls, tmpl))
        return t
    if s.startswith('(') and s.endswith(')'): return parse_type(s[1:-1], cls, tmpl)
    if s.endswith('[]'): return ('list', parse_type(s[:-2], cls, tmpl))
    if re.match(r'^\w+::\w+_\*$', s): return ('int',)  # one of the constants
    m = re.match(r'^([\w\\-]+)<(.*)>$', s, re.S)
    if m:
        a = split_top(m.group(2), ',')
        if m.group(1) in ('list', 'non-empty-list'): return ('list', parse_type(a[0], cls, tmpl))
        if m.group(1) in ('array', 'non-empty-array'):
            return ('list', parse_type(a[0], cls, tmpl)) if len(a) == 1 else ('map', parse_type(a[0], cls, tmpl), parse_type(a[1], cls, tmpl))
        if m.group(1) == 'int': return ('int',)
        if m.group(1) in ('class-string',): return ('string',)
        return parse_type(m.group(1), cls, tmpl)
    if s.startswith('array{'):
        t = UNK
        for x in split_top(s[6:-1], ','): t = join(t, parse_type(re.sub(r'^\s*\w+\??:', '', x), cls, tmpl))
        return ('list', t)
    s = s.split('\\')[-1]
    if cls and cls.ctx in CLASSES: s = CLASSES[cls.ctx].alias.get(s, s)
    prim = {'int': 'int', 'float': 'float', 'string': 'string', 'bool': 'bool', 'true': 'bool', 'false': 'bool', 'void': 'void', 'null': 'null', 'mixed': 'mixed', 'never': 'never', 'non-empty-string': 'string'}
    if s in prim: return (prim[s],)
    if s in ('self', 'static', '$this'): s = cls.ctx if cls else s
    if s == 'array': return ('list', UNK)
    if s in EXT: return EXT[s]
    if s in CLASSES:
        k = CLASSES[s].kind
        return ('enum', s) if k == 'enum' else ('iface', s) if k in ('abstract', 'interface') else ('obj', s)
    return UNK
def has_unk(t): return t == UNK or any(has_unk(x) for x in t[1:] if isinstance(x, tuple))
def doc_type(doc, tag, var, php, cls):
    """The PHPDoc type is only used where the PHP type says too little (arrays)."""
    base = parse_type(php, cls) if php else UNK
    if not has_unk(base) or not doc: return base
    for pre in ('phpstan-', ''):
        for m in re.finditer(r'@' + pre + tag + r'\s+(.+)', doc):
            line = m.group(1).strip().rstrip('*/').strip()
            if tag == 'param':
                mm = re.match(r'(.+?)\s+(?:&|\.\.\.)?\$' + var + r'\b', line)
                if not mm: continue
                line = mm.group(1)
            else:
                d, end = 0, len(line)
                for i, ch in enumerate(line):
                    if ch in '<({[': d += 1
                    elif ch in '>)}]': d -= 1
                    elif ch == ' ' and d == 0 and not line[i+1:i+2] in ('|',) and line[i-1] not in ('|', ':', ','): end = i; break
                line = line[:end]
            t = parse_type(line, cls)
            if not has_unk(t): return opt(t) if base[0] == 'opt' else t
    return base

# ---------------------------------------------------------------- loading
def load(root):
    for d, _, fs in os.walk(root):
        for f in sorted(fs):
            if not f.endswith('.php'): continue
            rel = os.path.relpath(os.path.join(d, f), root).replace('\\', '/')
            tree = PARSER.parse(open(os.path.join(d, f), 'rb').read()).root_node
            alias = {m.group(2): m.group(1) for m in re.finditer(r'^use [\w\\]*?(\w+) as (\w+);', txt(tree), re.M)}
            for n in tree.children:
                k = n.type.replace('_declaration', '')
                if k not in ('class', 'interface', 'trait', 'enum'): continue
                c = Cls(); c.name = c.ctx = f[:-4]; c.alias = alias; c.rel = rel; c.node = n; c.doc = doc_of(n)
                c.kind = 'abstract' if k == 'class' and any(x.type == 'abstract_modifier' for x in n.children) else k
                c.parent = None; c.ifaces = []; c.traits = []; c.consts = {}; c.props = {}; c.methods = {}; c.cases = []; c.backing = None
                for x in n.children:
                    if x.type == 'base_clause':
                        ns = [txt(y).split('\\')[-1] for y in named(x)]
                        if k == 'interface': c.ifaces = ns
                        else: c.parent = ns[0]
                    if x.type == 'class_interface_clause': c.ifaces = [txt(y).split('\\')[-1] for y in named(x)]
                    if k == 'enum' and x.type == 'primitive_type': c.backing = txt(x)
                CLASSES[c.name] = c
def doc_of(n):
    p = n.prev_sibling
    return txt(p) if p is not None and p.type == 'comment' and txt(p).startswith('/**') else ''
def members(c):
    body = c.node.child_by_field_name('body')
    for n in body.children:
        if n.type == 'const_declaration':
            for e in n.children:
                if e.type == 'const_element': c.consts[txt(e.children[0])] = (named(e)[-1], doc_of(n), c)
        elif n.type == 'enum_case': c.cases.append((txt(n.child_by_field_name('name')), n.child_by_field_name('value')))
        elif n.type == 'use_declaration': c.traits += [txt(x).split('\\')[-1] for x in named(n)]
        elif n.type == 'property_declaration':
            t = n.child_by_field_name('type')
            for e in n.children:
                if e.type == 'property_element':
                    nm = txt(e.children[0])[1:]; dv = named(e)[1] if len(named(e)) > 1 else None
                    c.props[nm] = dict(type=txt(t) if t else '', doc=doc_of(n), default=dv, static=any(x.type == 'static_modifier' for x in n.children), tag='var')
        elif n.type == 'method_declaration':
            m = Method(); m.name = txt(n.child_by_field_name('name')); m.node = n; m.doc = doc_of(n); m.owner = c
            m.static = any(x.type == 'static_modifier' for x in n.children); m.abstract = n.child_by_field_name('body') is None
            m.private = any(x.type == 'visibility_modifier' and txt(x) == 'private' for x in n.children)
            r = n.child_by_field_name('return_type'); m.ret = txt(r) if r else ''
            m.params = []
            for a in n.child_by_field_name('parameters').children:
                if a.type not in ('simple_parameter', 'property_promotion_parameter', 'variadic_parameter'): continue
                t = a.child_by_field_name('type'); nm = txt(a.child_by_field_name('name'))[1:]
                q = dict(name=nm, type=txt(t) if t else '', default=a.child_by_field_name('default_value'), variadic=a.type == 'variadic_parameter', ref=any(x.type == 'reference_modifier' for x in a.children), promoted=a.type == 'property_promotion_parameter')
                m.params.append(q)
                if q['promoted']: c.props[nm] = dict(type=q['type'], doc=m.doc, default=None, static=False, tag='param')
            c.methods[m.name] = m
@functools.lru_cache(None)
def find_method(cname, name):
    c = CLASSES.get(cname)
    if not c: return None
    if name in c.methods: return c.methods[name]
    for x in c.traits + ([c.parent] if c.parent else []) + (c.ifaces if c.kind in ('interface', 'abstract') else []):
        m = find_method(x, name)
        if m: return m
@functools.lru_cache(None)
def all_methods(cname):
    out = collections.OrderedDict(); c = CLASSES.get(cname)
    if not c: return out
    for x in ([c.parent] if c.parent else []) + (c.ifaces if c.kind != 'class' and c.kind != 'enum' else []) + c.traits: out.update(all_methods(x))
    out.update(c.methods); return out
@functools.lru_cache(None)
def all_props(cname):
    out = collections.OrderedDict(); c = CLASSES.get(cname)
    if not c or c.name == 'DataPacket': return out
    for x in ([c.parent] if c.parent else []) + c.traits: out.update(all_props(x))
    for k, v in c.props.items(): out[k] = v
    return out
@functools.lru_cache(None)
def find_const(cname, name):
    c = CLASSES.get(cname)
    if not c: return None
    if name in c.consts or any(n == name for n, _ in c.cases): return c
    for x in ([c.parent] if c.parent else []) + c.traits + c.ifaces:
        r = find_const(x, name)
        if r: return r
class Ctx:  # class context: a method of an abstract class or trait is translated for the class that uses it
    def __init__(s, name): s.ctx = name
@functools.lru_cache(None)
def prop_type(cname, name):
    p = all_props(cname).get(name)
    return doc_type(p['doc'], p['tag'], name, p['type'], Ctx(cname)) if p else UNK
def param_type(m, q, cname):
    t = doc_type(m.doc, 'param', q['name'], q['type'], Ctx(cname))
    if q['default'] is not None and txt(q['default']) == 'null': t = opt(t)
    return ('list', t) if q['variadic'] else t
def ret_type(m, cname):
    return doc_type(m.doc, 'return', '', m.ret, Ctx(cname)) if m.ret else ('void',)
@functools.lru_cache(None)
def field(cname, prop):
    g = up(prop); ms = {up(x) for x in all_methods(cname)}
    return g + '_' if g in ms or g in ('Encode', 'Decode', 'PID') else g
@functools.lru_cache(None)
def const_type(owner, name):
    c = CLASSES[owner]
    if any(n == name for n, _ in c.cases): return ('enum', owner)
    f = Fn(owner, None); f.quiet = True
    node, doc, _ = c.consts[name]
    t = doc_type(doc, 'var', '', 'array', c) if node.type == 'array_creation_expression' else None
    return t if t and not has_unk(t) else f.ex(node)[1]
def goname(v): return v + '_' if v in KEYWORDS else v

# ---------------------------------------------------------------- expressions and statements
class Fn:
    def __init__(s, cname, m, parent=None):
        s.c = cname; s.m = m; s.env = {}; s.quiet = False; s.narrow = {}; s.parent = parent; s.params = set(); s.ret = ('void',); s.maybe = set(); s.touched = set(); s.rets = UNK
    def warn(s, msg, n):
        if not s.quiet: WARN['%s: %s: %s' % (s.c, msg, txt(n)[:90].replace('\n', ' '))] += 1
    def cls(s, scope):
        return s.c if scope in ('self', 'static') else CLASSES[s.c].parent if scope == 'parent' else CLASSES[s.c].alias.get(scope.split('\\')[-1], scope.split('\\')[-1])
    def co(s, code, t, want, n=None):
        """Converts code of type t into the wanted type."""
        if want is None or t == want or want[0] in ('mixed', 'unk') or t[0] in ('unk', 'never'): return code
        if t[0] == 'null': return 'nil'
        if want[0] == 'opt':
            if t[0] == 'opt':
                if strip(t) == strip(want) or nilable(strip(t)): return code
            elif nilable(want[1]): return code
            else: return 'ptr[%s](%s)' % (go(want[1]), s.co(code, t, want[1], n))
        if t[0] == 'opt':
            return s.co(code if nilable(t[1]) else '(*%s)' % code, t[1], want, n)
        if want[0] == 'float' and t[0] == 'int': return 'float64(%s)' % code
        if want[0] == 'list' and t[0] == 'map': return 'mapValues(%s)' % code
        if want[0] == 'iface' and t[0] in ('obj', 'iface') or want[0] == 'ref' and t[0] == 'ref': return code
        if want[0] == t[0] == 'list' and has_unk(t): return code
        if want[0] == t[0] == 'list' and want[1][0] in ('iface', 'ref'): return 'convList[%s](%s)' % (go(want[1]), code)
        if want[0] == t[0] == 'list' and want[1] == ('float',) and t[1] == ('int',): return 'intsToFloats(%s)' % code
        if want[0] == 'map' and t[0] == 'list' and want[1] == ('int',): return 'listToMap(%s)' % code
        if want[0] in ('obj', 'ref', 'iface') and t[0] in ('iface', 'mixed', 'ref'): return '%s.(%s)' % (code, go(want))
        if n is not None: s.warn('cannot convert %s to %s' % (go(t), go(want)), n)
        return code
    def val(s, n, want=None):
        c, t = s.ex(n, want); return s.co(c, t, want, n)
    def nn(s, n):
        """The expression with its null taken away."""
        c, t = s.ex(n)
        if t[0] == 'opt': return (c if nilable(t[1]) else '(*%s)' % c), t[1]
        return c, t
    def iife(s, t, body): return 'func() %s { %s }()' % (go(t), body)

    def ex(s, n, want=None):
        key = txt(n) if n.type in ('variable_name', 'member_access_expression') else None
        if key and key in s.narrow:
            c, t = s.narrow[key]; return c, t
        f = getattr(s, 'x_' + n.type, None)
        if not f: s.warn('expression ' + n.type, n); return '/*%s*/nil' % n.type, UNK
        return f(n, want)
    def x_parenthesized_expression(s, n, w):
        c, t = s.ex(named(n)[0], w); return '(%s)' % c, t
    def x_integer(s, n, w): return txt(n).replace('_', ''), ('int',)
    def x_float(s, n, w): return txt(n), ('float',)
    def x_boolean(s, n, w): return txt(n).lower(), ('bool',)
    def x_null(s, n, w): return 'nil', ('null',)
    def x_string(s, n, w): return goquote(txt(n)[1:-1].replace("\\'", "'").replace('\\\\', '\\')), ('string',)
    def x_encapsed_string(s, n, w):
        fmt, args = '', []
        for c in n.children:
            if c.type == 'string_content': fmt += goquote(txt(c))[1:-1].replace('%', '%%')
            elif c.type == 'escape_sequence': fmt += {'\\$': '$', '\\"': '\\"'}.get(txt(c), txt(c)).replace('\\x', '\\x')
            elif c.is_named: a, t = s.nn(c); fmt += '%v'; args.append(a)
        return ('fmt.Sprintf("%s", %s)' % (fmt, ', '.join(args)) if args else '"%s"' % fmt.replace('%%', '%')), ('string',)
    def x_name(s, n, w):
        t = txt(n)
        if t in ('PHP_INT_MAX',): return 'math.MaxInt64', ('int',)
        if t == 'INF': return 'math.Inf(1)', ('float',)
        if t == 'PHP_INT_MIN': return 'math.MinInt64', ('int',)
        if t == 'NAN': return 'math.NaN()', ('float',)
        s.warn('constant', n); return t, UNK
    def x_variable_name(s, n, w):
        v = txt(n)[1:]
        if v == 'this': return 'p', ('enum' if CLASSES[s.c].kind == 'enum' else 'obj', s.c)
        f = s
        while f:
            if v in f.env: return goname(v), f.env[v]
            f = f.parent
        return goname(v), UNK
    def x_member_access_expression(s, n, w):
        o, name = n.child_by_field_name('object'), txt(n.child_by_field_name('name'))
        c, t = s.nn(o)
        if t[0] == 'enum':
            if name == 'value': return '%s(%s)' % (go((CLASSES[t[1]].backing,)), c), (CLASSES[t[1]].backing,)
            if name == 'name': return c + '.String()', ('string',)
        if t[0] == 'val' and name in EXT_PROPS.get(t[1], {}): return '%s.%s' % (c, up(name)), (EXT_PROPS[t[1]][name],)
        if t[0] == 'obj': return '%s.%s' % (c, field(t[1], name)), prop_type(t[1], name)
        s.warn('property of %s' % (t,), n); return '%s.%s' % (c, up(name)), UNK
    def x_class_constant_access_expression(s, n, w):
        a, name = named(n); name = txt(name)
        if a.type == 'variable_name': return 'fmt.Sprintf("%%T", %s)' % s.ex(a)[0], ('string',)
        cn = s.cls(txt(a))
        if name == 'class': return goquote(cn), ('string',)
        if cn == 'Uuid': return 'uuidNil', ('string',)
        if cn == 'Limits': return str(LIMITS[name]), ('int',)
        o = find_const(cn, name)
        if not o: s.warn('unknown constant', n); return cn + '_' + name, UNK
        return const_name(o.name, name), const_type(o.name, name)
    def args(s, node, m, cname):
        """Arguments with the defaults of the called method filled in."""
        given = [a for a in node.children if a.type == 'argument']; out = []
        byname = {txt(a.child_by_field_name('name')): named(a)[-1] for a in given if a.child_by_field_name('name')}
        pos = [named(a)[-1] for a in given if not a.child_by_field_name('name')]
        for i, q in enumerate(m.params):
            t = param_type(m, q, cname)
            if q['variadic']:
                rest = pos[i:]
                if len(rest) == 1 and rest[0].type == 'variadic_unpacking': out.append(s.val(named(rest[0])[0], t))
                else: out.append('%s{%s}' % (go(t), ', '.join(s.val(a, t[1]) for a in rest)))
            elif i < len(pos): out.append(('&' if q['ref'] else '') + s.val(pos[i], t))
            elif q['name'] in byname: out.append(s.val(byname[q['name']], t))
            elif q['default'] is not None:
                f = Fn(cname, None); f.quiet = s.quiet; out.append(f.val(q['default'], t))
            else: s.warn('missing argument ' + q['name'], node)
        return ', '.join(out)
    def placeholder(s, n):
        a = n.child_by_field_name('arguments'); return any(x.type == 'variadic_placeholder' for x in a.children) or any(x.type == 'variadic_placeholder' for y in a.children for x in y.children)
    def callable_type(s, n, hint=None):
        """Return and parameter types of a closure or first-class callable."""
        c, t = s.ex(n, hint); return c, t
    def x_scoped_call_expression(s, n, w):
        scope, name = txt(n.child_by_field_name('scope')), txt(n.child_by_field_name('name')); cn = s.cls(scope); a = n.child_by_field_name('arguments')
        if cn in RW:
            t = ('float',) if 'Float' in name or 'Double' in name else ('int',); g = cn + up(name)
            if s.placeholder(n):
                return ('(*Reader).' + g, ('func', [EXT['ByteBufferReader']], t)) if name.startswith('read') else ('(*Writer).' + g, ('func', [EXT['ByteBufferWriter'], t], ('void',)))
            v = [named(x)[-1] for x in a.children if x.type == 'argument']; o = s.val(v[0])
            if name.startswith('read'): return '%s.%s()' % (o, g), t
            return '%s.%s(%s)' % (o, g, s.val(v[1], t)), ('void',)
        if cn == 'CommonTypes' and name in ('readOptional', 'readDoubleOptional', 'readList', 'legacyReadList', 'writeOptional', 'writeDoubleOptional', 'writeList'): return s.generic(name, a, w)
        if (cn, name) == ('Uuid', 'uuid4'): return 'uuid.New()', EXT['Uuid']
        if (cn, name) in EXT_STATIC:
            g, t = EXT_STATIC[cn, name]
            if s.placeholder(n): return g, ('func', [EXT['ByteBufferReader']], t)
            v = [named(x)[-1] for x in a.children if x.type == 'argument']
            return '%s(%s)' % (g, ', '.join(s.co(*s.nn(x), None) for x in v)), t
        c = CLASSES.get(cn)
        if c and c.kind == 'enum' and name in ('tryFrom', 'from', 'cases') and name not in c.methods:
            t = {'tryFrom': opt(('enum', cn)), 'from': ('enum', cn), 'cases': ('list', ('enum', cn))}[name]
            return '%s_%s(%s)' % (cn, up(name), ', '.join(s.val(named(x)[-1], (c.backing,)) for x in a.children if x.type == 'argument')), t
        m = find_method(cn, name)
        if not m: s.warn('unknown static method', n); return '%s_%s()' % (cn, up(name)), UNK
        if scope == 'parent' and not m.static:
            return 'p.parent%s%s(%s)' % (up(cn), up(name.replace('__construct', 'Construct')), s.args(a, m, s.c)), ret_type(m, s.c)
        if m.owner.kind == 'abstract': cn = m.owner.name
        target = cn if cn in CLASSES and CLASSES[cn].kind not in ('trait',) else s.c
        t = ret_type(m, target); g = '%s_%s' % (target, up(name))
        if s.placeholder(n):
            ps = [param_type(m, q, target) for q in m.params]; req = [q for q in m.params if q['default'] is None]
            if len(req) == len(ps): return g, ('func', ps, t)
            f = Fn(target, None); f.quiet = s.quiet; k = len(req)
            names = ['a%d' % i for i in range(k)]
            call = ', '.join(names + [f.val(q['default'], pt) for q, pt in list(zip(m.params, ps))[k:]])
            return 'func(%s) %s { %s%s(%s) }' % (', '.join('%s %s' % (x, go(pt)) for x, pt in zip(names, ps)), go(t), '' if t[0] == 'void' else 'return ', g, call), ('func', ps[:k], t)
        return '%s(%s)' % (g, s.args(a, m, target)), t
    def generic(s, name, a, w):
        v = [named(x)[-1] for x in a.children if x.type == 'argument']; g = 'CommonTypes_' + up(name)
        if name.startswith(('read', 'legacyRead')):
            fi = 2 if name == 'legacyReadList' else 1
            inner = None
            if w: inner = strip(w); inner = inner[1] if 'List' in name and inner[0] in ('list',) else None if 'List' in name else inner
            fc, ft = s.ex(v[fi], ('func', [EXT['ByteBufferReader']], inner))
            r = ft[2] if ft[0] == 'func' else UNK
            pre = ', '.join(s.val(x) for x in v[:fi])
            if 'List' in name:
                extra = '' if name == 'legacyReadList' else ', %s' % (s.val(v[2]) if len(v) > 2 else '-1')
                return '%s(%s, %s%s)' % (g, pre, fc, extra), ('list', r)
            return '%s%s(%s, %s)' % (g, 'Ref' if nilable(r) else '', pre, fc), opt(r)
        vc, vt = s.ex(v[1])
        if name == 'writeList':
            if vt[0] == 'opt': vc, vt = '(*%s)' % vc, vt[1]
            if vt[0] == 'map': vc, vt = 'mapValues(%s)' % vc, ('list', vt[2])
            el = vt[1] if vt[0] == 'list' else UNK
            fc, ft = s.ex(v[2], ('func', [EXT['ByteBufferWriter'], el], None))
            return '%s(%s, %s, %s)' % (g, s.val(v[0]), vc, fc), ('void',)
        el = strip(vt)
        fc, ft = s.ex(v[2], ('func', [EXT['ByteBufferWriter'], el], None))
        pt = ft[1][1] if ft[0] == 'func' and len(ft[1]) > 1 else el
        if vt[0] != 'opt': vc = s.co(vc, vt, opt(vt))
        elif el == ('int',) and pt == ('float',): s.warn('int optional written as float', a)
        return '%s%s(%s, %s, %s)' % (g, 'Ref' if nilable(el) else '', s.val(v[0]), vc, fc), ('void',)
    def x_member_call_expression(s, n, w, nullsafe=False):
        c, t = s.nn(n.child_by_field_name('object')); name = txt(n.child_by_field_name('name')); a = n.child_by_field_name('arguments')
        if t[0] in ('ref', 'val'):
            r = EXT_METHODS.get((t[1], name))
            if not r: s.warn('method of %s' % t[1], n); r = UNK
            if (t[1], name) == ('uuid.UUID', 'toString'): return c + '.String()', r
            v = [named(x)[-1] for x in a.children if x.type == 'argument']
            if name == 'equals' and t[1] == 'nbt.Tag': return 'nbt.Equal(%s, %s)' % (c, s.nn(v[0])[0]), r
            if name == 'equals' and t[1] in ('uuid.UUID', 'Vector3'): return '(%s == %s)' % (c, s.nn(v[0])[0]), r
            return '%s.%s(%s)' % (c, up(name), ', '.join(s.nn(x)[0] for x in v)), r
        if t[0] in ('obj', 'iface', 'enum'):
            m = find_method(t[1], name)
            if m: return '%s.%s(%s)' % (c, RENAME.get((t[1], name), up(name)), s.args(a, m, t[1])), ret_type(m, t[1])
        if t[0] in ('iface', 'mixed'):  # one of several classes, all of which have the method
            hits = [(x, m) for x in CLASSES.values() for m in [find_method(x.name, name)] if m and x.kind == 'class' and not m.static and (t[0] == 'mixed' or t[1] in ancestors(x.name))
                    and len([q for q in m.params if q['default'] is None]) <= len([z for z in a.children if z.type == 'argument']) <= len(m.params)]
            if t[0] == 'mixed' or not hits: s.warn('method of any', n)
            r = UNK
            for x, m in hits: r = join(r, ret_type(m, x.name))
            if hits: return s.iife(r, 'switch v := %s.(type) { %s }; panic(decodeError("wrong type"))' % (c, ''.join('case *%s: %s%s\n' % (x.name, '' if r[0] == 'void' else 'return ', s.co('v.%s(%s)' % (up(name), s.args(a, m, x.name)), ret_type(m, x.name), r)) for x, m in hits))), r
        s.warn('method of %s' % (t,), n); return '%s.%s()' % (c, up(name)), UNK
    def x_nullsafe_member_call_expression(s, n, w):
        o = n.child_by_field_name('object'); c, t = s.ex(o); call, r = s.x_member_call_expression(n, w)
        if r[0] == 'void': return 'if %s != nil { %s }' % (c, call), r
        return s.iife(opt(r), 'if %s == nil { return nil }; return %s' % (c, s.co(call, r, opt(r)))), opt(r)
    def x_object_creation_expression(s, n, w):
        cn = s.cls(txt(named(n)[0])); a = next((x for x in n.children if x.type == 'arguments'), None)
        v = [named(x)[-1] for x in a.children if x.type == 'argument'] if a else []
        if cn in ('Vector3', 'Vector2'): return '%s{%s}' % (cn, ', '.join(s.val(x, ('float',)) for x in v)), EXT[cn]
        if cn == 'Color': return 'Color_New(%s)' % ', '.join(s.val(x, ('int',)) for x in (v if len(v) == 4 else v)) , EXT[cn]
        if cn == 'ByteBufferReader': return 'NewReader(%s)' % s.val(v[0]), EXT[cn]
        if cn == 'ByteBufferWriter': return 'NewWriter()', EXT[cn]
        if cn == 'CompoundTag': return 'nbt.NewCompound()', EXT[cn]
        if cn == 'FloatTag': return 'nbt.Float(%s)' % s.val(v[0]), ('ref', 'nbt.Tag')
        if cn == 'ListTag':
            if v[0].type == 'array_creation_expression': return 'nbt.NewList(%s)' % ', '.join(s.val(named(e)[0]) for e in named(v[0])), EXT['Tag']
            c, t = s.ex(v[0], ('list', EXT['Tag'])); return 'nbt.NewList(convList[nbt.Tag](%s)...)' % c, EXT['Tag']
        if cn == 'CacheableNbt': return 'NewCacheableNbt(%s)' % s.val(v[0]), EXT[cn]
        if cn == 'BitSet': return 'NewBitSet(%s)' % ', '.join(s.val(x) for x in v), EXT[cn]
        if cn not in CLASSES: s.warn('new', n); return 'nil', UNK
        m = find_method(cn, '__construct')
        return 'New%s(%s)' % (cn, s.args(a, m, cn) if m and a else ''), ('obj', cn)
    def x_array_creation_expression(s, n, w):
        els = [x for x in named(n) if x.type == 'array_element_initializer']; want = strip(w) if w else None
        pairs = [named(e) for e in els]; ismap = any(any(c.type == '=>' for c in e.children) for e in els)
        if not els:
            if want and want[0] in ('list', 'map'): return go(want) + '{}', want
            return '[]any{}', ('list', UNK)
        if ismap:
            kt = vt = UNK
            for k, v in pairs: kt = join(kt, s.ex(k)[1]); vt = join(vt, s.ex(v)[1])
            t = want if want and want[0] == 'map' else ('map', kt, vt)
            return '%s{%s}' % (go(t), ', '.join('%s: %s' % (s.val(k, t[1]), s.val(v, t[2])) for k, v in pairs)), t
        t = want if want and want[0] == 'list' and not has_unk(want) else None
        if not t:
            et = UNK
            for (v,) in pairs: et = join(et, s.ex(v)[1])
            t = ('list', et)
        return '%s{%s}' % (go(t), ', '.join(s.val(v, t[1]) for (v,) in pairs)), t
    def x_subscript_expression(s, n, w):
        k = named(n); c, t = s.nn(k[0])
        if len(k) < 2: return c, UNK
        if t[0] == 'list': return '%s[%s]' % (c, s.val(k[1])), t[1]
        if t[0] == 'map': return '%s[%s]' % (c, s.val(k[1], t[1])), t[2]
        s.warn('subscript of %s' % (t,), n); return c, UNK
    def x_binary_expression(s, n, w):
        l, r = n.child_by_field_name('left'), n.child_by_field_name('right'); op = txt(n.child_by_field_name('operator'))
        if op == '??': return s.coalesce(l, r, w)
        if op == 'instanceof':
            c, t = s.ex(l); cn = s.cls(txt(r)); tt = parse_type(cn, None)
            return 'is[%s](%s)' % (go(tt), c), ('bool',)
        op = {'===': '==', '!==': '!=', 'or': '||', 'and': '&&'}.get(op, op)
        if op == '.': return 'concat(%s, %s)' % (s.nn(l)[0], s.nn(r)[0]), ('string',)
        if op in ('==', '!='):
            for a, b in ((l, r), (r, l)):
                if b.type == 'null': return '%s %s nil' % (s.ex(a)[0], op), ('bool',)
                if txt(b) == 'false' and s.ex(a)[1][0] == 'opt' and strip(s.ex(a)[1])[0] != 'bool': return '%s %s nil' % (s.ex(a)[0], op), ('bool',)  # array_search
                ta, tb = s.ex(a)[1], s.ex(b)[1]
                if ta[0] == 'opt' and not nilable(ta[1]) and tb[0] not in ('opt', 'null') and b.type != 'array_creation_expression':
                    return '%sptrIs(%s, %s)' % ('!' if op == '!=' else '', s.ex(a)[0], s.co(*s.ex(b), ta[1])), ('bool',)
                if b.type == 'array_creation_expression' and not named(b): return 'len(%s) %s 0' % (s.nn(a)[0], op), ('bool',)
        if op == '&&':  # the right side can rely on what the left side has checked
            a = s.val(l); old = dict(s.narrow); s.narrow.update(s.checks(l, True)); b = s.val(r); s.narrow = old
            return '%s && %s' % (a, b), ('bool',)
        if op == '||':
            a = s.val(l); old = dict(s.narrow); s.narrow.update(s.checks(l, False)); b = s.val(r); s.narrow = old
            return '%s || %s' % (a, b), ('bool',)
        (a, ta), (b, tb) = s.nn(l), s.nn(r)
        if op == '**' and b == '2': return '%s * %s' % (a, a), ta
        if op in ('+', '-', '*', '/', '<', '>', '<=', '>=', '==', '!='):
            if op == '/' and ta[0] == tb[0] == 'int':
                return 'float64(%s) / float64(%s)' % (a, b), ('float',)
            if ta[0] != tb[0] and {ta[0], tb[0]} == {'int', 'float'}: a, b = s.co(a, ta, ('float',)), s.co(b, tb, ('float',)); ta = ('float',)
        return '%s %s %s' % (a, op, b), ta if op in ('+', '-', '*', '/', '%', '&', '|', '^', '<<', '>>') else ('bool',)
    def coalesce(s, l, r, w):
        if l.type == 'variable_name': s.maybe.add(txt(l)[1:])
        if l.type == 'subscript_expression':
            k = named(l); c, t = s.nn(k[0])
            c, t = ('mapGet(%s, %s)' % (c, s.val(k[1], t[1])), opt(t[2])) if t[0] == 'map' else ('listGet(%s, %s)' % (c, s.val(k[1])), opt(t[1] if t[0] == 'list' else UNK))
        else: c, t = s.ex(l)
        if r.type == 'throw_expression':
            return s.iife(strip(t), 'v := %s; if v == nil { %s }; return %s' % (c, s.ex(r)[0], 'v' if nilable(strip(t)) else '*v')), strip(t)
        rc, rt = s.ex(r, w or strip(t)); inner = strip(t); res = join(inner, rt)
        if inner[0] == 'unk': return rc, UNK if rt == ('list', UNK) else rt
        if t[0] != 'opt' and t[0] not in ('null',): return c, t
        return s.iife(res, 'if v := %s; v != nil { return %s }; return %s' % (c, s.co('v' if nilable(inner) else '*v', inner, res), s.co(rc, rt, res))), res
    def x_unary_op_expression(s, n, w):
        op = n.children[0].type; c, t = s.nn(named(n)[0]); return {'~': '^'}.get(op, op) + c, t
    def x_conditional_expression(s, n, w):
        c, a, b = (n.child_by_field_name(x) for x in ('condition', 'body', 'alternative')); cc = s.val(c, ('bool',)); old = dict(s.narrow)
        s.narrow.update(s.checks(c, True)); ac, at = s.ex(a, w); s.narrow = dict(old); s.narrow.update(s.checks(c, False)); bc, bt = s.ex(b, w); s.narrow = old
        t = join(at, bt)
        if w and t[0] in ('list', 'null', 'mixed'): t = w
        x = lambda c, t0, nn: c if nn.type == 'throw_expression' else 'return ' + s.co(c, t0, t, nn)
        return s.iife(t, 'if %s { %s }; %s' % (cc, x(ac, at, a), x(bc, bt, b))), t
    def x_throw_expression(s, n, w):
        e = named(n)[0]; msg = '"error"'
        if e.type in ('object_creation_expression', 'scoped_call_expression'):
            a = next((x for x in e.children if x.type == 'arguments'), None)
            v = [named(x)[-1] for x in a.children if x.type == 'argument'] if a else []
            if v: msg = s.val(v[0] if e.type[0] == 'o' else v[-1])
        return 'panic(decodeError(%s))' % msg, ('never',)
    def x_cast_expression(s, n, w):
        k = txt(n.child_by_field_name('type')); c, t = s.nn(n.child_by_field_name('value')); k = {'integer': 'int', 'double': 'float'}.get(k, k)
        if k == 'int' and t[0] == 'bool': return 'boolToInt(%s)' % c, ('int',)
        if k == 'string' and t[0] == 'int': return 'fmt.Sprint(%s)' % c, ('string',)
        return '%s(%s)' % (go((k,)), c), (k,)
    def x_clone_expression(s, n, w):
        c, t = s.nn(named(n)[0])
        return (c, t) if t[0] == 'val' else ('clone(%s)' % c, t)
    def x_match_expression(s, n, w, stmt=False):
        c = n.child_by_field_name('condition'); cond = named(c)[0]; bare = txt(cond) == 'true'
        arms = [x for x in named(n.child_by_field_name('body'))]; t = UNK; res = []
        cc, ct = ('', ('bool',)) if bare else s.nn(cond)
        nn_ = None if bare else s.ex(cond)[1]
        optional = nn_ and nn_[0] == 'opt' and not nilable(nn_[1]); pc = s.ex(cond)[0]
        for a in arms:
            r = a.child_by_field_name('return_expression')
            if a.type == 'match_default_expression': cs = 'default'
            else:
                l = named(a.child_by_field_name('conditional_expressions')); cs = 'case ' + ', '.join((pc + ' == nil' if x.type == 'null' else 'ptrIs(%s, %s)' % (pc, s.nn(x)[0])) if optional else s.nn(x)[0] for x in l)
            if stmt: res.append((cs, None, None, r, s.stmt_expr(r)))
            else: rc, rt = s.ex(r, w); t = join(t, rt); res.append((cs, rc, rt, r, None))
        if w and (t[0] in ('null', 'mixed') or has_unk(t)): t = w
        if optional: cc = ''
        body = 'switch %s { ' % cc
        for cs, rc, rt, r, st in res: body += '%s: %s\n' % (cs, st if stmt else rc if rt[0] == 'never' else 'return ' + s.co(rc, rt, t, r))
        if not any(x[0] == 'default' for x in res): body += 'default: panic(decodeError("unhandled match"))\n'
        body += '}'
        return (body, ('void',)) if stmt else (s.iife(t, body), t)
    def lam(s, n, hint):
        f = Fn(s.c, None, s); f.quiet = s.quiet; f.narrow = dict(s.narrow); ps = []; hp = hint[1] if hint and hint[0] == 'func' and hint[1] else []
        for i, a in enumerate(x for x in n.child_by_field_name('parameters').children if x.type == 'simple_parameter'):
            t = a.child_by_field_name('type'); nm = txt(a.child_by_field_name('name'))[1:]; ty = parse_type(txt(t), Ctx(s.c)) if t else UNK
            if has_unk(ty) and i < len(hp) and hp[i]: ty = hp[i]
            ps.append((nm, ty)); f.env[nm] = ty; f.params.add(nm)
        for i in range(len(ps), len(hp)): ps.append(('_', hp[i]))  # PHP closures may leave out arguments
        r = n.child_by_field_name('return_type'); return f, ps, parse_type(txt(r), Ctx(s.c)) if r else UNK
    def x_arrow_function(s, n, w):
        f, ps, r = s.lam(n, w); hr = w[2] if w and w[0] == 'func' and w[2] else None
        body = n.child_by_field_name('body')
        if has_unk(r) and r != UNK and hr: r = hr
        c, t = f.ex(body, None if has_unk(r) else r)
        if r == UNK or has_unk(r): r = t
        sig = 'func(%s) %s' % (', '.join('%s %s' % (goname(a), go(b)) for a, b in ps), go(r))
        c = f.stmt_expr(body) if r[0] == 'void' else 'return ' + f.co(c, t, r, body)
        return '%s { %s }' % (sig, c), ('func', [b for _, b in ps], r)
    def x_anonymous_function(s, n, w):
        f, ps, r = s.lam(n, w); f.ret = r if r != UNK else ('void',)
        body = f.function(n.child_by_field_name('body'))
        return 'func(%s) %s {\n%s}' % (', '.join('%s %s' % (goname(a), go(b)) for a, b in ps), go(f.ret), body), ('func', [b for _, b in ps], f.ret)
    def x_assignment_expression(s, n, w):
        l, r = n.child_by_field_name('left'), n.child_by_field_name('right'); lc, lt = s.ex(l)
        if l.type == 'variable_name' and not s.inloc(l): lt = None
        c, t = s.ex(r, lt); s.assign_type(l, t); return 'assign(&%s, %s)' % (lc, s.co(c, t, lt, r)), lt or t
    def x_update_expression(s, n, w):
        op = '++' if '++' in txt(n) else '--'; c, t = s.ex(named(n)[0]); post = n.children[0].is_named
        return '%s%s(&%s)' % ('post' if post else 'pre', 'Inc' if op == '++' else 'Dec', c), t
    def x_function_call_expression(s, n, w):
        f = txt(n.child_by_field_name('function')); v = [named(x)[-1] for x in n.child_by_field_name('arguments').children if x.type == 'argument']
        if f == 'isset':
            a = v[0]
            if a.type == 'variable_name': s.maybe.add(txt(a)[1:])
            if a.type == 'subscript_expression':
                k = named(a); c, t = s.nn(k[0])
                return ('has(%s, %s)' % (c, s.val(k[1], t[1])) if t[0] == 'map' else 'listGet(%s, %s) != nil' % (c, s.val(k[1]))), ('bool',)
            return s.ex(a)[0] + ' != nil', ('bool',)
        if f in ('count', 'strlen'): return 'int64(len(%s))' % s.nn(v[0])[0], ('int',)
        if f == 'mb_strlen': return 'runeCount(%s)' % s.nn(v[0])[0], ('int',)
        if f == 'min': return 'min(%s)' % ', '.join(s.nn(x)[0] for x in v), s.nn(v[0])[1]
        if f == 'intdiv': return '(%s) / (%s)' % (s.nn(v[0])[0], s.nn(v[1])[0]), ('int',)
        if f == 'is_infinite': return 'math.IsInf(%s, 0)' % s.nn(v[0])[0], ('bool',)
        if f == 'is_nan': return 'math.IsNaN(%s)' % s.nn(v[0])[0], ('bool',)
        if f == 'str_ends_with': return 'strings.HasSuffix(%s, %s)' % (s.nn(v[0])[0], s.nn(v[1])[0]), ('bool',)
        if f == 'sprintf': return 'fmt.Sprintf(%s)' % ', '.join(s.nn(x)[0] for x in v), ('string',)
        if f == 'substr': return 'substr(%s)' % ', '.join(s.nn(x)[0] for x in v), ('string',)
        if f == 'array_map':
            lc, lt = s.nn(v[1]); fc, ft = s.ex(v[0], ('func', [lt[1]], None) if lt[0] == 'list' else None); return 'arrayMap(%s, %s)' % (fc, lc), ('list', ft[2] if ft[0] == 'func' else UNK)
        if f == 'array_filter':
            lc, lt = s.nn(v[0]); return 'mapFilter(%s, %s)' % (lc, s.ex(v[1])[0]), lt
        if f == 'array_fill': c, t = s.ex(v[2]); return 'arrayFill[%s](%s, %s)' % (go(t), s.val(v[1]), c), ('list', t)
        if f in ('array_pad', 'array_slice'): c, t = s.nn(v[0]); return '%s(%s, %s)' % ({'array_pad': 'arrayPad', 'array_slice': 'arraySlice'}[f], c, ', '.join(s.nn(x)[0] for x in v[1:])), t
        if f == 'array_values': c, t = s.nn(v[0]); return (c, t) if t[0] != 'map' else ('mapValues(%s)' % c, ('list', t[2]))
        if f == 'is_bool': return 'is[bool](%s)' % s.nn(v[0])[0], ('bool',)
        if f == 'is_float': return 'is[float64](%s)' % s.nn(v[0])[0], ('bool',)
        if f == 'assert': return '', ('void',)
        if f == 'array_search' and s.nn(v[1])[1][0] == 'map': c, t = s.nn(v[1]); return 'mapSearch(%s, %s)' % (s.nn(v[0])[0], c), opt(t[1])
        if f == 'array_search': c, t = s.nn(v[1]); return 'arraySearch(%s, %s)' % (s.nn(v[0])[0], c), opt(('int',))
        if f.startswith('$'):
            c, t = s.ex(n.child_by_field_name('function')); return '%s(%s)' % (c, ', '.join(s.val(x) for x in v)), t[2] if t[0] == 'func' else UNK
        if f.startswith('(function('): return '', ('void',)  # only checks the types of an array
        s.warn('function', n); return 'nil', UNK

    # -- statements
    def inloc(s, l):
        v = txt(l)[1:]; f = s
        while f:
            if v in f.env and f.env[v] != UNK: return True
            f = f.parent
        return False
    def assign_type(s, l, t):
        if l.type == 'variable_name':
            v = txt(l)[1:]; f = s
            while f:
                if v in f.params: return
                f = f.parent
            if s.parent and v not in s.env and s.parent.env.get(v): pass
            s.env[v] = join(s.env.get(v, UNK), t)
        elif l.type == 'subscript_expression' and named(l)[0].type == 'variable_name' and txt(named(l)[0])[1:] not in s.params:
            k = named(l); v = txt(k[0])[1:]; cur = s.env.get(v, UNK)
            if len(k) == 1 or cur[0] == 'list' and cur[1] != UNK: s.env[v] = join(cur, ('list', t))
            else: s.env[v] = join(cur, ('map', s.ex(k[1])[1], t))
    def checks(s, c, positive):
        """What a condition tells about types: {expression text: (code, type)}."""
        while c.type == 'parenthesized_expression': c = named(c)[0]
        if c.type == 'unary_op_expression' and c.children[0].type == '!': return s.checks(named(c)[0], not positive)
        if c.type != 'binary_expression': return {}
        l, r, op = c.child_by_field_name('left'), c.child_by_field_name('right'), txt(c.child_by_field_name('operator'))
        if op in ('&&', 'and') and positive or op in ('||', 'or') and not positive: return {**s.checks(l, positive), **s.checks(r, positive)}
        if op == 'instanceof' and positive and l.type in ('variable_name', 'member_access_expression'):
            old = s.narrow.pop(txt(l), None); code = s.ex(l)[0]
            if old: s.narrow[txt(l)] = old
            t = parse_type(s.cls(txt(r)), None)
            return {txt(l): ('%s.(%s)' % (code, go(t)), t)}
        return {}
    def block(s, n):
        if n is None: return ''
        old = dict(s.narrow); out = ''.join(s.st(x) for x in (n.children if n.type in ('compound_statement', 'colon_block') else [n])); s.narrow = {k: v for k, v in old.items() if k not in s.touched}; return out
    def stmt_expr(s, n):
        while n.type == 'parenthesized_expression': n = named(n)[0]
        if n.type == 'assignment_expression': return s.assign(n.child_by_field_name('left'), n.child_by_field_name('right'))
        if n.type == 'augmented_assignment_expression':
            l = n.child_by_field_name('left'); op = txt(n.child_by_field_name('operator')); r = n.child_by_field_name('right'); lc, lt = s.nn(l)
            if op == '??=':
                if l.type == 'variable_name': s.maybe.add(txt(l)[1:])
                return 'if %s == nil { %s }' % (s.ex(l)[0], s.assign(l, r))
            return '%s %s %s' % (lc, op, s.val(r, lt)) if op != '.=' else '%s += %s' % (lc, s.val(r))
        if n.type == 'update_expression': return s.ex(named(n)[0])[0] + ('++' if '++' in txt(n) else '--')
        if n.type == 'match_expression': return s.x_match_expression(n, None, True)[0]
        c, t = s.ex(n)
        return c
    def assign(s, l, r):
        if r.type == 'assignment_expression':  # $a = $b = x
            first = s.stmt_expr(r); return first + '\n' + '%s = %s' % (s.ex(l)[0], s.ex(r.child_by_field_name('left'))[0])
        if l.type == 'list_literal':
            c, t = s.ex(r); et = t[1] if t[0] == 'list' else UNK; out = '{ tmp := %s\n' % c
            for i, v in enumerate(named(l)): s.assign_type(v, et); out += '%s = tmp[%d]\n' % (s.ex(v)[0], i)
            return out + '}'
        if l.type == 'subscript_expression':
            k = named(l); base, bt = s.ex(k[0]); et = bt[-1] if bt[0] in ('list', 'map') else None
            c, t = s.ex(r, et); s.assign_type(l, t)
            if len(k) == 1:
                if bt[0] == 'opt': return '*%s = append(*%s, %s)' % (base, base, s.co(c, t, bt[1][1], r))
                return '%s = append(%s, %s)' % (base, base, s.co(c, t, et, r))
            if bt[0] == 'map': return 'setMap(&%s, %s, %s)' % (base, s.val(k[1], bt[1]), s.co(c, t, et, r))
            return 'setIndex(&%s, %s, %s)' % (base, s.val(k[1]), s.co(c, t, et, r))
        lc, lt = s.ex(l); want = None if l.type == 'variable_name' and not s.inloc(l) else lt
        c, t = s.ex(r, want); s.assign_type(l, t); s.narrow.pop(txt(l), None)
        if l.type == 'variable_name':
            code, lt = s.ex(l)
            if lt != t and lt[0] in ('iface', 'mixed') and t[0] in ('obj', 'iface'):  # until the next assignment the type is known better
                s.narrow[txt(l)] = ('%s.(%s)' % (code, go(t)), t); s.touched.add(txt(l))
        if t[0] == 'list' and t[1] == UNK and c == '[]any{}' and lt[0] in ('list', 'map'): c, t = go(lt) + '{}', lt
        if t[0] == 'void': return c
        return '%s = %s' % (lc, s.co(c, t, lt, r))
    def st(s, n):
        if not n.is_named or n.type in ('comment', 'empty_statement'): return ''
        k = n.type
        if k == 'expression_statement': return s.stmt_expr(named(n)[0]) + '\n'
        if k == 'compound_statement': return s.block(n)
        if k == 'return_statement':
            v = named(n)
            if not v: return 'return\n'
            if has_unk(s.ret) and s.quiet: s.rets = join(s.rets, s.ex(v[0])[1])
            if s.ret[0] == 'void': return s.stmt_expr(v[0]) + '\nreturn\n'
            return 'return %s\n' % s.val(v[0], s.ret)
        if k == 'if_statement':
            c = n.child_by_field_name('condition'); out = 'if %s {\n' % s.val(c, ('bool',)); old = dict(s.narrow); s.narrow.update(s.checks(c, True)); out += s.block(n.child_by_field_name('body')); s.narrow = old; end = '}'
            alts = n.children_by_field_name('alternative')
            for a in alts:
                old = dict(s.narrow); s.narrow.update(s.checks(c, False))
                if a.type == 'else_if_clause': ac = a.child_by_field_name('condition'); out += '} else if %s {\n' % s.val(ac, ('bool',)); s.narrow.update(s.checks(ac, True)); out += s.block(a.child_by_field_name('body'))
                else: out += '} else {\n' + s.block(a.child_by_field_name('body'))
                s.narrow = old
            if not alts and ends(n.child_by_field_name('body')): s.narrow.update(s.checks(c, False))
            return out + end + '\n'
        if k == 'for_statement':
            split = lambda x: [] if x is None else sum((split(y) for y in named(x)), []) if x.type == 'sequence_expression' else [x]
            i, c, u = (split(n.child_by_field_name(x)) for x in ('initialize', 'condition', 'update'))
            out = ''.join(s.stmt_expr(x) + '\n' for x in i)
            return out + 'for ; %s; %s {\n%s}\n' % (s.val(c[0]) if c else '', s.stmt_expr(u[0]) if u else '', s.block(n.child_by_field_name('body')))
        if k == 'while_statement': return 'for %s {\n%s}\n' % (s.val(n.child_by_field_name('condition')), s.block(n.child_by_field_name('body')))
        if k == 'foreach_statement':
            v = [x for x in named(n) if x.type != 'compound_statement'][:2]; body = n.child_by_field_name('body'); c, t = s.nn(v[0]); kv = named(v[1]) if v[1].type == 'pair' else [None, v[1]]
            kt, vt = (t[1], t[2]) if t[0] == 'map' else (('int',), t[1] if t[0] == 'list' else UNK)
            i = 'i%d' % n.start_byte; decl = [(x, y) for x, y in ((kv[0], kt), (kv[1], vt)) if x is not None]; old = {}
            for x, y in decl:
                if x.type != 'variable_name': s.warn('foreach into', x); continue
                nm = txt(x)[1:]; old[nm] = s.env.get(nm); s.env[nm] = y; s.params.add(nm)
            nar = dict(s.narrow); vn = goname(txt(kv[1])[1:]); pre = '_ = %s\n' % vn
            if t[0] == 'map':
                if kv[0] is not None: kn = goname(txt(kv[0])[1:]); pre = '%s := %s\n_ = %s\n' % (kn, i, kn) + pre
                out = 'for _, %s := range sortedKeys(%s) {\n%s := %s[%s]\n' % (i, c, vn, c, i)
            else:
                if kv[0] is not None: kn = goname(txt(kv[0])[1:]); pre = '%s := int64(%s)\n_ = %s\n' % (kn, i, kn) + pre
                out = 'for %s, %s := range %s {\n' % (i if kv[0] is not None else '_', vn, c)
            out += pre + s.block(body) + '}\n'; s.narrow = nar
            for nm, y in old.items():
                s.params.discard(nm)
                if y is None: del s.env[nm]
                else: s.env[nm] = y
            return out
        if k == 'switch_statement':
            c, t = s.nn(n.child_by_field_name('condition')); out = 'switch %s {\n' % c; pend = []
            for x in named(n.child_by_field_name('body')):
                ch = named(x); 
                if x.type == 'case_statement':
                    pend.append(s.nn(ch[0])[0]); stm = ch[1:]
                    if not stm: continue
                    out += 'case %s:\n' % ', '.join(pend); pend = []
                else: out += 'default:\n'; stm = ch
                if stm and stm[-1].type == 'break_statement': stm = stm[:-1]; fall = False
                else: fall = not (stm and ends(stm[-1]))
                old = dict(s.narrow); out += ''.join(s.st(y) for y in stm); s.narrow = old
                if fall and x.type == 'case_statement' and x.next_named_sibling is not None: out += 'fallthrough\n'
            return out + '}\n'
        if k == 'break_statement': return 'break\n'
        if k == 'continue_statement': return 'continue\n'
        if k == 'try_statement': return s.block(n.child_by_field_name('body'))  # errors are panics, the packet's decoder catches them
        s.warn('statement ' + k, n); return ''
    def function(s, body):
        quiet = s.quiet; s.quiet = True; base = dict(s.env)
        for _ in range(5):
            before = dict(s.env); s.block(body)
            for v in s.maybe:
                if v in s.env and v not in s.params: s.env[v] = opt(s.env[v])
            if s.env == before: break
        if has_unk(s.ret) and s.rets != UNK: s.ret = s.rets
        s.quiet = quiet; code = s.block(body); decl = ''
        for v, t in s.env.items():
            if v in base: continue
            if has_unk(t): s.warn('type of $%s is unknown (%s)' % (v, t), body)
            decl += 'var %s %s\n_ = %s\n' % (goname(v), go(t), goname(v))
        last = [x for x in named(body)]
        # The final generated statement may be a return or panic even when
        # its PHP node is not a return_statement (for example, a try block).
        tail = code.rstrip().rsplit('\n', 1)[-1]
        if s.ret[0] not in ('void',) and not (last and last[-1].type == 'return_statement') and not tail.startswith(('return ', 'panic(')):
            code += 'panic("unreachable")\n'
        return decl + code
def ends(b):
    if b.type == 'compound_statement': c = named(b); return bool(c) and ends(c[-1])
    return b.type in ('return_statement', 'continue_statement', 'break_statement') or b.type == 'expression_statement' and named(b)[0].type == 'throw_expression'
def goquote(x): return '"' + x.replace('\\', '\\\\').replace('"', '\\"').replace('\n', '\\n').replace('\t', '\\t') + '"'
def const_name(owner, name): return 'PROTOCOL_' + name[9:] if owner == 'ProtocolInfo' and name.startswith('PROTOCOL_') else name if owner == 'ProtocolInfo' else '%s_%s' % (owner, name)

# ---------------------------------------------------------------- output
def method_code(cname, m, goalias=None):
    c = CLASSES[cname]; f = Fn(cname, m); f.ret = ret_type(m, cname); ps = []
    for q in m.params:
        t = param_type(m, q, cname); f.env[q['name']] = t; f.params.add(q['name']); ps.append('%s %s%s' % (goname(q['name']), '*' if q['ref'] else '', go(t)))
        if q['ref']: f.narrow['$' + q['name']] = ('*' + goname(q['name']), t) if t[0] != 'obj' else ('(*%s)' % goname(q['name']), t)
    body = f.function(m.node.child_by_field_name('body'))
    if m.static: head = 'func %s_%s' % (cname, up(m.name))
    else: head = 'func (p %s%s) %s' % ('' if c.kind == 'enum' else '*', cname, goalias or RENAME.get((cname, m.name), up(m.name)))
    return '%s(%s) %s {\n%s}\n\n' % (head, ', '.join(ps), go(f.ret), body)
def ctor_code(cname, m, owner, alias=None):
    """The constructor, or the constructor of the parent as a method."""
    f = Fn(cname, m); ps = []; pre = ''
    for q in m.params:
        t = param_type(m, q, cname); f.env[q['name']] = t; f.params.add(q['name']); ps.append('%s %s' % (goname(q['name']), go(t)))
        if q['promoted']: pre += 'p.%s = %s\n' % (field(cname, q['name']), goname(q['name']))
    body = f.function(m.node.child_by_field_name('body'))
    if alias: return 'func (p *%s) %s(%s) {\n%s%s}\n\n' % (cname, alias, ', '.join(ps), pre, body)
    return '// New%s creates the type with all of its values.\nfunc New%s(%s) *%s {\np := alloc%s()\n%s%sreturn p\n}\n\n' % (cname, cname, ', '.join(ps), cname, cname, pre, body)
def comment(doc):
    ls = [re.sub(r'^\s*/?\*+/?', '', l).replace('*/', '').strip() for l in doc.split('\n')]; ls = [l for l in ls if l and not l.startswith('@')]
    return ''.join('// %s\n' % l for l in ls)
def class_code(c):
    n = c.name; out = ''
    for k, (node, doc, _) in c.consts.items():
        if n == 'ProtocolInfo' and k == 'NETWORK_ID': continue
        f = Fn(n, None); t = const_type(n, k); code = f.val(node, t)
        kw = 'const' if t[0] in ('int', 'float', 'string', 'bool') else 'var'
        out += '%s%s %s%s = %s\n' % (comment(doc), kw, const_name(n, k), ' ' + go(t) if t[0] in ('int', 'float') else '', code)
    for k, v in c.props.items():
        if v['static'] and v['default'] is not None and v['default'].type == 'array_creation_expression':
            f = Fn(n, None); code, t = f.ex(v['default']); out += 'var %s_%s = %s\n' % (n, k, code)
    out += '\n'
    if c.kind == 'trait': return ''
    if c.kind in ('interface', 'abstract'):
        out += comment(c.doc) + 'type %s interface {\n' % n
        for m in all_methods(n).values():
            if m.static or m.private or m.name.startswith('__') or m.name in SKIP_METHODS: continue
            out += '%s(%s) %s\n' % (up(m.name), ', '.join('%s %s' % (goname(q['name']), go(param_type(m, q, n))) for q in m.params), go(ret_type(m, n)))
        out += '}\n\n'
        for m in c.methods.values():
            if m.static and not m.abstract and m.name not in SKIP_METHODS and (n, m.name) not in MANUAL_METHODS: out += comment(m.doc) + method_code(n, m)
        return out
    if c.kind == 'enum':
        b = go((c.backing,)); f = Fn(n, None)
        out += comment(c.doc) + 'type %s %s\n\nconst (\n' % (n, b) + ''.join('%s_%s %s = %s\n' % (n, a, n, f.val(v)) for a, v in c.cases) + ')\n\n'
        out += 'func (p %s) String() string {\nswitch p {\n%s}\nreturn "unknown"\n}\n\n' % (n, ''.join('case %s_%s: return "%s"\n' % (n, a, a) for a, _ in c.cases))
        out += 'func %s_Cases() []%s { return []%s{%s} }\n\n' % (n, n, n, ', '.join('%s_%s' % (n, a) for a, _ in c.cases))
        out += 'func %s_TryFrom(v %s) *%s {\nif x := %s(v); x.String() != "unknown" { return &x }\nreturn nil\n}\n\n' % (n, b, n, n)
        out += 'func %s_From(v %s) %s {\nif x := %s_TryFrom(v); x != nil { return *x }\npanic(decodeError(fmt.Sprintf("invalid %s %%v", v)))\n}\n\n' % (n, b, n, n, n)
        if 'PacketOrdinalEnumTrait' in c.traits:
            out += 'func (p %s) ToOrdinal() int64 { return enumOrdinal(%s_Cases(), p) }\n\nfunc %s_FromOrdinal(v int64) %s { return enumFromOrdinal(%s_Cases(), v, "%s") }\n\n' % (n, n, n, n, n, n)
        for m in all_methods(n).values():
            if m.name in ('toOrdinal', 'fromOrdinal') or (n, m.name) in MANUAL_METHODS: continue
            out += comment(m.doc) + method_code(n, m)
        return out
    pk = 'DataPacket' in ancestors(n); props = [(k, v) for k, v in all_props(n).items() if not v['static']]; ms = all_methods(n); ctor = ms.get('__construct')
    static_only = not props and all(m.static or m.name == '__construct' for m in ms.values()) and not pk and not (ctor and not ctor.private)
    if not static_only:
        out += comment(c.doc) + 'type %s struct {\n%s' % (n, 'Header\n' if pk else '')
        for k, v in props: out += ''.join(' ' + l + '\n' for l in (comment(v['doc']) if v['tag'] == 'var' else '').strip().split('\n') if l) + '%s %s\n' % (field(n, k), go(prop_type(n, k)))
        out += '}\n\nfunc alloc%s() *%s {\nreturn &%s{' % (n, n, n)
        for k, v in props:
            t = prop_type(n, k)
            if v['default'] is not None and v['default'].type != 'null':
                f = Fn(n, None); out += '%s: %s, ' % (field(n, k), f.val(v['default'], t))
        out += '}\n}\n\n'
        if ctor: out += ctor_code(n, ctor, ctor.owner)
        else: out += 'func New%s() *%s { return alloc%s() }\n\n' % (n, n, n)
    a = CLASSES.get(c.parent)
    while a and a.name != 'DataPacket':  # parent::method()
        for m in a.methods.values():
            if m.static or m.abstract: continue
            use = 'parent::' + m.name
            if use not in txt(c.node): continue
            alias = 'parent%s%s' % (a.name, up(m.name.replace('__construct', 'Construct')))
            out += ctor_code(n, m, a, alias) if m.name == '__construct' else method_code(n, m, alias)
        a = CLASSES.get(a.parent)
    if pk: out += 'func (p *%s) PID() int64 { return %s }\n\nfunc (p *%s) PacketName() string { return "%s" }\n\n' % (n, const_name(*(lambda o: (o.name, 'NETWORK_ID'))(find_const(n, 'NETWORK_ID'))), n, n)
    base = set(CLASSES['DataPacket'].methods) - {'decodePayload', 'encodePayload', 'canBeSentBeforeLogin'} if pk else set()
    for m in ms.values():
        if m.name == '__construct' or m.name in SKIP_METHODS or m.name in base or m.abstract or (n, m.name) in MANUAL_METHODS: continue
        if m.static and m.owner.kind == 'abstract': continue  # called on the abstract class
        out += comment(m.doc) + method_code(n, m)
    return out

def save(files, dst):
    """Formats the files and writes those that changed. Files of classes that are gone are removed."""
    with tempfile.TemporaryDirectory() as d:
        for f, code in files.items(): open(os.path.join(d, f), 'w', encoding='utf8', newline='\n').write(code)
        subprocess.run(['gofmt', '-w', d])
        for f in files: files[f] = open(os.path.join(d, f), encoding='utf8', newline='').read()
    for f in os.listdir(dst):
        p = os.path.join(dst, f)
        if not f.endswith('.go'): continue
        old = open(p, encoding='utf8', newline='').read()
        if f in files:
            if old == files[f]: del files[f]
        elif old.startswith('// Code generated by tools/protogen'): os.remove(p)
    for f, code in files.items(): open(os.path.join(dst, f), 'w', encoding='utf8', newline='\n').write(code)
    print(len(files), 'files written', sorted(files))

def main():
    src, dst = sys.argv[1:3]; load(src)
    for c in CLASSES.values(): members(c)
    files = {}
    pool = []
    for c in CLASSES.values():
        if c.name in MANUAL or c.rel.startswith(MANUAL_DIRS) and c.name not in KEEP_LOGIN or 'Exception' in c.name: continue
        code = class_code(c)
        if not code.strip(): continue
        parts = c.rel.split('/')  # few big files: hundreds of small ones are slow to write and to compile
        group = 'packets_' + ('ab' if c.name[0] < 'C' else 'c' if c.name[0] < 'D' else 'dl' if c.name[0] < 'M' else 'mr' if c.name[0] < 'S' else 'sz') if len(parts) == 1 else 'common' if parts[0] == 'serializer' else 'types' if len(parts) == 2 else 'types_' + parts[1]
        files[group + '_gen.go'] = files.get(group + '_gen.go', '') + '// ---- %s\n\n%s' % (c.rel, code)
        if c.kind == 'class' and 'DataPacket' in ancestors(c.name): pool.append((c.name, 'ServerboundPacket' in ancestors(c.name)))
    f = io.StringIO()
    if True:
        f.write('// Code generated by tools/protogen. DO NOT EDIT.\n\npackage protocol\n\n// packets holds every packet by its ID. The second value tells whether clients may send it.\nvar packets = map[int64]packetInfo{\n')
        seen = set()
        for n, sb in sorted(pool):
            o = find_const(n, 'NETWORK_ID').name
            if o != n: continue
            f.write('%s_NETWORK_ID: {func() Packet { return New%s() }, %s},\n' % (n, n, str(sb).lower()))
        f.write('}\n')
    for k, code in files.items():
        # a nil *PrimitiveShapeLinePayload in an interface isn't nil, so these must return the interface itself
        code = re.sub(r'return func\(\) \*PrimitiveShape[A-Za-z]+Payload \{', 'return func() PrimitiveShapePayload {', code)
        imps = [i for i, r in (('fmt', r'\bfmt\.'), ('math', r'\bmath\.'), ('strings', r'\bstrings\.'), ('github.com/google/uuid', r'\buuid\.'), ('corelight/nbt', r'\bnbt\.')) if re.search(r, re.sub(r'//.*', '', code))]
        head = '// Code generated by tools/protogen from NetherGamesMC/BedrockProtocol (LGPL-3.0). DO NOT EDIT.\n\npackage protocol\n\n'
        files[k] = head + ('import (\n%s)\n\n' % ''.join('"%s"\n' % i for i in imps) if imps else '') + code
    files['pool_gen.go'] = f.getvalue()
    save(files, dst)
    for k, v in WARN.items(): print(k)
    print(len(WARN), 'warnings', len(CLASSES), 'classes', len(pool), 'packets')
main()
