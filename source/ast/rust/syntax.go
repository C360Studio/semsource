package rust

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	sitter "github.com/smacker/go-tree-sitter"

	"github.com/c360studio/semsource/source/ast"
)

// fileSyntax is what one file declares, with nothing resolved.
type fileSyntax struct {
	rel     string
	hash    string
	size    int64
	modTime int64
	root    *scopeMod
	symbols int
	macros  map[string]bool // macro_rules! names
}

// scopeMod is a module whose items are written in this file: the file's own
// module, or an inline `mod name { .. }`.
type scopeMod struct {
	name  string
	start uint32   // identifies the module within one content
	scope []string // enclosing inline modules, this one last
	vis   visibility
	test  bool
	items []item
	uses  []useDecl
	subs  []*scopeMod
	decls []modDecl
	impls []*implDecl
}

// modDecl is `mod name;`, whose items are in another file.
type modDecl struct {
	name string
	vis  visibility
	path string // #[path = ".."], or ""
	// doubtful marks a path that depends on a #[cfg_attr]: the file is unknown.
	doubtful bool
	test     bool
}

type itemKind int

const (
	kindFn itemKind = iota
	kindStruct
	kindEnum
	kindTrait
	kindAlias
	kindValue // const, static, a foreign item: never a link target
)

// item is one named declaration of a module.
type item struct {
	name     string
	kind     itemKind
	vis      visibility
	id       string
	alias    []string // an alias's target path; nil when it is not a path
	generic  bool     // it has type or const parameters
	methods  []string // a trait's
	derives  []string // a type's derived traits, by last name
	variants map[string]bool
	tuple    bool // a tuple or unit struct, which is also a value
}

// implDecl is one impl block.
type implDecl struct {
	self    []string // the self type's path; nil when it names no single type
	on      []string // the same with references taken off
	trait   []string // nil for an inherent block
	isTrait bool
	// always marks a block for every type its self path can name: it fixes no
	// type argument and sets no bound.
	always bool
	// header is the block's parameters, self type and where clause: what holds
	// in one block holds in every block of the module with the same.
	header string
	// blanket marks a trait block for a type parameter, or a reference to one.
	blanket bool
	methods []method
}

type method struct {
	name    string
	id      string
	hasSelf bool
}

// useDecl is one name a `use` or `extern crate` brings in.
type useDecl struct {
	path     []string
	name     string
	vis      visibility
	glob     bool
	typeOnly bool // `use a::{self}`
	external bool // `extern crate`: the path starts at a crate name
}

// visibility is who can see an item.
type visibility int

const (
	visPrivate visibility = iota
	visSuper
	visCrate // pub(crate) and pub(in ..)
	visPublic
)

// body is a declaration whose expression is walked for calls.
type body struct {
	entity *ast.CodeEntity
	decl   *sitter.Node // the fn, const or static
	mod    *scopeMod
	impl   *implDecl // nil outside an impl block
	params []string  // type parameters in scope
}

type implBlock struct {
	entity *ast.CodeEntity
	mod    *scopeMod
	impl   *implDecl
}

// extractor reads one file's tree. Its node-bearing results (bodies) are valid
// only while the tree is open.
type extractor struct {
	p   *Parser
	rel string
	src []byte

	entities   []*ast.CodeEntity
	top        []*ast.CodeEntity
	bodies     []body
	implBlocks []implBlock
	imports    []string
	macros     map[string]bool
}

func (x *extractor) file(root *sitter.Node) *fileSyntax {
	x.macros = map[string]bool{}
	m := &scopeMod{start: root.StartByte()}
	x.items(root, m, nil)
	return &fileSyntax{rel: x.rel, root: m, symbols: len(x.entities), macros: x.macros}
}

// leading is what precedes an item: its attributes and doc comment.
type leading struct {
	attrs []*sitter.Node
	doc   []string
}

// items reads a module's declarations. parent is the inline module's entity,
// nil at the top of the file.
func (x *extractor) items(list *sitter.Node, m *scopeMod, parent *ast.CodeEntity) {
	var lead leading
	for i := 0; i < int(list.NamedChildCount()); i++ {
		n := list.NamedChild(i)
		switch n.Type() {
		case "inner_attribute_item":
			m.test = m.test || isTestAttr(attrText(n, x.src))
		case "attribute_item":
			lead.attrs = append(lead.attrs, n)
		case "line_comment", "block_comment":
			lead.addDoc(n, x.src)
		default:
			x.item(n, m, parent, lead)
			lead = leading{}
		}
	}
}

