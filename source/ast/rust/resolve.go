package rust

import (
	"reflect"
	"slices"
)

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
	// args are the type arguments of a type once its aliases are followed, nil
	// when the compiler infers them; for a method, its impl block's.
	args []typ
}

func (d def) same(o def) bool {
	switch {
	case d.mod != nil || o.mod != nil:
		return d.mod == o.mod
	case d.method != nil && o.method != nil:
		return d.method.id == o.method.id
	case d.item != nil && o.item != nil:
		return d.item.id == o.item.id && (d.item.id != "" || d.item == o.item) && d.item.kind != kindAlias &&
			reflect.DeepEqual(d.args, o.args)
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
	return r.walk(m, u.path, nil, ns, first)
}

// glob looks name up through `use path::*`. An unreadable path is unknown.
func (r *resolver) glob(m *mod, u useDecl, name string, ns namespace, first lookup) found {
	var res found
	target := r.usePath(m, u, nsType, first)
	res.unknown = target.unknown || target.empty()
	for _, d := range r.unalias(target, nil).defs {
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
	return r.walk(m, segs, nil, ns, r.inModule(m))
}

// walk resolves a path whose first plain segment is found by first. args are the
// type arguments written on its type, nil when there are none.
func (r *resolver) walk(m *mod, segs []string, args []typ, ns namespace, first lookup) found {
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
		cur = r.step(cur, args, seg, segNS, m)
	}
	return cur
}

// step resolves seg inside every definition of cur.
func (r *resolver) step(cur found, args []typ, seg string, ns namespace, from *mod) found {
	cur = r.unalias(cur, args)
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

// unalias replaces each type alias with the type it names. args are the type
// arguments written on f, nil when there are none.
func (r *resolver) unalias(f found, args []typ) found {
	res := found{unknown: f.unknown, hard: f.hard}
	for _, d := range f.defs {
		if d.item == nil || d.item.kind != kindAlias {
			if d.args == nil {
				d.args = args
			}
			res.add(found{defs: []def{d}})
			continue
		}
		if r.steps += 100; r.steps > maxSteps {
			return unknown
		}
		bound := map[string]typ{}
		for i, p := range d.item.params {
			bound[p] = typ{kind: typInfer}
			if args != nil {
				bound[p] = argAt(args, i)
			}
		}
		target := r.typeArgs(d.item.args, d.in, bound, r.inModule(d.in))
		res.add(r.unalias(r.path(d.in, d.item.alias, nsType), target))
	}
	return res
}

// associated finds the inherent method seg of the type d, in the impl blocks
// that certainly cover its type arguments. A trait's method, an
// enum's variant and anything else is not one, so it is unknown.
func (r *resolver) associated(d def, seg string, onSelf bool) found {
	if d.item == nil || (d.item.kind != kindStruct && d.item.kind != kindEnum) {
		return unknown
	}
	var res found
	for _, m := range r.methods(d.in.crate)[d.item.id][seg] {
		if (!onSelf || m.method.hasSelf) && r.fits(d.args, m.args, len(d.item.params)) {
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
			args := own.typeArgs(impl.args, m, bindParams(impl.params, typParam), own.inModule(m))
			for _, d := range own.unalias(own.path(m, impl.self, nsType), args).defs {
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
					byName[me.name] = append(byName[me.name], def{method: me, in: m, args: d.args})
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
