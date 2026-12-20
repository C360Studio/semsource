package rust

import "slices"

// namespace is one of the two Rust namespaces a path segment is looked up in.
type namespace int

const (
	nsType namespace = iota
	nsValue
)

// def is what a name means: a module, or an item or method of module in.
type def struct {
	mod  *mod
	item *item
	in   *mod
	// method is set for an inherent method; its item is nil.
	method *method
	// impl is a method's block; always marks one for every type argument.
	impl   *implDecl
	always bool
}

func (d def) same(o def) bool {
	switch {
	case d.mod != nil || o.mod != nil:
		return d.mod == o.mod
	case d.method != nil && o.method != nil:
		return d.method.id == o.method.id
	case d.item != nil && o.item != nil:
		return d.item.id == o.item.id && (d.item.id != "" || d.item == o.item) && d.item.kind != kindAlias
	}
	return false
}

// found is every definition a lookup reached. unknown means the name can also
// be something the parser cannot see (another crate, a macro, a local), so
// nothing may be linked through it.
type found struct {
	defs    []def
	unknown bool
	// hard is an unknown that is more than another crate's glob import: only a
	// glob gives way to the name of a crate this package depends on.
	hard bool
}

var unknown = found{unknown: true, hard: true}

func (f *found) add(o found) {
	f.unknown, f.hard = f.unknown || o.unknown, f.hard || o.hard
	for _, d := range o.defs {
		if !slices.ContainsFunc(f.defs, d.same) {
			f.defs = append(f.defs, d)
		}
	}
}

func (f found) empty() bool { return len(f.defs) == 0 && !f.unknown }

// resolver answers one path. Its step budget ends a lookup through cyclic or
// very dense glob imports as unknown.
type resolver struct {
	w     *world
	steps int
	busy  map[lookupKey]bool
	uses  map[blockUse]bool // a block's imports being resolved
	cuts  int               // lookups that led back to a name still being resolved
}

type lookupKey struct {
	m    *mod
	name string
	ns   namespace
}

// blockUse is the i'th import of a function's block, asked for a name in ns.
type blockUse struct {
	fr *frame
	i  int
	ns namespace
}

// lookup finds a path's first name from where the path is written.
type lookup func(name string, ns namespace) found

const maxSteps = 20000

func newResolver(w *world) *resolver {
	return &resolver{w: w, busy: map[lookupKey]bool{}, uses: map[blockUse]bool{}}
}

// inModule is the lookup of a path written outside any function body.
func (r *resolver) inModule(m *mod) lookup {
	return func(name string, ns namespace) found { return r.lookup(m, name, ns, m) }
}

// sees reports whether from can see something of visibility vis in module m.
func sees(from, m *mod, vis visibility) bool {
	switch vis {
	case visPublic:
		return true
	case visCrate:
		return from.crate == m.crate
	case visSuper:
		if m.parent != nil {
			m = m.parent
		}
	}
	for ; from != nil; from = from.parent {
		if from == m {
			return true
		}
	}
	return false
}

// lookup finds name among m's own items and imports, then its glob imports.
func (r *resolver) lookup(m *mod, name string, ns namespace, from *mod) found {
	if m.syn == nil {
		return unknown
	}
	if r.steps++; r.steps > maxSteps {
		return unknown
	}
	key := lookupKey{m, name, ns}
	if r.busy[key] {
		r.cuts++
		return found{} // `use foo::foo`: the name does not define itself
	}
	r.busy[key] = true
	defer delete(r.busy, key)

	var res found
	if ns == nsType {
		for _, k := range m.kids[name] {
			if sees(from, m, k.vis) {
				res.add(found{defs: []def{{mod: k}}})
			}
		}
	}
	for i := range m.syn.items {
		it := &m.syn.items[i]
		if it.name == name && it.inNamespace(ns) && sees(from, m, it.vis) {
			res.add(found{defs: []def{{item: it, in: m}}})
		}
	}
	for _, u := range m.syn.uses {
		if !u.glob && u.name == name && sees(from, m, u.vis) {
			res.add(r.use(m, u, ns, r.inModule(m)))
		}
	}
	if !res.empty() {
		return res
	}
	for _, u := range m.syn.uses {
		if u.glob && sees(from, m, u.vis) {
			res.add(r.glob(m, u, name, ns, r.inModule(m)))
		}
	}
	if len(res.defs) > 0 {
		// Two globs that both supply a used name do not compile, so the one
		// that is read here is the one, whatever another crate's glob holds.
		res.unknown, res.hard = false, false
	}
	return res
}