func (x *extractor) item(n *sitter.Node, m *scopeMod, parent *ast.CodeEntity, lead leading) {
	vis := visibilityOf(n, x.src)
	name := nameOf(n, "name", x.src)
	test := m.test || lead.test(x.src)
	switch n.Type() {
	case "use_declaration":
		uses := collectUses(n.ChildByFieldName("argument"), nil, vis, x.src)
		m.uses = append(m.uses, uses...)
		for _, u := range uses {
			p := strings.TrimPrefix(strings.Join(u.path, "::"), "::")
			if u.glob {
				p += "::*"
			}
			if !slices.Contains(x.imports, p) {
				x.imports = append(x.imports, p)
			}
		}
	case "extern_crate_declaration":
		m.uses = append(m.uses, externCrate(n, vis, x.src))
	case "macro_definition":
		x.macros[name] = true
	case "foreign_mod_item":
		// A foreign function has no body here; its name still hides others.
		eachNamed(n.ChildByFieldName("body"), func(c *sitter.Node) {
			m.items = append(m.items, item{name: nameOf(c, "name", x.src), kind: kindValue, vis: visibilityOf(c, x.src)})
		})
	case "mod_item":
		x.module(n, m, parent, lead, name, vis, test)
	case "impl_item":
		x.implBlock(n, m, parent, lead, test)
	case "function_item":
		e := x.callable(ast.TypeFunction, n, m.scope, name, vis, test, lead)
		x.add(e, parent)
		m.items = append(m.items, item{name: name, kind: kindFn, vis: vis, id: e.ID})
		x.bodies = append(x.bodies, body{entity: e, decl: n, mod: m, params: typeParams(n, x.src)})
	case "struct_item", "union_item", "enum_item", "trait_item", "type_item":
		x.typeItem(n, m, parent, lead, name, vis, test)
	case "const_item", "static_item":
		if name == "_" {
			return
		}
		e := x.constant(n, m, m.scope, name, vis, test, lead, nil, nil)
		x.add(e, parent)
		m.items = append(m.items, item{name: name, kind: kindValue, vis: vis, id: e.ID})
	}
}

func (x *extractor) module(n *sitter.Node, m *scopeMod, parent *ast.CodeEntity, lead leading, name string, vis visibility, test bool) {
	list := n.ChildByFieldName("body")
	if list == nil {
		path, doubtful := lead.modPath(x.src)
		m.decls = append(m.decls, modDecl{name: name, vis: vis, path: path, doubtful: doubtful, test: test})
		return
	}
	sub := &scopeMod{name: name, start: n.StartByte(), vis: vis, test: test, scope: appended(m.scope, name)}
	e := x.entity(ast.TypeModule, n, m.scope, name, vis, test, lead)
	x.add(e, parent)
	m.subs = append(m.subs, sub)
	x.items(list, sub, e)
	e.Test = sub.test
}

func (x *extractor) typeItem(n *sitter.Node, m *scopeMod, parent *ast.CodeEntity, lead leading, name string, vis visibility, test bool) {
	params := typeParams(n, x.src)
	it := item{name: name, vis: vis, generic: len(params) > 0, derives: lead.derives(x.src)}
	kind := ast.TypeStruct
	switch n.Type() {
	case "struct_item", "union_item":
		it.kind = kindStruct
		b := n.ChildByFieldName("body")
		it.tuple = b == nil || b.Type() == "ordered_field_declaration_list"
	case "enum_item":
		it.kind, kind = kindEnum, ast.TypeEnum
		it.variants = map[string]bool{}
		eachNamed(n.ChildByFieldName("body"), func(c *sitter.Node) {
			if c.Type() == "enum_variant" {
				it.variants[nameOf(c, "name", x.src)] = true
			}
		})
	case "trait_item":
		it.kind, kind = kindTrait, ast.TypeTrait
	case "type_item":
		it.kind, kind = kindAlias, ast.TypeType
		it.alias = pathOf(n.ChildByFieldName("type"), x.src)
		if len(it.alias) == 1 && slices.Contains(params, it.alias[0]) {
			it.alias = nil
		}
	}
	e := x.entity(kind, n, m.scope, name, vis, test, lead)
	x.add(e, parent)
	it.id = e.ID
	if it.kind == kindTrait {
		eachNamed(n.ChildByFieldName("body"), func(c *sitter.Node) {
			it.methods = append(it.methods, nameOf(c, "name", x.src))
		})
	}
	m.items = append(m.items, it)
	if it.kind == kindTrait {
		x.members(n, m, appended(m.scope, name), e, vis, test, nil)
	}
}

