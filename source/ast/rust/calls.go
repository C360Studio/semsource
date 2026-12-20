package rust

import (
	"context"
	"slices"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"

	"github.com/c360studio/semsource/source/ast"
)

// frame is one lexical scope inside a function body.
type frame struct {
	up     *frame
	values map[string]bool // parameters and let bindings
	types  map[string]bool // type parameters
	items  map[string]bool // items declared in the block
	uses   []useDecl
	fn     bool // a function's outermost frame: outer locals end here
}

func (f *frame) child() *frame { return &frame{up: f, values: map[string]bool{}} }

// params lists the type parameters in scope.
func (f *frame) params() []string {
	var out []string
	for ; f != nil; f = f.up {
		for t := range f.types {
			out = append(out, t)
		}
	}
	return out
}

// caller is the declaration whose body is being walked.
type caller struct {
	p     *Parser
	nodes []*mod // the caller's module in each crate that holds it
	impl  *implDecl
	// pinned marks `self: Pin<..>`, whose own methods come first.
	pinned bool
	macros int // depth of macro arguments being read
	src    []byte
	entity *ast.CodeEntity
}

// linkBody sets the entity's calls.
func (p *Parser) linkBody(b body, nodes []*mod, src []byte) {
	c := caller{p: p, nodes: nodes, impl: b.impl, src: src, entity: b.entity}
	fr := c.enter(b.decl, nil, b.params)
	if self := selfParam(b.decl, src); self != nil {
		c.pinned = strings.Contains(text(self, src), "Pin<")
	}
	c.walk(b.decl.ChildByFieldName("body"), fr)
	c.walk(b.decl.ChildByFieldName("value"), fr) // a const or static
}

// enter opens a function's frame and binds its parameters.
func (c caller) enter(fn *sitter.Node, up *frame, params []string) *frame {
	fr := &frame{up: up, values: map[string]bool{}, types: map[string]bool{}, fn: true}
	for _, t := range params {
		fr.types[t] = true
	}
	eachNamed(fn.ChildByFieldName("parameters"), func(n *sitter.Node) { c.bind(n, fr) })
	return fr
}

// walk visits an expression in source order, opening a frame wherever Rust
// opens a scope, and links each call it meets.
func (c caller) walk(n *sitter.Node, fr *frame) {
	if n == nil {
		return
	}
	switch n.Type() {
	case "block":
		fr = fr.child()
		c.hoist(n, fr)
	case "let_declaration":
		c.walk(n.ChildByFieldName("value"), fr)
		c.walk(n.ChildByFieldName("alternative"), fr)
		c.bind(n.ChildByFieldName("pattern"), fr)
		return
	case "let_condition":
		c.walk(n.ChildByFieldName("value"), fr)
		c.bind(n.ChildByFieldName("pattern"), fr)
		return
	case "if_expression":
		in := fr.child()
		c.walk(n.ChildByFieldName("condition"), in)
		c.walk(n.ChildByFieldName("consequence"), in)
		c.walk(n.ChildByFieldName("alternative"), fr)
		return
	case "while_expression":
		fr = fr.child()
	case "for_expression":
		c.walk(n.ChildByFieldName("value"), fr)
		in := fr.child()
		c.bind(n.ChildByFieldName("pattern"), in)
		c.walk(n.ChildByFieldName("body"), in)
		return
	case "match_arm":
		in := fr.child()
		if pat := n.ChildByFieldName("pattern"); pat != nil {
			c.bind(pat, in)
			c.walk(pat.ChildByFieldName("condition"), in)
		}
		c.walk(n.ChildByFieldName("value"), in)
		return
	case "closure_expression":
		in := fr.child()
		eachNamed(n.ChildByFieldName("parameters"), func(p *sitter.Node) { c.bind(p, in) })
		c.walk(n.ChildByFieldName("body"), in)
		return
	case "function_item":
		// A nested function is not an entity: its calls are its owner's.
		c.impl = nil
		c.walk(n.ChildByFieldName("body"), c.enter(n, fr, typeParams(n, c.src)))
		return
	case "impl_item", "trait_item":
		// The same for a local impl's methods; their Self is not indexed.
		c.impl = nil
		eachNamed(n.ChildByFieldName("body"), func(m *sitter.Node) { c.walk(m, fr) })
		return
	case "macro_invocation":
		c.macro(n, fr)
		return
	case "mod_item", "macro_definition", "attribute_item", "use_declaration":
		return
	case "call_expression":
		c.call(n, fr)
	}
	eachNamed(n, func(k *sitter.Node) { c.walk(k, fr) })
}