func (it *item) inNamespace(ns namespace) bool {
	switch it.kind {
	case kindFn, kindValue:
		return ns == nsValue
	case kindStruct:
		return ns == nsType || it.tuple
	}
	return ns == nsType
}

// use resolves a named import. It is empty when the import holds nothing in ns,
// or leads back to the name it defines (`mod parse; pub use self::parse::parse`,
// asked for the module), and unknown when it holds nothing the parser can see.
func (r *resolver) use(m *mod, u useDecl, ns namespace, first lookup) found {
	if u.typeOnly && ns == nsValue {
		return found{}
	}
	cuts := r.cuts
	res := r.usePath(m, u, ns, first)
	if res.empty() && r.cuts > cuts {
		return found{}
	}
	if res.empty() && !u.typeOnly && !r.usePath(m, u, nsType+nsValue-ns, first).empty() {
		return found{}
	}
	if res.empty() {
		return unknown
	}
	return res
}

func (r *resolver) usePath(m *mod, u useDecl, ns namespace, first lookup) found {
	switch {
	case u.external && u.path[0] == "self":
		return found{defs: []def{{mod: m.crate.root}}}
	case u.external:
		return r.crateNamed(m, u.path[0])
	case m.crate.pkg.rootPaths && !slices.Contains([]string{"crate", "self", "super"}, u.path[0]):
		p := u.path
		if p[0] == "" {
			p = p[1:]
		}
		if m.crate.detached {
			return unknown
		}
		return r.path(m.crate.root, p, ns)
	}
	return r.walk(m, u.path, ns, first)
}

// glob looks name up through `use path::*`. An unreadable path is unknown.
func (r *resolver) glob(m *mod, u useDecl, name string, ns namespace, first lookup) found {
	var res found
	target := r.usePath(m, u, nsType, first)
	res.unknown = target.unknown || target.empty()
	for _, d := range r.unalias(target).defs {
		switch {
		case d.mod != nil:
			res.add(r.lookup(d.mod, name, ns, m))
		case d.item.variants[name]:
			res.add(unknown)
		}
	}
	return res
}

// crateNamed resolves a crate name from m's package.
func (r *resolver) crateNamed(m *mod, name string) found {
	p := m.crate.pkg
	if name == p.libName && p.libRoot != "" && r.w.crates[p.libRoot] != m.crate {
		return found{defs: []def{{mod: r.w.crateAt(p.libRoot, p).root}}}
	}
	root := p.deps[name]
	if root == "" {
		return unknown
	}
	return found{defs: []def{{mod: r.w.crateAt(root, r.w.packageOf(root)).root}}}
}

// path resolves a path written in module m, outside any function body.
func (r *resolver) path(m *mod, segs []string, ns namespace) found {
	return r.walk(m, segs, ns, r.inModule(m))
}

// walk resolves a path whose first plain segment is found by first.
func (r *resolver) walk(m *mod, segs []string, ns namespace, first lookup) found {
	if len(segs) == 0 {
		return unknown
	}
	headNS := nsType
	if len(segs) == 1 {
		headNS = ns
	}
	var cur found
	rest := segs[1:]
	switch segs[0] {
	case "":
		if len(rest) == 0 {
			return unknown
		}
		cur, rest = r.crateNamed(m, rest[0]), rest[1:]
	case "crate":
		if m.crate.detached {
			return unknown
		}
		cur.defs = []def{{mod: m.crate.root}}
	case "self":
		cur.defs = []def{{mod: m}}
	case "super":
		if m.parent == nil {
			return unknown
		}
		cur.defs = []def{{mod: m.parent}}
	default:
		cur = first(segs[0], headNS)
		if len(cur.defs) == 0 && !cur.hard && headNS == nsType {
			cur = r.crateNamed(m, segs[0])
		}
	}
	for i, seg := range rest {
		segNS := nsType
		if i == len(rest)-1 {
			segNS = ns
		}
		cur = r.step(cur, seg, segNS, m)
	}
	return cur
}