// implBlock reads an impl. Its ID scope is the self type and, for a trait impl,
// the trait, so two traits' methods of one name stay apart.
func (x *extractor) implBlock(n *sitter.Node, m *scopeMod, parent *ast.CodeEntity, lead leading, test bool) {
	params := typeParams(n, x.src)
	selfType, trait := n.ChildByFieldName("type"), n.ChildByFieldName("trait")
	if selfType == nil {
		return
	}
	bare := selfType
	for bare.Type() == "reference_type" && bare.ChildByFieldName("type") != nil {
		bare = bare.ChildByFieldName("type") // a method call reaches &T's methods too
	}
	impl := &implDecl{self: pathOf(selfType, x.src), on: pathOf(bare, x.src), isTrait: trait != nil, always: unconditional(n, params, x.src), header: header(n, x.src)}
	if len(impl.on) == 1 && slices.Contains(params, impl.on[0]) {
		impl.self, impl.on, impl.blanket = nil, nil, true // no one type
	}
	self := selfLabel(selfType, params, x.src)
	scope := appended(m.scope, self)
	// The title is also the ID's last part, as for every symbol: a version diff
	// matches a symbol whose ID was cut by its title.
	title := "impl " + self
	if trait != nil {
		label := typeLabel(trait, params, x.src)
		if negative(n) {
			label = "!" + label
		} else {
			impl.trait = pathOf(trait, x.src)
		}
		scope = appended(scope, label)
		title = "impl " + label + " for " + self
	}
	e := x.callable(ast.TypeImpl, n, m.scope, title, visPrivate, test, lead)
	x.add(e, parent)
	m.impls = append(m.impls, impl)
	x.implBlocks = append(x.implBlocks, implBlock{entity: e, mod: m, impl: impl})
	x.members(n, m, scope, e, visPrivate, test, impl)
}

// members reads the functions and constants of a trait or an impl block.
func (x *extractor) members(n *sitter.Node, m *scopeMod, scope []string, parent *ast.CodeEntity, vis visibility, test bool, impl *implDecl) {
	params := typeParams(n, x.src)
	var lead leading
	eachNamed(n.ChildByFieldName("body"), func(c *sitter.Node) {
		switch c.Type() {
		case "attribute_item":
			lead.attrs = append(lead.attrs, c)
			return
		case "line_comment", "block_comment":
			lead.addDoc(c, x.src)
			return
		}
		name := nameOf(c, "name", x.src)
		if impl != nil && !impl.isTrait {
			vis = visibilityOf(c, x.src)
		}
		switch c.Type() {
		case "function_item", "function_signature_item":
			e := x.callable(ast.TypeMethod, c, scope, name, vis, test || lead.test(x.src), lead)
			x.add(e, parent)
			if impl != nil {
				impl.methods = append(impl.methods, method{name: name, id: e.ID, hasSelf: selfParam(c, x.src) != nil})
			}
			if c.Type() == "function_item" {
				x.bodies = append(x.bodies, body{entity: e, decl: c, mod: m, impl: impl,
					params: append(typeParams(c, x.src), params...)})
			}
		case "const_item":
			if name != "_" {
				x.add(x.constant(c, m, scope, name, vis, test, lead, impl, params), parent)
			}
		}
		lead = leading{}
	})
}

func (x *extractor) constant(n *sitter.Node, m *scopeMod, scope []string, name string, vis visibility, test bool, lead leading, impl *implDecl, params []string) *ast.CodeEntity {
	kind := ast.TypeConst
	if n.Type() == "static_item" {
		kind = ast.TypeVar
	}
	e := x.entity(kind, n, scope, name, vis, test, lead)
	x.bodies = append(x.bodies, body{entity: e, decl: n, mod: m, impl: impl, params: params})
	return e
}

// callable builds an entity whose signature is everything before its body.
func (x *extractor) callable(kind ast.CodeEntityType, n *sitter.Node, scope []string, name string, vis visibility, test bool, lead leading) *ast.CodeEntity {
	e := x.entity(kind, n, scope, name, vis, test, lead)
	end := n.EndByte()
	if b := n.ChildByFieldName("body"); b != nil {
		end = b.StartByte()
	}
	e.Signature = strings.TrimSuffix(collapse(string(x.src[n.StartByte():end])), ";")
	return e
}