// hoist records a block's items and imports, which are in scope throughout it.
func (c caller) hoist(block *sitter.Node, fr *frame) {
	eachNamed(block, func(n *sitter.Node) {
		switch n.Type() {
		case "use_declaration":
			fr.uses = append(fr.uses, collectUses(n.ChildByFieldName("argument"), nil, visPrivate, c.src)...)
		case "function_item", "struct_item", "union_item", "enum_item", "trait_item", "type_item",
			"const_item", "static_item", "mod_item":
			if fr.items == nil {
				fr.items = map[string]bool{}
			}
			fr.items[nameOf(n, "name", c.src)] = true
		case "foreign_mod_item":
			if fr.items == nil {
				fr.items = map[string]bool{}
			}
			eachNamed(n.ChildByFieldName("body"), func(f *sitter.Node) {
				fr.items[nameOf(f, "name", c.src)] = true
			})
		}
	})
}

// bind adds every name a pattern or parameter introduces.
func (c caller) bind(n *sitter.Node, fr *frame) {
	if n == nil {
		return
	}
	switch n.Type() {
	case "identifier", "shorthand_field_identifier":
		fr.values[strings.TrimPrefix(text(n, c.src), "r#")] = true
		return
	case "scoped_identifier", "macro_invocation", "attribute_item", "lifetime":
		return
	case "parameter":
		c.bind(n.ChildByFieldName("pattern"), fr)
		return
	}
	skip := []*sitter.Node{n.ChildByFieldName("type"), n.ChildByFieldName("condition")}
	eachNamed(n, func(k *sitter.Node) {
		if !slices.ContainsFunc(skip, func(s *sitter.Node) bool { return s != nil && s.Equal(k) }) {
			c.bind(k, fr)
		}
	})
}

// argumentMacros are the standard macros whose arguments are evaluated as
// written, so a call in them is a call by the function that holds them.
var argumentMacros = map[string]bool{
	"assert": true, "assert_eq": true, "assert_ne": true,
	"debug_assert": true, "debug_assert_eq": true, "debug_assert_ne": true,
	"print": true, "println": true, "eprint": true, "eprintln": true,
	"format": true, "write": true, "writeln": true,
	"panic": true, "todo": true, "unreachable": true, "dbg": true, "vec": true,
}

// macro walks the arguments of a standard macro as expressions in fr. Any other
// macro, one the crate defines itself, and arguments that do not parse as
// expressions give nothing.
func (c caller) macro(n *sitter.Node, fr *frame) {
	path := pathOf(n.ChildByFieldName("macro"), c.src)
	if len(path) == 0 {
		return
	}
	name := path[len(path)-1]
	std := len(path) == 1 || len(path) == 2 && slices.Contains([]string{"std", "core", "alloc"}, path[0])
	if !std || !argumentMacros[name] {
		return
	}
	if slices.ContainsFunc(c.nodes, func(m *mod) bool { return m.crate.macros[name] }) {
		return
	}
	var args string
	eachNamed(n, func(k *sitter.Node) {
		if k.Type() == "token_tree" {
			args = text(k, c.src)
		}
	})
	if len(args) < 2 || !strings.Contains(args, "(") {
		return
	}
	// An array holds both forms, [a, b] and vec's [a; n]; a call also holds
	// the named arguments of a format macro, f(a, n = b).
	open, closing := "f(", ")"
	if name == "vec" {
		open, closing = "[", "]"
	}
	src := []byte("fn m() { " + open + args[1:len(args)-1] + "\n" + closing + "; }")
	tree, err := c.p.parser.ParseCtx(context.Background(), nil, src)
	if err != nil {
		return
	}
	defer tree.Close()
	if tree.RootNode().HasError() {
		return
	}
	expr := tree.RootNode().NamedChild(0).ChildByFieldName("body")
	c.src = src
	c.macros++
	if name == "vec" {
		c.walk(expr, fr)
		return
	}
	eachNamed(expr.NamedChild(0).NamedChild(0).ChildByFieldName("arguments"), func(a *sitter.Node) { c.walk(a, fr) })
}

// call links one call site.
func (c caller) call(n *sitter.Node, fr *frame) {
	fn := n.ChildByFieldName("function")
	if fn != nil && fn.Type() == "generic_function" {
		fn = fn.ChildByFieldName("function")
	}
	if fn == nil {
		return
	}
	form, resolve := c.target(fn, fr)
	id, agreed := "", true
	if resolve != nil {
		for _, m := range c.nodes {
			r := newResolver(m.crate.w)
			got := r.w.callee(resolve(r, m))
			if got == "" {
				continue
			}
			agreed = agreed && (id == "" || id == got)
			id = got
		}
	}
	if !agreed {
		id = "" // the file is in two crates that mean different functions
	}
	if c.p.onCall != nil {
		if c.macros > 0 {
			form = "macro " + form
		}
		c.p.onCall(c.entity, form, collapse(text(fn, c.src)), id)
	}
	if id != "" && !slices.Contains(c.entity.Calls, id) {
		c.entity.Calls = append(c.entity.Calls, id)
	}
}