// step resolves seg inside every definition of cur.
func (r *resolver) step(cur found, seg string, ns namespace, from *mod) found {
	cur = r.unalias(cur)
	res := found{unknown: cur.unknown, hard: cur.hard}
	for _, d := range cur.defs {
		switch {
		case d.mod != nil && seg == "super":
			if d.mod.parent == nil {
				return unknown
			}
			res.add(found{defs: []def{{mod: d.mod.parent}}})
		case d.mod != nil:
			res.add(r.lookup(d.mod, seg, ns, from))
		case ns == nsValue:
			res.add(r.associated(d, seg, nil, false, from))
		default:
			return unknown
		}
	}
	return res
}

// unalias replaces each type alias with the type it names.
func (r *resolver) unalias(f found) found {
	res := found{unknown: f.unknown, hard: f.hard}
	for _, d := range f.defs {
		if d.item == nil || d.item.kind != kindAlias {
			res.add(found{defs: []def{d}})
			continue
		}
		if r.steps += 100; r.steps > maxSteps {
			return unknown
		}
		res.add(r.unalias(r.path(d.in, d.item.alias, nsType)))
	}
	return res
}

// associated finds the inherent method seg of the type d, for a path or a self
// written in module from; caller is the block self stands in. A trait's method, an enum's variant and anything else
// is not one, so it is unknown.
//
// Type arguments are never compared. Two inherent methods of one name are two
// definitions. One that holds only for some arguments may not be the method
// meant when a trait gives the type that name too, so it is unknown then, unless
// the caller's block holds for the same arguments.
func (r *resolver) associated(d def, seg string, caller *implDecl, onSelf bool, from *mod) found {
	if d.item == nil || (d.item.kind != kindStruct && d.item.kind != kindEnum) {
		return unknown
	}
	var res found
	always := !d.item.generic
	for _, m := range r.methods(d.in.crate).inherent[d.item.id][seg] {
		if !onSelf || m.method.hasSelf {
			res.add(found{defs: []def{m}})
			always = always || m.always || caller != nil && m.in == from && m.impl.header == caller.header
		}
	}
	if res.empty() || !always && r.traitGives(d, seg, from) {
		return unknown
	}
	return res
}

// traitGives reports whether a trait impl gives the type d a method name. The
// impl stands in the crate of the type or of the trait, and a trait in use in
// from comes from that crate or one it depends on.
func (r *resolver) traitGives(d def, name string, from *mod) bool {
	seen := map[*crate]bool{}
	var in func(c *crate) bool
	in = func(c *crate) bool {
		if seen[c] {
			return false
		}
		seen[c] = true
		ms := r.methods(c)
		if ms.blanket[name] || ms.byTrait[d.item.id][name] || name != "new" && ms.byTrait[d.item.id][anyMethod] {
			return true
		}
		if c.pkg.libRoot != "" && in(r.w.crateAt(c.pkg.libRoot, c.pkg)) {
			return true
		}
		for _, root := range c.pkg.deps {
			if root != "" && in(r.w.crateAt(root, r.w.packageOf(root))) {
				return true
			}
		}
		return false
	}
	for _, t := range d.item.derives {
		if names := outsideTrait(t); slices.Contains(names, name) || name != "new" && slices.Contains(names, anyMethod) {
			return true
		}
	}
	return slices.Contains(onEveryType, name) || in(d.in.crate) || in(from.crate)
}

// anyMethod stands for every name but new, which these standard traits never give.
const anyMethod = "*"

// onEveryType are the methods the standard library's blanket impls can give.
var onEveryType = []string{"from", "into", "try_from", "try_into", "to_owned", "clone_into", "to_string", "borrow", "borrow_mut", "type_id"}