func (x *extractor) entity(kind ast.CodeEntityType, n *sitter.Node, scope []string, name string, vis visibility, test bool, lead leading) *ast.CodeEntity {
	e := ast.NewScopedCodeEntity(x.p.authority, domain, x.p.project, kind, scope, name, x.rel)
	e.Visibility = ast.VisibilityPrivate
	if vis == visPublic {
		e.Visibility = ast.VisibilityPublic
	}
	e.StartLine = int(n.StartPoint().Row) + 1
	e.EndLine = int(n.EndPoint().Row) + 1
	e.DocComment = strings.TrimSpace(strings.Join(lead.doc, "\n"))
	e.Test = test
	return e
}

func (x *extractor) add(e, parent *ast.CodeEntity) {
	x.entities = append(x.entities, e)
	if parent == nil {
		x.top = append(x.top, e)
		return
	}
	e.ContainedBy = parent.ID
	parent.Contains = append(parent.Contains, e.ID)
}

func (l *leading) addDoc(n *sitter.Node, src []byte) {
	if n.ChildByFieldName("outer") == nil {
		return
	}
	doc := text(n.ChildByFieldName("doc"), src)
	if n.Type() == "block_comment" {
		l.doc = append(l.doc, ast.CleanDocCommentBlock("/**"+doc+"*/"))
		return
	}
	l.doc = append(l.doc, strings.TrimRight(strings.TrimPrefix(doc, " "), " \t\r\n"))
}

func (l leading) test(src []byte) bool {
	return slices.ContainsFunc(l.attrs, func(n *sitter.Node) bool { return isTestAttr(attrText(n, src)) })
}

// derives lists the traits of #[derive(..)], each by its last name.
func (l leading) derives(src []byte) []string {
	var out []string
	for _, n := range l.attrs {
		list, ok := strings.CutPrefix(attrText(n, src), "derive(")
		if !ok {
			continue
		}
		for _, t := range strings.Split(strings.TrimSuffix(list, ")"), ",") {
			if t != "" {
				out = append(out, t[strings.LastIndex(t, ":")+1:])
			}
		}
	}
	return out
}

// modPath reads #[path = ".."]. A path under #[cfg_attr] depends on the build.
func (l leading) modPath(src []byte) (path string, doubtful bool) {
	for _, n := range l.attrs {
		a := attrText(n, src)
		if rest, ok := strings.CutPrefix(a, "path="); ok {
			path = strings.Trim(rest, `"`)
		}
		if strings.HasPrefix(a, "cfg_attr(") && strings.Contains(a, "path=") {
			doubtful = true
		}
	}
	return path, doubtful
}

// attrText is an attribute without its brackets and without white space.
func attrText(n *sitter.Node, src []byte) string {
	s := strings.Join(strings.Fields(text(n, src)), "")
	return strings.TrimSuffix(strings.TrimLeft(s, "#!["), "]")
}

// isTestAttr reports #[test], #[x::test], #[cfg(test)] and #[cfg(all(test, ..))].
func isTestAttr(a string) bool {
	if name, _, _ := strings.Cut(a, "("); name == "test" || strings.HasSuffix(name, "::test") {
		return true
	}
	pred, ok := strings.CutPrefix(a, "cfg(")
	if !ok {
		return false
	}
	pred = strings.TrimSuffix(pred, ")")
	inner, ok := strings.CutPrefix(pred, "all(")
	if !ok {
		return pred == "test"
	}
	depth, from := 0, 0
	inner = strings.TrimSuffix(inner, ")") + ","
	for i, r := range inner {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				if inner[from:i] == "test" {
					return true
				}
				from = i + 1
			}
		}
	}
	return false
}

