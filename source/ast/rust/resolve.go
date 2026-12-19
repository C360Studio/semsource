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
	cuts  int // lookups that led back to a name still being resolved
}

type lookupKey struct {
	m    *mod
	name string
	ns   namespace
}

const maxSteps = 20000

func newResolver(w *world) *resolver { return &resolver{w: w, busy: map[lookupKey]bool{}} }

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
			res.add(r.use(m, u, ns))
		}
	}
	if !res.empty() {
		return res
	}
	for _, u := range m.syn.uses {
		if u.glob && sees(from, m, u.vis) {
			res.add(r.glob(m, u, name, ns))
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
func (r *resolver) use(m *mod, u useDecl, ns namespace) found {
	if u.typeOnly && ns == nsValue {
		return found{}
	}
	cuts := r.cuts
	res := r.usePath(m, u, ns)
	if res.empty() && r.cuts > cuts {
		return found{}
	}
	if res.empty() && !u.typeOnly && !r.usePath(m, u, nsType+nsValue-ns).empty() {
		return found{}
	}
	if res.empty() {
		return unknown
	}
	return res
}

func (r *resolver) usePath(m *mod, u useDecl, ns namespace) found {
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
	return r.path(m, u.path, ns)
}

// glob looks name up through `use path::*`. An unreadable path is unknown.
func (r *resolver) glob(m *mod, u useDecl, name string, ns namespace) found {
	var res found
	target := r.usePath(m, u, nsType)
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
	return r.walk(m, segs, ns, func(name string, ns namespace) found { return r.lookup(m, name, ns, m) })
}

// walk resolves a path whose first plain segment is found by first.
func (r *resolver) walk(m *mod, segs []string, ns namespace, first func(string, namespace) found) found {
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
			res.add(r.associated(d, seg, false))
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

// associated finds the inherent method seg of the type d. A trait's method, an
// enum's variant and anything else is not one, so it is unknown.
func (r *resolver) associated(d def, seg string, onSelf bool) found {
	if d.item == nil || (d.item.kind != kindStruct && d.item.kind != kindEnum) {
		return unknown
	}
	var res found
	for _, m := range r.methods(d.in.crate)[d.item.id][seg] {
		if !onSelf || m.method.hasSelf {
			res.add(found{defs: []def{m}})
		}
	}
	if res.empty() {
		return unknown
	}
	return res
}

// methods indexes a crate's inherent methods by the type they belong to. An
// inherent impl can stand in any module of the type's crate.
func (r *resolver) methods(c *crate) map[string]map[string][]def {
	if c.methods != nil {
		return c.methods
	}
	c.methods = map[string]map[string][]def{}
	for _, m := range c.mods {
		for _, impl := range m.syn.impls {
			if impl.isTrait || impl.self == nil {
				continue
			}
			own := newResolver(r.w)
			for _, d := range own.unalias(own.path(m, impl.self, nsType)).defs {
				if d.item == nil || d.item.id == "" {
					continue
				}
				byName := c.methods[d.item.id]
				if byName == nil {
					byName = map[string][]def{}
					c.methods[d.item.id] = byName
				}
				for i := range impl.methods {
					me := &impl.methods[i]
					byName[me.name] = append(byName[me.name], def{method: me, in: m})
				}
			}
		}
	}
	return c.methods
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