// outsideTraits are common traits from outside the source with all they give.
// Deref gives another type's methods. A trait not listed can give any name.
var outsideTraits = map[string][]string{
	"Clone": {"clone", "clone_from"}, "Copy": nil, "Debug": {"fmt"}, "Display": {"fmt"},
	"Default": {"default"}, "Drop": {"drop"}, "PartialEq": {"eq", "ne"}, "Eq": nil,
	"PartialOrd": {"partial_cmp", "lt", "le", "gt", "ge"}, "Ord": {"cmp", "max", "min", "clamp"},
	"Hash": {"hash", "hash_slice"}, "From": {"from"}, "TryFrom": {"try_from"}, "FromStr": {"from_str"},
	"AsRef": {"as_ref"}, "Error": {"source", "description", "cause", "provide"}, "Send": nil, "Sync": nil,
	"IntoIterator": {"into_iter"}, "Serialize": {"serialize"}, "Deserialize": {"deserialize", "deserialize_in_place"},
	"Iterator": {anyMethod}, "DoubleEndedIterator": {anyMethod}, "ExactSizeIterator": {anyMethod}, "Future": {anyMethod},
	"Read": {anyMethod}, "BufRead": {anyMethod}, "Write": {anyMethod}, "Seek": {anyMethod},
	"Deref": {anyMethod}, "DerefMut": {anyMethod},
}

func outsideTrait(name string) []string {
	if names, ok := outsideTraits[name]; ok {
		return names
	}
	return []string{anyMethod, "new"}
}

// methodIndex is a crate's impl blocks by the type ID they belong to. An impl
// can stand in any module.
type methodIndex struct {
	inherent map[string]map[string][]def
	byTrait  map[string]map[string]bool
	blanket  map[string]bool // given by a trait to a type parameter, so to any type
}

func (r *resolver) methods(c *crate) *methodIndex {
	if c.methods != nil {
		return c.methods
	}
	ix := &methodIndex{inherent: map[string]map[string][]def{}, byTrait: map[string]map[string]bool{}, blanket: map[string]bool{}}
	c.methods = ix
	for _, m := range c.mods {
		for _, impl := range m.syn.impls {
			own := newResolver(r.w)
			var names []string
			if impl.isTrait {
				names = own.traitMethods(m, impl)
			}
			if impl.blanket {
				for _, name := range names {
					ix.blanket[name] = true
				}
			}
			if impl.on == nil {
				continue
			}
			named := own.path(m, impl.on, nsType)
			// An alias can fix arguments the block does not show.
			always := impl.always && !slices.ContainsFunc(named.defs, func(d def) bool { return d.item != nil && d.item.kind == kindAlias })
			for _, d := range own.unalias(named).defs {
				if d.item == nil || d.item.id == "" {
					continue
				}
				id := d.item.id
				if impl.isTrait {
					if ix.byTrait[id] == nil {
						ix.byTrait[id] = map[string]bool{}
					}
					for _, name := range names {
						ix.byTrait[id][name] = true
					}
					continue
				}
				if ix.inherent[id] == nil {
					ix.inherent[id] = map[string][]def{}
				}
				for i := range impl.methods {
					me := &impl.methods[i]
					ix.inherent[id][me.name] = append(ix.inherent[id][me.name], def{method: me, in: m, impl: impl, always: always})
				}
			}
		}
	}
	return ix
}

// traitMethods lists what a trait impl gives its type: the methods it writes
// and the trait's own, defaults included.
func (r *resolver) traitMethods(m *mod, impl *implDecl) []string {
	var names []string
	for _, me := range impl.methods {
		names = append(names, me.name)
	}
	if impl.trait == nil {
		return names // a negative impl
	}
	f := r.path(m, impl.trait, nsType)
	for _, d := range f.defs {
		if d.item != nil {
			names = append(names, d.item.methods...)
		}
	}
	if len(f.defs) == 0 {
		names = append(names, outsideTrait(impl.trait[len(impl.trait)-1])...)
	}
	return names
}

// callee returns the one function or method f names, if the source emits it.
func (w *world) callee(f found) string {
	if f.unknown || len(f.defs) != 1 {
		return ""
	}
	d := f.defs[0]
	switch {
	case d.method != nil && w.publishes(d.in.file):
		return d.method.id
	case d.item != nil && d.item.kind == kindFn && w.publishes(d.in.file):
		return d.item.id
	}
	return ""
}