// collectUses flattens a use tree into the names it binds.
func collectUses(n *sitter.Node, prefix []string, vis visibility, src []byte) []useDecl {
	if n == nil {
		return nil
	}
	join := func(p []string) []string { return append(slices.Clone(prefix), p...) }
	switch n.Type() {
	case "use_list":
		var out []useDecl
		eachNamed(n, func(c *sitter.Node) { out = append(out, collectUses(c, prefix, vis, src)...) })
		return out
	case "scoped_use_list":
		p := prefix
		if pn := n.ChildByFieldName("path"); pn != nil {
			segs := pathOf(pn, src)
			if segs == nil {
				return nil
			}
			p = join(segs)
		} else if len(prefix) == 0 {
			p = []string{""} // use ::{a, b}
		}
		return collectUses(n.ChildByFieldName("list"), p, vis, src)
	case "use_wildcard":
		p := prefix
		if n.NamedChildCount() > 0 {
			segs := pathOf(n.NamedChild(0), src)
			if segs == nil {
				return nil
			}
			p = join(segs)
		}
		return []useDecl{{path: p, vis: vis, glob: true}}
	case "use_as_clause":
		segs := pathOf(n.ChildByFieldName("path"), src)
		if segs == nil {
			return nil
		}
		u := useDecl{path: join(segs), name: nameOf(n, "alias", src), vis: vis}
		return []useDecl{u.trimSelf(prefix)}
	}
	segs := pathOf(n, src)
	if segs == nil {
		return nil
	}
	u := useDecl{path: join(segs), name: segs[len(segs)-1], vis: vis}
	return []useDecl{u.trimSelf(prefix)}
}

// trimSelf rewrites `a::{self}` to a type-only import of a.
func (u useDecl) trimSelf(prefix []string) useDecl {
	if len(prefix) == 0 || u.path[len(u.path)-1] != "self" {
		return u
	}
	u.path = u.path[:len(u.path)-1]
	u.typeOnly = true
	if u.name == "self" {
		u.name = u.path[len(u.path)-1]
	}
	return u
}

func externCrate(n *sitter.Node, vis visibility, src []byte) useDecl {
	name := nameOf(n, "name", src)
	u := useDecl{path: []string{name}, name: name, vis: vis, typeOnly: true, external: true}
	if a := n.ChildByFieldName("alias"); a != nil {
		u.name = strings.TrimPrefix(text(a, src), "r#")
	}
	return u
}

// pathOf reads a path as its segments without type arguments; a leading `::` is
// an empty first segment. nil when the node is not a plain path.
func pathOf(n *sitter.Node, src []byte) []string {
	if n == nil {
		return nil
	}
	switch n.Type() {
	case "identifier", "type_identifier", "crate", "self", "super":
		return []string{strings.TrimPrefix(text(n, src), "r#")}
	case "generic_type", "generic_type_with_turbofish":
		return pathOf(n.ChildByFieldName("type"), src)
	case "scoped_identifier", "scoped_type_identifier":
		head := []string{""}
		if p := n.ChildByFieldName("path"); p != nil {
			if head = pathOf(p, src); head == nil {
				return nil
			}
		}
		last := pathOf(n.ChildByFieldName("name"), src)
		if last == nil {
			return nil
		}
		return append(head, last...)
	}
	return nil
}

func header(impl *sitter.Node, src []byte) string {
	out := text(impl.ChildByFieldName("type_parameters"), src) + " " + text(impl.ChildByFieldName("type"), src)
	eachNamed(impl, func(c *sitter.Node) {
		if c.Type() == "where_clause" {
			out += " " + text(c, src)
		}
	})
	return collapse(out)
}

// unconditional reports whether an impl block holds for every choice of its self
// type's arguments: each is a parameter of its own with no bound.
func unconditional(impl *sitter.Node, params []string, src []byte) bool {
	for i := range int(impl.NamedChildCount()) {
		if impl.NamedChild(i).Type() == "where_clause" {
			return false
		}
	}
	plain := true
	eachNamed(impl.ChildByFieldName("type_parameters"), func(p *sitter.Node) {
		if p.ChildByFieldName("bounds") != nil {
			plain = false
		}
	})
	self, args := impl.ChildByFieldName("type"), 0
	if self.Type() == "generic_type" {
		eachNamed(self.ChildByFieldName("type_arguments"), func(a *sitter.Node) {
			if a.Type() == "lifetime" || isComment(a) {
				return
			}
			plain = plain && slices.Contains(params, text(a, src))
			args++
		})
	}
	return plain && args > 0 && args == len(params) // one used twice is counted twice
}

// selfLabel is a self type's label. Type arguments that are only the impl's own
// parameters say nothing, so `Foo<T>` reads `Foo`.
func selfLabel(n *sitter.Node, params []string, src []byte) string {
	if n.Type() == "generic_type" {
		plain := true
		eachNamed(n.ChildByFieldName("type_arguments"), func(a *sitter.Node) {
			s := text(a, src)
			if a.Type() != "lifetime" && !isComment(a) && s != "_" && !slices.Contains(params, s) {
				plain = false
			}
		})
		if plain {
			n = n.ChildByFieldName("type")
		}
	}
	return typeLabel(n, params, src)
}