// target classifies a callee and returns how to resolve it, or nil when its
// form is never linked.
func (c caller) target(fn *sitter.Node, fr *frame) (form string, resolve func(*resolver, *mod) found) {
	switch fn.Type() {
	case "field_expression":
		name := text(fn.ChildByFieldName("field"), c.src)
		if v := fn.ChildByFieldName("value"); v == nil || v.Type() != "self" {
			return "x.m()", nil
		}
		if c.impl == nil || c.impl.self == nil || c.pinned {
			return "self.m()", nil
		}
		return "self.m()", func(r *resolver, m *mod) found { return r.onSelf(m, c.impl, name, true) }
	case "identifier", "scoped_identifier":
	default:
		return "other", nil
	}
	segs := pathOf(fn, c.src)
	switch {
	case segs == nil:
		return "<T>::f()", nil
	case segs[0] == "Self":
		if c.impl == nil || c.impl.self == nil || len(segs) != 2 {
			return "Self::f()", nil
		}
		return "Self::f()", func(r *resolver, m *mod) found { return r.onSelf(m, c.impl, segs[1], false) }
	}
	form = "f()"
	if len(segs) > 1 {
		form = "path::f()"
	}
	params := fr.params()
	refs := typeArgs(fn, params, c.src)
	return form, func(r *resolver, m *mod) found {
		first := func(name string, ns namespace) found { return r.lexical(m, name, ns, fr, false) }
		var args []typ
		if refs != nil {
			args = r.typeArgs(refs, m, bindParams(params, typRigid), first)
		}
		return r.walk(m, segs, args, nsValue, first)
	}
}

// onSelf finds the inherent method name of an impl block's own type.
func (r *resolver) onSelf(m *mod, impl *implDecl, name string, onSelf bool) found {
	args := r.typeArgs(impl.args, m, bindParams(impl.params, typRigid), r.inModule(m))
	self := r.unalias(r.path(m, impl.self, nsType), args)
	res := found{unknown: self.unknown}
	for _, d := range self.defs {
		res.add(r.associated(d, name, onSelf))
	}
	return res
}

// lexical finds a name from inside a body: each enclosing block's bindings,
// items and imports, innermost first, then the module. inUse marks the first
// name of a block's own import, which a local binding does not hide.
func (r *resolver) lexical(m *mod, name string, ns namespace, fr *frame, inUse bool) found {
	if r.steps++; r.steps > maxSteps {
		return unknown
	}
	locals := !inUse
	for ; fr != nil; fr = fr.up {
		if fr.items[name] || ns == nsValue && locals && fr.values[name] || ns == nsType && fr.types[name] {
			return unknown
		}
		var res found
		scope := fr
		first := func(name string, ns namespace) found { return r.lexical(m, name, ns, scope, true) }
		// An import does not define its own first name.
		once := func(i int, read func() found) {
			key := blockUse{scope, i, ns}
			if r.uses[key] {
				r.cuts++
				return
			}
			r.uses[key] = true
			res.add(read())
			delete(r.uses, key)
		}
		for i, u := range fr.uses {
			if !u.glob && u.name == name {
				once(i, func() found { return r.use(m, u, ns, first) })
			}
		}
		if !res.empty() {
			return res
		}
		// shortcut: a glob's first name is sought in its sibling globs, and theirs
		// once more, but no deeper, or a block of many globs tries every order;
		// upgrade when real code chains globs further.
		for i, u := range fr.uses {
			if u.glob && len(r.uses) < 3 {
				once(i, func() found { return r.glob(m, u, name, ns, first) })
			}
		}
		if len(res.defs) > 0 {
			return found{defs: res.defs}
		}
		if res.unknown {
			return res
		}
		locals = locals && !fr.fn
	}
	return r.lookup(m, name, ns, m)
}

// linkImpl links an impl block to its type and its trait.
func (p *Parser) linkImpl(b implBlock, nodes []*mod) {
	link := func(path []string) (id string) {
		for _, m := range nodes {
			r := newResolver(m.crate.w)
			f := r.path(m, path, nsType)
			if path == nil || f.unknown || len(f.defs) != 1 || f.defs[0].item == nil {
				continue
			}
			d := f.defs[0]
			if !r.w.publishes(d.in.file) {
				continue
			}
			if id != "" && id != d.item.id {
				return ""
			}
			id = d.item.id
		}
		return id
	}
	if id := link(b.impl.self); id != "" {
		b.entity.References = []string{id}
	}
	if id := link(b.impl.trait); id != "" {
		b.entity.Implements = []string{id}
	}
}