// typeLabel is a type's text for an entity ID, the same however the source is
// laid out, with `_` for each of the impl's own parameters: two impls that differ
// only in those would overlap, and renaming one must not move the ID.
func typeLabel(n *sitter.Node, params []string, src []byte) string {
	var toks []string
	var walk func(n *sitter.Node)
	walk = func(n *sitter.Node) {
		switch {
		case isComment(n):
		case n.Type() == "lifetime":
			s := text(n, src)
			if s != "'static" {
				s = "'_"
			}
			toks = append(toks, s)
		case n.ChildCount() == 0:
			s := text(n, src)
			p := n.Parent()
			if !lastSegment(n) && slices.Contains(params, s) {
				s = "_"
			}
			last := len(toks) - 1
			oneTuple := p != nil && p.Type() == "tuple_type" && elements(p) == 1
			if (s == ">" || s == ")" || s == "]") && last >= 0 && toks[last] == "," && !oneTuple {
				toks = toks[:last]
			}
			toks = append(toks, s)
		default:
			for i := 0; i < int(n.ChildCount()); i++ {
				walk(n.Child(i))
			}
		}
	}
	walk(n)
	var b strings.Builder
	for i, s := range toks {
		if i > 0 && (wordEnd(toks[i-1]) && wordStart(s) || slices.Contains([]string{",", ";", "->", "+", "="}, toks[i-1]) || slices.Contains([]string{"->", "+", "="}, s)) {
			b.WriteByte(' ')
		}
		b.WriteString(s)
	}
	return b.String()
}

func isComment(n *sitter.Node) bool { return strings.HasSuffix(n.Type(), "_comment") }

// elements counts a node's named children other than comments.
func elements(n *sitter.Node) (count int) {
	eachNamed(n, func(c *sitter.Node) {
		if !isComment(c) {
			count++
		}
	})
	return count
}

// lastSegment reports the T of `m::T`, which is never a type parameter.
func lastSegment(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil || !strings.HasPrefix(p.Type(), "scoped_") {
		return false
	}
	name := p.ChildByFieldName("name")
	return name != nil && name.Equal(n)
}

func wordEnd(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func wordStart(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == '_' || r == '\'' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// typeParams lists an item's type and const parameters.
func typeParams(n *sitter.Node, src []byte) []string {
	var out []string
	eachNamed(n.ChildByFieldName("type_parameters"), func(c *sitter.Node) {
		for _, field := range []string{"left", "name"} {
			if f := c.ChildByFieldName(field); f != nil {
				c = f
			}
		}
		if c.Type() == "type_identifier" || c.Type() == "identifier" {
			out = append(out, text(c, src))
		}
	})
	return out
}

// selfParam returns a method's self parameter, or nil.
func selfParam(fn *sitter.Node, src []byte) *sitter.Node {
	var self *sitter.Node
	eachNamed(fn.ChildByFieldName("parameters"), func(c *sitter.Node) {
		if c.Type() == "self_parameter" || text(c.ChildByFieldName("pattern"), src) == "self" {
			self = c
		}
	})
	return self
}

func negative(impl *sitter.Node) bool {
	for i := 0; i < int(impl.ChildCount()); i++ {
		if impl.Child(i).Type() == "!" {
			return true
		}
	}
	return false
}

func visibilityOf(n *sitter.Node, src []byte) visibility {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() != "visibility_modifier" {
			continue
		}
		switch strings.Join(strings.Fields(text(c, src)), "") {
		case "pub":
			return visPublic
		case "pub(super)":
			return visSuper
		case "pub(self)":
			return visPrivate
		}
		return visCrate
	}
	return visPrivate
}

func eachNamed(n *sitter.Node, f func(*sitter.Node)) {
	if n == nil {
		return
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		f(n.NamedChild(i))
	}
}

func text(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	return n.Content(src)
}

// nameOf reads a name field; the raw identifier r#match names match.
func nameOf(n *sitter.Node, field string, src []byte) string {
	return strings.TrimPrefix(text(n.ChildByFieldName(field), src), "r#")
}

func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// appended is append without sharing the backing array.
func appended(s []string, v string) []string { return append(slices.Clone(s), v) }
