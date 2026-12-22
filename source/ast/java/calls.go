package java

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/java"

	"github.com/c360studio/semsource/source/ast"
)

// Java call-graph extraction (code-call-graph, Java delta). A call resolves to
// the entity ID of its callee's DEFINITION so `code.relationship.calls` edges
// connect instead of dangling. Resolution is driven entirely by DECLARATIONS —
// Java requires them, so a receiver's type is knowable without any inference —
// and it FAILS INERT: an edge is emitted only once the resolved target file is
// confirmed to declare a method of that name.
//
// Emitting nothing (never a wrong edge): a chained call (`a().b()`), `super.`,
// a `var`-declared receiver, a receiver name declared with conflicting types in
// one method, a type name that cannot be bound to exactly one in-tree file, and
// a resolved target whose class and ancestors declare no such method.
//
// Receiver tables include INHERITED fields: the enclosing class's own fields
// plus every visible (non-private) ancestor field through the same supers walk
// and cap, nearest declaration winning and same-depth type conflicts dropped
// (#141 — the OSH `rootPerm` gap, where the field lives on a superclass in
// another file).

// ancestorDepthCap bounds the extends/implements walk. Java hierarchies are far
// shallower than this; the cap exists so a malformed or cyclic tree terminates.
const ancestorDepthCap = 12

// classMembers records, for one type declaration, exactly the member entities
// parser.go creates for it, plus the members Java gives a record or enum with
// no declaration (implicit, never a call target). That parity is load-bearing:
// naming anything else here would point a call edge at an entity that does not
// exist.
type classMembers struct {
	name string
	kind ast.CodeEntityType
	// methodScope is the scope chain entities declared in this type are built
	// with — the enclosing chain plus this type's own name, matching the
	// childScope extractClass/extractInterface pass to their members.
	methodScope []string
	// methods maps a method name to each overload's signature, in declaration
	// order; ctors lists the explicit constructors. A call selects among them
	// by arity (overloads.go), and the signature's suffix builds the target ID.
	methods map[string][]callableSig
	ctors   []callableSig
	// typeVars maps the type variables in scope for this type's members — its
	// own and its enclosing types' — to their first bound, for the overload
	// hash.
	typeVars map[string]string
	supers   []string // extends + implements, as written
	// superArgs holds, per supers entry, its type arguments as written: each
	// erased (`Repo<List<User>>` gives `List`) with its own type arguments
	// kept beside; nil when it is raw or an argument is a wildcard. typeParams
	// lists this type's own type variables in order: superBindings pairs them.
	superArgs  [][]typeArg
	typeParams []string
	// boundScope maps this type's own variables to the scope their bound's
	// text was written in, the header declaring them (boundScopes). Absent
	// means not known, and the bound proves nothing (#824).
	boundScope map[string]string
	// implicitBound marks this type's own variables written with no bound:
	// each erases to java.lang.Object, never to a name a package could rebind
	// (#834, review round 1 on #836).
	implicitBound map[string]bool
	// fields maps a class body's field names to their declared type and
	// visibility. Carried here so an INHERITED field can type a receiver:
	// `rootPerm.m()` in a subclass of the class declaring `public final
	// ModulePermissions rootPerm` must resolve like an own field (the OSH P01
	// gap, #141). Interface constants stay excluded, same as the own-class
	// table.
	fields map[string]fieldDecl
	// memberTypes maps the name of every type declared directly in a class or
	// interface body to its declaration (type_scope.go).
	memberTypes map[string]memberType
}

// fieldAccess is a field's declared visibility, deciding whether an ancestor
// walk may hand it to a subclass.
type fieldAccess int

const (
	accessPackagePrivate fieldAccess = iota // no modifier
	accessPrivate
	accessProtected
	accessPublic
)

// fieldDecl is one field declaration as its own class wrote it.
type fieldDecl struct {
	typeName string
	access   fieldAccess
}

// typedField is a receiver-table entry: the declared type name AND the file and
// type it was written in. The place matters as much as the name — an ancestor's `Perms`
// binds through the ANCESTOR file's imports and package, where the same simple
// name may denote a different type than in the subclass's file (the same
// hazard cachedMembers.imports documents for the method walk).
type typedField struct {
	typeName string
	declRel  string
	// declScope is the declaring type's dotted scope (classMembers.scope).
	declScope string
	// outer marks an enclosing type's name kept with no target in a nested
	// type's table (withOuterNames): a parameter or local overrides it.
	outer bool
	// shadows names what the method declaring a parameter or local makes
	// visible where its type is written (callScope.shadows); nil for a field.
	shadows map[string]bool
}

// scope is the type's scope chain, dotted: its key in a file's type index.
func (cm *classMembers) scope() string { return strings.Join(cm.methodScope, ".") }

// outerScope is the scope a type's own header is written in: the enclosing
// type's, or "" for a top-level type.
func outerScope(scope string) string {
	if i := strings.LastIndex(scope, "."); i >= 0 {
		return scope[:i]
	}
	return ""
}

// classRef pairs a resolved class with the file that defines it, which is what
// an entity ID needs.
type classRef struct {
	cm  *classMembers
	rel string
	// args binds cm's own type variables, for an ancestor reached through a
	// parameterized supertype (superBindings), or the start's to themselves
	// (withOwnArgs); nil on a generic ancestor means it is raw.
	args map[string]typeArg
}

// typeArg is a type variable's argument: an erased type name with its array
// brackets, the file and scope it was written in, where it resolves, and its
// own type arguments as written. varKey is set when the argument is itself a
// type variable, naming which one, so only that variable matches it.
type typeArg struct {
	text, rel, scope string
	args             string
	argVars          bool
	qualified        bool
	unproved         bool // its text's scope is not known: it proves no type
	varKey           string
}

// withOwnArgs binds the walk's start type's own variables to themselves, so
// an ancestor's parameter written through one is that variable, compared by
// identity; a nil args map then means only a raw ancestor.
func withOwnArgs(start classRef) classRef {
	start.args = make(map[string]typeArg, len(start.cm.typeParams))
	for _, v := range start.cm.typeParams {
		start.args[v] = boundArg(start, v, "")
	}
	return start
}

// boundArg is cr's type variable v, with dims, by identity, its erasure the
// bound as written in the header that declares v (boundScope); unproved when
// that scope is not known.
func boundArg(cr classRef, v, dims string) typeArg {
	scope, known := cr.cm.boundScope[v]
	return typeArg{text: cr.cm.boundText(v) + dims, rel: cr.rel, scope: scope, unproved: !known,
		varKey: classKey(cr) + "#" + v + dims}
}

// boundText is the erasure of this type's own variable v for comparison: an
// implicit bound is java.lang.Object, written in full so no package can rebind
// it; a written one is its text, read where its header is (boundScope). The
// overload key keeps typeVars' text.
func (cm *classMembers) boundText(v string) string {
	if cm.implicitBound[v] {
		return "java.lang.Object"
	}
	return cm.typeVars[v]
}

// implicitBounds lists the type variables a type_parameters node declares
// with no bound.
func implicitBounds(node *sitter.Node, content []byte) map[string]bool {
	out := make(map[string]bool)
	if node == nil {
		return out
	}
	for i := 0; i < int(node.NamedChildCount()); i++ {
		tp := node.NamedChild(i)
		if tp.Type() != "type_parameter" {
			continue
		}
		name, bounded := "", false
		for j := 0; j < int(tp.NamedChildCount()); j++ {
			switch c := tp.NamedChild(j); c.Type() {
			case "type_identifier":
				name = string(content[c.StartByte():c.EndByte()])
			case "type_bound":
				bounded = true
			}
		}
		if name != "" && !bounded {
			out[name] = true
		}
	}
	return out
}

// superBindings binds the type variables of child's i-th supertype parent to
// the arguments child wrote for it. An argument that is one of child's own
// variables takes child's binding, so a chain `Leaf extends Mid<User>`,
// `Mid<U> extends Base<U>` binds Base's variable to User. Returns nil, so
// every parent variable erases, when child or the supertype is raw or the
// argument count does not match.
func superBindings(child classRef, i int, parent *classMembers) map[string]typeArg {
	if i >= len(child.cm.superArgs) {
		return nil
	}
	args := child.cm.superArgs[i]
	if len(args) == 0 || len(args) != len(parent.typeParams) ||
		(len(child.cm.typeParams) > 0 && child.args == nil) {
		return nil
	}
	header := outerScope(child.cm.scope())
	out := make(map[string]typeArg, len(args))
	for j, a := range args {
		base := strings.TrimRight(a.text, "[]")
		dims := a.text[len(base):]
		arg := a
		arg.rel, arg.scope = child.rel, header
		if b, own := child.args[base]; own && a.args == "" {
			arg = b
			arg.text += dims
			if arg.varKey != "" {
				arg.varKey += dims
			}
		} else if _, enclosing := child.cm.typeVars[base]; enclosing && a.args == "" {
			arg = boundArg(child, base, dims)
		}
		out[parent.typeParams[j]] = arg
	}
	return out
}

// callScope is the per-method context call resolution runs against.
type callScope struct {
	relPath    string
	scope      string // dotted scope of the enclosing type
	self       classRef
	vars       map[string]typedField // receiver name -> declared type + declaring file
	conflicted map[string]bool       // names declared with more than one type (inert)
	// shadows names the method's own type variables and the local types its
	// body declares: a dotted type in the body qualified by one binds nothing.
	shadows map[string]bool
}

// collectFileMembers indexes every type declaration in a file by its dotted
// scope chain. There is no index by simple name: a nested type's name means it
// only inside its scope, so a name is looked up through resolveClass.
func (p *Parser) collectFileMembers(root *sitter.Node, content []byte) map[string]*classMembers {
	byScope := make(map[string]*classMembers)
	for i := 0; i < int(root.NamedChildCount()); i++ {
		p.collectTypeMembers(root.NamedChild(i), content, nil, nil, byScope)
	}
	return byScope
}

// collectTypeMembers records one type declaration and recurses into the nested
// types that parser.go also extracts: every type declared in its body
// (typeDeclKind, memberBody).
func (p *Parser) collectTypeMembers(node *sitter.Node, content []byte, scope []string, outerVars map[string]string,
	byScope map[string]*classMembers) {
	kind, ok := typeDeclKind(node.Type())
	if !ok {
		return
	}
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	name := string(content[nameNode.StartByte():nameNode.EndByte()])

	cm := &classMembers{
		name:        name,
		kind:        kind,
		methodScope: extendScope(scope, name),
		methods:     make(map[string][]callableSig),
		typeVars:    typeVarBounds(node.ChildByFieldName("type_parameters"), content, outerVars),
		typeParams:  typeParamNames(node.ChildByFieldName("type_parameters"), content),
		memberTypes: memberTypes(node, content),
	}
	cm.supers, cm.superArgs = p.superNames(node, content, cm.typeVars)
	cm.boundScope = boundScopes(node.ChildByFieldName("type_parameters"), content, strings.Join(scope, "."),
		cm.typeVars)
	cm.implicitBound = implicitBounds(node.ChildByFieldName("type_parameters"), content)
	byScope[cm.scope()] = cm

	if body := memberBody(node); body != nil {
		cm.fields = p.collectMemberFieldTypes(body, content)
		for i := 0; i < int(body.NamedChildCount()); i++ {
			child := body.NamedChild(i)
			switch child.Type() {
			case "method_declaration", "annotation_type_element_declaration":
				cm.addMethod(child, content)
			case "constructor_declaration":
				if child.ChildByFieldName("name") != nil {
					sig := callableSignature(child, content, true, cm.typeVars)
					sig.access = fieldAccessOf(child, content)
					cm.ctors = append(cm.ctors, sig)
				}
			case "compact_constructor_declaration":
				sig := callableSignature(node, content, true, cm.typeVars)
				sig.access = fieldAccessOf(child, content)
				cm.ctors = append(cm.ctors, sig)
			default:
				p.collectTypeMembers(child, content, cm.methodScope, cm.typeVars, byScope)
			}
		}
	}
	cm.addImplicit(node, content)
}

// addImplicit records the members Java gives a record or enum without a
// declaration here: a record's accessors and canonical constructor, an enum's
// values and valueOf, and what java.lang.Record or java.lang.Enum declares. A
// call that can bind one gives no edge (selectByArity, methodIDIn), and one
// hides an interface's method it implements, as Java does. A declaration of the
// same signature wins over it.
func (cm *classMembers) addImplicit(node *sitter.Node, content []byte) {
	// What java.lang.Record or java.lang.Enum declares takes java.lang types: its
	// parameter types are written in full, so the record's own file and package
	// cannot rebind them (#834); the key keeps the simple names a declaration of
	// the same signature is matched by.
	method := func(types ...string) callableSig {
		simple := make([]string, len(types))
		for i, t := range types {
			simple[i] = simpleTypeName(t)
		}
		return callableSig{key: "method(" + strings.Join(simple, ",") + ")", types: types,
			params: len(types), access: accessPublic, implicit: true}
	}
	var sigs []callableSig
	var names []string
	add := func(name string, sig callableSig) { names, sigs = append(names, name), append(sigs, sig) }
	switch cm.kind {
	case ast.TypeStruct:
		if params := node.ChildByFieldName("parameters"); params != nil {
			for i := 0; i < int(params.NamedChildCount()); i++ {
				param := params.NamedChild(i)
				if param.Type() == "spread_parameter" {
					if d := param.NamedChild(int(param.NamedChildCount()) - 1); d != nil {
						param = d // the variable_declarator holds the name
					}
				}
				if name := param.ChildByFieldName("name"); name != nil {
					add(string(content[name.StartByte():name.EndByte()]), method())
				}
			}
		}
		canonical := callableSignature(node, content, true, cm.typeVars)
		if !slices.ContainsFunc(cm.ctors, func(c callableSig) bool { return c.key == canonical.key }) {
			canonical.implicit = true
			cm.ctors = append(cm.ctors, canonical)
		}
	case ast.TypeEnum:
		add("values", method())
		add("valueOf", method("java.lang.String"))
		add("valueOf", method("java.lang.Class", "java.lang.String"))
		add("name", method())
		add("ordinal", method())
		add("compareTo", method(cm.name))
		add("getDeclaringClass", method())
		add("describeConstable", method())
	default:
		return
	}
	add("equals", method("java.lang.Object"))
	add("hashCode", method())
	add("toString", method())
	// Appended after the declarations, so methodCandidates keeps a declaration
	// of the same signature and drops the implicit one.
	for i, name := range names {
		cm.methods[name] = append(cm.methods[name], sigs[i])
	}
}

// addMethod records one method_declaration's overload signature under its name,
// mirroring the entity extractMethod creates for it.
func (cm *classMembers) addMethod(decl *sitter.Node, content []byte) {
	mn := decl.ChildByFieldName("name")
	if mn == nil {
		return
	}
	name := string(content[mn.StartByte():mn.EndByte()])
	sig := callableSignature(decl, content, false, cm.typeVars)
	sig.access = fieldAccessOf(decl, content)
	if cm.kind == ast.TypeInterface && sig.access != accessPrivate {
		// An interface's other methods are public, and its static ones are not
		// inherited (JLS 8.4.8): neither kind is a subtype's member.
		sig.access = accessPublic
		if hasModifier(decl, content, "static") {
			sig.access = accessPrivate
			sig.ifaceStatic = true
		}
	}
	cm.methods[name] = append(cm.methods[name], sig)
}

// superNames returns a type's extends and implements targets as written, an
// interface's extends clause included, and each one's type arguments.
func (p *Parser) superNames(node *sitter.Node, content []byte, vars map[string]string) (names []string, args [][]typeArg) {
	var types []*sitter.Node
	if superclass := node.ChildByFieldName("superclass"); superclass != nil && superclass.NamedChildCount() > 0 {
		types = append(types, superclass.NamedChild(0))
	}
	types = append(types, superInterfaceNodes(node)...)
	for _, t := range append(types, interfaceNodes(node)...) {
		if name := p.extractTypeReference(t, content); name != "" {
			names = append(names, name)
			args = append(args, typeArgTexts(t, content, vars))
		}
	}
	return names, args
}

// typeArgTexts returns a supertype's type arguments, each erased as
// sigTypeText erases a parameter type but with type variables kept by name,
// and its own type arguments kept beside (shapeOf). Nil when the type is raw
// or an argument is a wildcard, which Java rejects in a supertype.
func typeArgTexts(t *sitter.Node, content []byte, vars map[string]string) []typeArg {
	if t.Type() == "annotated_type" {
		t = t.NamedChild(int(t.NamedChildCount()) - 1)
	}
	if t == nil || t.Type() != "generic_type" {
		return nil
	}
	var list *sitter.Node
	for i := 0; i < int(t.NamedChildCount()); i++ {
		if c := t.NamedChild(i); c.Type() == "type_arguments" {
			list = c
		}
	}
	if list == nil {
		return nil
	}
	var args []typeArg
	for i := 0; i < int(list.NamedChildCount()); i++ {
		arg := list.NamedChild(i)
		switch arg.Type() {
		case "line_comment", "block_comment":
			continue
		case "wildcard":
			return nil
		}
		sh := shapeOf(arg, content, nil, vars, nil)
		args = append(args, typeArg{text: sigTypeText(arg, content, nil), args: sh.args, argVars: sh.argVars,
			qualified: sh.qualified})
	}
	return args
}

// boundScopes maps each of this type's own variables whose bound can be read
// where it was written to header, its declaring header's scope: no bound
// (Object), or a direct concrete one. vars holds the variables in scope there,
// this type's own included. A bound that is a variable, earlier,
// later or enclosing, or that carries an annotation, is left out: its scope
// is not chased (#824, the judge's ruling on round 3), so it proves nothing.
// An enclosing type's variables are not inherited here for the same reason.
func boundScopes(node *sitter.Node, content []byte, header string, vars map[string]string) map[string]string {
	out := make(map[string]string)
	if node == nil {
		return out
	}
	for i := 0; i < int(node.NamedChildCount()); i++ {
		tp := node.NamedChild(i)
		if tp.Type() != "type_parameter" {
			continue
		}
		name, known := "", true
		for j := 0; j < int(tp.NamedChildCount()); j++ {
			switch c := tp.NamedChild(j); c.Type() {
			case "type_identifier":
				name = string(content[c.StartByte():c.EndByte()])
			case "type_bound":
				b := c.NamedChild(0)
				if b == nil {
					known = false
					break
				}
				_, isVar := vars[nodeText(b, content)]
				known = !(b.Type() == "type_identifier" && isVar) &&
					!hasType(b, "annotation") && !hasType(b, "marker_annotation")
			case "annotation", "marker_annotation":
			}
		}
		if name != "" && known {
			out[name] = header
		}
	}
	return out
}

// typeParamNames lists the type variables a type_parameters node declares.
func typeParamNames(node *sitter.Node, content []byte) []string {
	if node == nil {
		return nil
	}
	var names []string
	for i := 0; i < int(node.NamedChildCount()); i++ {
		tp := node.NamedChild(i)
		if tp.Type() != "type_parameter" {
			continue
		}
		for j := 0; j < int(tp.NamedChildCount()); j++ {
			if c := tp.NamedChild(j); c.Type() == "type_identifier" {
				names = append(names, string(content[c.StartByte():c.EndByte()]))
				break
			}
		}
	}
	return names
}

// fileMembers returns another file's type index.
//
// The cache is VALIDATED BY CONTENT, not scoped to one ParseFile: every lookup
// re-reads the file and compares its hash, and only a hash match reuses the
// parsed member set. That keeps the watch guarantee exact — an edited file
// always yields its new members, since edited content cannot hash equal — while
// letting the expensive part (the tree-sitter parse) be shared across the whole
// run. Re-parsing per ParseFile instead cost 7x wall-clock on a 1,932-file tree,
// because each file re-parsed every file it references.
func (p *Parser) fileMembers(relPath string) map[string]*classMembers {
	if relPath == p.selfRel && p.selfByScope != nil {
		return p.selfByScope
	}
	content, err := ast.ReadInRoot(p.repoRoot, filepath.Join(p.repoRoot, relPath))
	if err != nil {
		return nil
	}
	hash := ast.ComputeHash(content)
	if cached, ok := p.memberCache[relPath]; ok && cached.hash == hash {
		return cached.members
	}
	members := make(map[string]*classMembers)
	imports := make(map[string]string)
	var pkg string
	mp := sitter.NewParser()
	mp.SetLanguage(java.GetLanguage())
	if tree, terr := mp.ParseCtx(context.Background(), nil, content); terr == nil {
		members = p.collectFileMembers(tree.RootNode(), content)
		imports = extractImportMap(tree.RootNode(), content)
		pkg = p.extractPackageName(tree.RootNode(), content)
		tree.Close()
	}
	if p.memberCache == nil {
		p.memberCache = make(map[string]cachedMembers)
	}
	p.memberCache[relPath] = cachedMembers{hash: hash, members: members, imports: imports, pkg: pkg}
	return members
}

// importsFor returns the import bindings of the file a name was written in. For
// the file being parsed that is the live per-ParseFile map; for any other file it
// is the one cached beside its members.
func (p *Parser) importsFor(relPath string) map[string]string {
	if relPath == p.selfRel {
		return p.importMap
	}
	if cached, ok := p.memberCache[relPath]; ok {
		return cached.imports
	}
	p.fileMembers(relPath) // populates the cache
	return p.memberCache[relPath].imports
}

// packageFor returns the package declared by the file a name was written in,
// read the same way importsFor reads that file's imports.
func (p *Parser) packageFor(relPath string) string {
	if relPath == p.selfRel {
		return p.pkg
	}
	if _, ok := p.memberCache[relPath]; !ok {
		p.fileMembers(relPath) // populates the cache
	}
	return p.memberCache[relPath].pkg
}

// cachedMembers pairs a file's parsed type index with the content hash it was
// built from, so a stale entry is detected rather than served. It also carries
// that file's OWN import map: an ancestor walk resolves names as they were
// written in the ancestor's file, where a simple name may bind to a different
// fully-qualified type than it does in the file being parsed.
type cachedMembers struct {
	hash    string
	members map[string]*classMembers
	imports map[string]string
	pkg     string
}

// resolveClass resolves a type name, as written in fromRelPath inside the type
// at scope ("" at file level), to the class it denotes. Returns the class and
// its file, or an `external:` payload when the name binds to an import that
// leaves the source tree, or nothing at all.
func (p *Parser) resolveClass(typeName, fromRelPath, scope string) (cm *classMembers, rel, external string) {
	b := p.bindingOf(typeName, fromRelPath, scope)
	return b.cm, b.rel, b.external
}

// bindingOf is resolveClass's binding with its proof, which signature
// comparison reads (paramType).
func (p *Parser) bindingOf(typeName, fromRelPath, scope string) typeBinding {
	// A busy method resolves the same type at every call site through it. The
	// memo is keyed by the referrer too, file and scope, because an ancestor walk
	// resolves names as written in ANOTHER file and one name means different
	// types in different scopes. It lives only for this ParseFile.
	key := typeName + "\x00" + fromRelPath + "\x00" + scope
	if hit, ok := p.classMemo[key]; ok {
		return hit
	}
	if p.classMemo == nil {
		p.classMemo = make(map[string]typeBinding)
	}
	// A binding that needs itself (a cycle javac rejects) is withheld.
	p.classMemo[key] = typeBinding{withheld: true}
	b := p.bindWritten(typeName, fromRelPath, scope, nil)
	p.classMemo[key] = b
	return b
}

// typeBinding is what a type name binds to where it is written, carried with
// its proof from the point of lookup (the judge's ruling on #832's third
// review): withheld means the occurrence rule or the strict member walk could
// not prove it, and nothing later (a marker, the spelling, the package, the
// imports or java.lang) may reverse that.
type typeBinding struct {
	cm       *classMembers
	rel      string
	external string // the marker a link records when no class binds
	proved   string // the type outside the tree it certainly is, else ""
	withheld bool
	// crossRoot marks a bare name bound to a same-package file in another
	// source root of the module (#808), which each enclosing scope must
	// confirm no nearer binding hides (bareClass).
	crossRoot bool
}

// bindWritten is the one binding of a type name as written in relPath inside
// the type at scope, with a method's shadows visible (nil elsewhere).
func (p *Parser) bindWritten(typeName, relPath, scope string, shadows map[string]bool) typeBinding {
	typeName = strings.TrimSpace(typeName)
	// `var` carries no declared type.
	if typeName == "" || typeName == "var" {
		return typeBinding{}
	}
	// An imported nested type binds before builtin classification: a single-type
	// import of lib.Response.Error hides java.lang.Error (JLS 6.4.1). Its outer
	// is in the tree, so no binding means withheld.
	if p.importsMemberType(typeName, relPath) {
		cm, rel, _, _, _ := p.dottedOuter(typeName, relPath, scope, shadows)
		return typeBinding{cm: cm, rel: rel, withheld: cm == nil}
	}
	// So does any single-type import of a type named like a java.lang one
	// (import api.Error, or import java.lang.Boolean), by the same occurrence
	// rule: a nearer declaration binds first, an in-tree type is proved, one
	// outside the tree is proved by its canonical name, and doubt withholds.
	// Whether a parent renders as builtin: is parentIDs' question, not this one
	// (the judge's ruling on #833's third review).
	if _, imported := p.importsFor(relPath)[typeName]; imported && isBuiltinType(typeName) {
		cm, rel, fqn, _, _ := p.dottedOuter(typeName, relPath, scope, shadows)
		b := typeBinding{cm: cm, rel: rel, external: fqn, proved: fqn, withheld: cm == nil && fqn == ""}
		if _, static := p.importsFor(relPath)[staticImportKey+typeName]; static {
			b.proved = "" // as bareClass: a static import proves nothing (java-cross-repository-calls D3)
		}
		return b
	}
	// A primitive binds to no type.
	if isBuiltinType(typeName) && typeName == strings.ToLower(typeName) {
		return typeBinding{}
	}
	// A simple name spelled like a java.lang type binds as any other simple name
	// does, so a member type in scope, a top-level type of its file or a type of
	// its package wins over java.lang (JLS 6.4.1, 7.4.3; #834).
	if isBuiltinType(typeName) {
		if shadows[typeName] {
			return typeBinding{withheld: true}
		}
		return p.builtinClass(typeName, relPath, scope)
	}
	if first, rest, dotted := strings.Cut(typeName, "."); dotted {
		return p.dottedBinding(typeName, first, rest, relPath, scope, shadows)
	}
	b := p.bareClass(typeName, relPath, scope)
	if b.crossRoot && shadows[typeName] {
		return typeBinding{withheld: true}
	}
	if b.proved != "" && shadows[typeName] {
		return typeBinding{external: b.external, withheld: true} // a local type or type variable is nearer
	}
	return b
}

// bareClass binds any other simple name by #813's lookup. A same-package
// file it cannot prove (packageFile's doubt) is withheld, and so is a match in
// another source root (#808) that an enclosing scope cannot confirm: the
// judge's occurrence rule on #835 applies to that new fallback only.
func (p *Parser) bareClass(typeName, fromRelPath, scope string) typeBinding {
	// Member types bind from the innermost enclosing type outward. Every name
	// resolved on the way is written at a shorter scope, so this terminates.
	if scope != "" {
		self := p.fileMembers(fromRelPath)[scope]
		if self != nil {
			owner, _, found := p.memberTypeOwner(typeName, classRef{cm: self, rel: fromRelPath}, false)
			if owner.cm != nil {
				return typeBinding{cm: p.fileMembers(owner.rel)[owner.cm.scope()+"."+typeName], rel: owner.rel}
			}
			if found {
				return typeBinding{} // declared twice at one depth
			}
		}
		b := p.bindingOf(typeName, fromRelPath, outerScope(scope))
		if b.crossRoot && p.nearerMayBind(self, fromRelPath, typeName) {
			return typeBinding{withheld: true}
		}
		// An import leaving the tree proves its name only when no enclosing
		// scope could bind it nearer (java-cross-repository-calls D3): the
		// marker stays as written, the proof goes.
		if b.proved != "" && p.nearerMayBindProof(self, fromRelPath, typeName) {
			return typeBinding{external: b.external, withheld: true}
		}
		return b
	}
	// A top-level type of the REFERRER's own file cannot be shadowed by an import,
	// so that file's declarations bind first. fromRelPath is the file the name was
	// written in, which during an ancestor walk is not the file being parsed.
	if m := p.fileMembers(fromRelPath)[typeName]; m != nil {
		return typeBinding{cm: m, rel: fromRelPath}
	}
	if m := p.ownImportedMember(typeName, fromRelPath); m != nil {
		return typeBinding{cm: m, rel: fromRelPath}
	}
	defRel, ext, ok, doubt := p.resolveJavaTypeIn(typeName, fromRelPath, p.importsFor(fromRelPath))
	if !ok {
		// An import that matched several in-tree source roots is ambiguous, not
		// external: naming it `external:` would misreport an in-repo type as a
		// third-party one. It emits nothing instead.
		if ext != "" && p.fqnIsAmbiguous(ext) {
			return typeBinding{}
		}
		b := typeBinding{external: ext, proved: ext, withheld: doubt}
		if _, static := p.importsFor(fromRelPath)[staticImportKey+typeName]; static {
			b.proved = "" // a static import keeps its marker and proves nothing
		}
		return b
	}
	if m := p.fileMembers(defRel)[typeName]; m != nil {
		_, imported := p.importsFor(fromRelPath)[typeName]
		return typeBinding{cm: m, rel: defRel,
			crossRoot: !imported && filepath.Dir(defRel) != filepath.Dir(fromRelPath)}
	}
	return typeBinding{}
}

// builtinClass binds a simple name spelled like a java.lang type (#834), the
// judge's rule on #836: at each scope a proved nearer binding wins first; a
// type variable of that name, or an unread ancestor that could supply it
// (an unresolved bare ancestor stays unread, whatever its spelling), withholds
// it and any farther match, same directory included. At file level a type of
// the file, an import's member or the package (packageFile, #835) binds. A
// miss proves nothing, java.lang included: no binding, not withheld, so only
// an equivalent lookup context compares it equal (paramType, provenName).
func (p *Parser) builtinClass(typeName, relPath, scope string) typeBinding {
	if scope != "" {
		self := p.fileMembers(relPath)[scope]
		if self == nil {
			return typeBinding{withheld: true}
		}
		if _, isVar := self.typeVars[typeName]; isVar {
			return typeBinding{withheld: true}
		}
		owner, _, found := p.memberTypeOwner(typeName, classRef{cm: self, rel: relPath}, true)
		switch {
		case owner.cm != nil:
			return typeBinding{cm: p.fileMembers(owner.rel)[owner.cm.scope()+"."+typeName], rel: owner.rel}
		case found:
			return typeBinding{withheld: true} // twice at one depth, or unread first
		}
		return p.bindingOf(typeName, relPath, outerScope(scope))
	}
	if m := p.fileMembers(relPath)[typeName]; m != nil {
		return typeBinding{cm: m, rel: relPath}
	}
	if m := p.ownImportedMember(typeName, relPath); m != nil {
		return typeBinding{cm: m, rel: relPath}
	}
	defRel, found, doubt := p.packageFile(typeName, relPath)
	switch {
	case doubt:
		return typeBinding{withheld: true}
	case found:
		if m := p.fileMembers(defRel)[typeName]; m != nil {
			return typeBinding{cm: m, rel: defRel}
		}
		return typeBinding{withheld: true}
	}
	return typeBinding{}
}

// readsAsJavaLang reports an unresolved super, written in cr's header, that
// counts as a read java.lang ancestor while a member type called name is
// looked up. For a builtin spelling of name only a proved java.lang type does
// (an explicit import or a qualified name; #834, the judge's ruling on #836):
// an unresolved bare ancestor stays unread whatever its spelling. Other names
// keep isJavaLangType.
func (p *Parser) readsAsJavaLang(super string, cr classRef, name string) bool {
	if !isBuiltinType(name) {
		return p.isJavaLangType(super, cr)
	}
	simple := simpleTypeName(super)
	return isBuiltinType(simple) && p.bindingOf(super, cr.rel, outerScope(cr.cm.scope())).proved == "java.lang."+simple
}

// nearerMayBind reports an enclosing type (self, in relPath) at which a name
// could bind nearer than the file level without the walk proving it: a type
// variable of that name, or an ancestor outside the index that could declare
// a member type of it (unreadAncestor). A scope the index does not hold
// proves nothing either.
func (p *Parser) nearerMayBind(self *classMembers, relPath, name string) bool {
	if self == nil {
		return true
	}
	if _, isVar := self.typeVars[name]; isVar {
		return true
	}
	return p.unreadAncestor(classRef{cm: self, rel: relPath}, name)
}

// nearerMayBindProof is nearerMayBind for a name proved outside the tree:
// an unresolved bare ancestor is unread whatever its spelling, since a
// bounded miss cannot prove it java.lang (#830, #836; review round 1 on #837).
// Only an ancestor proved to be java.lang.X, or a listed JDK type without that
// member, is read.
func (p *Parser) nearerMayBindProof(self *classMembers, relPath, name string) bool {
	if self == nil {
		return true
	}
	if _, isVar := self.typeVars[name]; isVar {
		return true
	}
	visited := map[string]bool{classKey(classRef{cm: self, rel: relPath}): true}
	level := []classRef{{cm: self, rel: relPath}}
	for depth := 0; depth < ancestorDepthCap && len(level) > 0; depth++ {
		for _, cr := range level {
			for _, super := range cr.cm.supers {
				b := p.bindingOf(super, cr.rel, outerScope(cr.cm.scope()))
				if b.cm != nil {
					continue
				}
				if b.withheld || b.proved == "" {
					return true
				}
				if rest, ok := strings.CutPrefix(b.proved, "java.lang."); ok && !strings.Contains(rest, ".") {
					continue // a java.lang type declares no member type a call reaches
				}
				if members, listed := jdkMemberTypes[b.proved]; !listed || slices.Contains(members, name) {
					return true
				}
			}
		}
		level, _ = p.nextAncestors(level, visited, name)
	}
	return len(level) > 0
}

// resolveWritten resolves a type name as written in relPath inside the type at
// scope, inside a method body or signature whose visible type variables and
// local types are shadows (nil elsewhere).
func (p *Parser) resolveWritten(typeName, relPath, scope string, shadows map[string]bool) (cm *classMembers, rel, external string) {
	b := p.writtenBinding(typeName, relPath, scope, shadows)
	return b.cm, b.rel, b.external
}

// writtenBinding is resolveWritten's binding with its proof.
func (p *Parser) writtenBinding(typeName, relPath, scope string, shadows map[string]bool) typeBinding {
	if len(shadows) == 0 {
		return p.bindingOf(typeName, relPath, scope)
	}
	return p.bindWritten(typeName, relPath, scope, shadows)
}

// importsMemberType reports a simple name that relPath's single-type import
// binds to a member type of an in-tree type in another file (#826): the import
// names no file of its own, and a prefix of it does. Such a name binds through
// dottedOuter, which proves it at the occurrence as it proves the first segment
// of a dotted name. A doubt there gives no edge and no marker, since the
// import names an in-tree type.
func (p *Parser) importsMemberType(name, relPath string) bool {
	fqn, imported := p.importsFor(relPath)[name]
	if !imported || !strings.Contains(fqn, ".") {
		return false
	}
	if _, ok := p.fqnToRelPath(fqn, relPath); ok || p.ownImportedMember(name, relPath) != nil {
		return false
	}
	_, _, inTree := p.importedType(fqn, relPath, 1)
	return inTree
}

// importedType resolves the name an import gives to an in-tree type: the file
// of the full name, else the longest prefix naming an in-tree file's top-level
// type, whose member types the rest names, walked strictly (memberTypePath). A
// single-type import names a nested type by its canonical name (JLS 7.5.1), a
// static import by its type's name (7.5.3), and javac rejects a package that
// clashes with a type, so at most one prefix names a file. inTree reports that
// one did, matched or not; an ambiguous prefix (under several source roots)
// counts as in-tree, giving no type. minSegs is the fewest segments a prefix may
// have: 2 when the first segment is known to be a package, never a type.
func (p *Parser) importedType(fqn, relPath string, minSegs int) (cm *classMembers, rel string, inTree bool) {
	if defRel, ok := p.fqnToRelPath(fqn, relPath); ok {
		return p.fileMembers(defRel)[simpleTypeName(fqn)], defRel, true
	}
	if p.fqnIsAmbiguous(fqn) {
		return nil, "", true // in the tree more than once: doubt, never external
	}
	segs := strings.Split(fqn, ".")
	for i := len(segs) - 1; i >= minSegs; i-- {
		prefix := strings.Join(segs[:i], ".")
		defRel, ok := p.fqnToRelPath(prefix, relPath)
		if !ok {
			if p.fqnIsAmbiguous(prefix) {
				return nil, "", true
			}
			continue
		}
		top := p.fileMembers(defRel)[segs[i-1]]
		if top == nil {
			return nil, "", true
		}
		cm, rel, _ = p.memberTypePath(classRef{cm: top, rel: defRel}, strings.Join(segs[i:], "."))
		return cm, rel, true
	}
	return nil, "", false
}

// dottedBinding binds a dotted type name. A full name keeps its exact lookup:
// the file must exist, under a source root, declaring the type, so it is tried
// first. Otherwise Q.Id names a member of Q when a type named Q is in scope
// (JLS 6.5.2): Q binds through dottedOuter, and each later segment is a member
// type of the one before, by the strict walk. An in-tree Q whose member is
// unproved gives neither edge nor marker. Doubt about Q is never retried as a
// package: doubt about a nearer binding gives only the marker as written, and
// doubt about a Q the tree declares gives no marker (dottedOuter's inTree).
// Each is withheld. A Q bound to an
// import leaving the tree proves its full name; a full name outside the tree
// (lower-case first segment, nothing in scope by that name) proves itself.
func (p *Parser) dottedBinding(typeName, first, rest, relPath, scope string, shadows map[string]bool) typeBinding {
	if probe, ok := p.fqnToRelPath(typeName, relPath); ok {
		if m := p.fileMembers(probe)[simpleTypeName(typeName)]; m != nil {
			return typeBinding{cm: m, rel: probe}
		}
	}
	ocm, orel, ofqn, doubt, inTree := p.dottedOuter(first, relPath, scope, shadows)
	if ocm != nil {
		cm, rel, _ := p.memberTypePath(classRef{cm: ocm, rel: orel}, rest)
		return typeBinding{cm: cm, rel: rel, withheld: cm == nil}
	}
	// A doubt about a name the tree declares carries no marker: it would
	// call an in-repo type external. Doubt about a nearer binding keeps the
	// marker as written.
	b := typeBinding{withheld: doubt}
	if !inTree {
		b.external = typeName
	}
	_, static := p.importsFor(relPath)[staticImportKey+first]
	switch {
	case ofqn != "" && static:
		// The marker stays as written; a static import proves nothing (D3).
	case ofqn != "":
		b.proved = ofqn + "." + rest
	case !doubt && first == strings.ToLower(first):
		// No type of that name is in scope, so the first segment is a package
		// (JLS 6.5.5.2) and the name is full. Through a nested type (#828) it is
		// the in-tree type its longest package-qualified prefix declares, with the
		// rest walked strictly; a prefix that matches but does not prove the member
		// is withheld. A full name no in-tree file declares proves itself.
		if cm, rel, inTree := p.importedType(typeName, relPath, 2); inTree {
			return typeBinding{cm: cm, rel: rel, withheld: cm == nil}
		}
		b.proved = typeName
	}
	return b
}

// dottedOuter is the one binding of a dotted type name's first segment, as
// written in relPath inside the type at scope with shadows visible, nearest
// scope first (the judge's rule and review round 1 on #831). A shadowing name
// (a method's type variable or a local type) binds nothing. Then, at each
// enclosing type outward: a member type it declares itself binds; its type
// variable of that name, an unread ancestor that could declare one, or one
// inherited twice at one distance binds nothing; one inherited once binds.
// Past the outermost type: a top-level type of the file, a single-type import
// or the eponymous file of the package. doubt reports a binding it could not
// prove; fqn names a single-type import leaving the tree; neither, with no
// class, means no type of that name is in scope. inTree reports a doubt about
// a name the tree declares (inherited twice or on an unproved path, an
// ambiguous in-tree import, a same-package file it cannot prove): no marker
// may name it as external (review round 1 on #835). A doubt about a nearer
// binding (a shadow, a type variable, an ancestor outside the index) is not
// inTree.
func (p *Parser) dottedOuter(first, relPath, scope string, shadows map[string]bool) (cm *classMembers, rel, fqn string, doubt, inTree bool) {
	if shadows[first] {
		return nil, "", "", true, false
	}
	for s := scope; s != ""; s = outerScope(s) {
		self := p.fileMembers(relPath)[s]
		if self == nil {
			return nil, "", "", true, false
		}
		if _, own := self.memberTypes[first]; own {
			return p.fileMembers(relPath)[s+"."+first], relPath, "", false, false
		}
		if _, isVar := self.typeVars[first]; isVar {
			return nil, "", "", true, false
		}
		if unread, inTree := p.unreadAncestorIn(classRef{cm: self, rel: relPath}, first); unread {
			if !inTree {
				// The file-level binding may itself be an in-tree doubt, which
				// wins over the marker as well.
				_, _, _, _, inTree = p.dottedOuter(first, relPath, "", nil)
			}
			return nil, "", "", true, inTree
		}
		owner, _, found := p.memberTypeOwner(first, classRef{cm: self, rel: relPath}, false)
		if owner.cm != nil {
			return p.fileMembers(owner.rel)[owner.cm.scope()+"."+first], owner.rel, "", false, false
		}
		if found {
			return nil, "", "", true, true
		}
	}
	if cm = p.fileMembers(relPath)[first]; cm != nil {
		return cm, relPath, "", false, false
	}
	if imp, imported := p.importsFor(relPath)[first]; imported {
		cm, rel, inTree := p.importedType(imp, relPath, 1)
		switch {
		case cm != nil:
			return cm, rel, "", false, false
		case inTree || p.fqnIsAmbiguous(imp):
			return nil, "", "", true, true
		}
		return nil, "", imp, false, false
	}
	defRel, _, ok, doubt := p.resolveJavaTypeIn(first, relPath, nil)
	if !ok {
		return nil, "", "", doubt, doubt
	}
	cm = p.fileMembers(defRel)[first]
	return cm, defRel, "", cm == nil, cm == nil
}

// memberTypePath binds each segment of path ("B" or "B.C") as a member type of
// the one before, declared or inherited, from outer. A segment the strict
// lookup cannot prove (declared twice at one distance, an unread ancestor
// before a match, or none at all) gives nothing.
func (p *Parser) memberTypePath(outer classRef, path string) (cm *classMembers, rel, external string) {
	for _, name := range strings.Split(path, ".") {
		owner, _, _ := p.memberTypeOwner(name, outer, true)
		if owner.cm == nil {
			return nil, "", ""
		}
		outer = classRef{cm: p.fileMembers(owner.rel)[owner.cm.scope()+"."+name], rel: owner.rel}
		if outer.cm == nil {
			return nil, "", ""
		}
	}
	return outer.cm, outer.rel, ""
}

// ownImportedMember returns the nested type of relPath's own file that the file
// imports by this simple name, which makes it visible file-wide.
func (p *Parser) ownImportedMember(typeName, relPath string) *classMembers {
	fqn := p.importsFor(relPath)[typeName]
	if pkg := p.packageFor(relPath); pkg != "" {
		var inPackage bool
		if fqn, inPackage = strings.CutPrefix(fqn, pkg+"."); !inPackage {
			return nil
		}
	}
	return p.fileMembers(relPath)[fqn]
}

// simpleTypeName strips a qualified name down to its last segment.
func simpleTypeName(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	return name
}

// overloadCandidate is one declaration a call may bind to. ambiguous marks a
// signature two same-depth ancestors both declare: it still occupies its arity,
// so a call it would accept emits no edge rather than picking one of them.
type overloadCandidate struct {
	decl      classRef
	sig       callableSig
	ambiguous bool
}

// methodCandidates collects, for each signature, the one in-repo declaration of
// method that start has as a member (JLS 8.4.8): its own, else the nearest
// superclass's that it inherits, else an interface's that no more specific
// interface overrides. Only declarations start has as members take part, so a
// superclass's private or out-of-package method hides nothing. One comparison
// (compareSigs) decides every override: a declaration hides another only when
// each parameter type is the same; a distinct or unknown one keeps both, so a
// call of that arity gives no link (selectByArity). A class declaration hides a
// same one farther up its superclass chain and in any interface; a more
// specific interface's hides a same one in an interface it extends. Two
// unrelated interface declarations of one signature, at any distance, make it
// ambiguous. Ancestors whose names do not resolve in-tree contribute nothing
// and do not stop the walk (Q1, option B): a unique in-repo match still links.
//
// A record's or enum's implicit members (addImplicit) take part as its own.
func (p *Parser) methodCandidates(start classRef, method string) []overloadCandidate {
	start = withOwnArgs(start)
	chain := p.superclassChain(start)
	var classDecls []overloadCandidate // nearest first
	for i, cr := range chain {
		for _, sig := range cr.cm.methods[method] {
			if i == 0 || p.inherited(sig.access, cr, chain[:i]) {
				classDecls = append(classDecls, overloadCandidate{decl: cr, sig: sig})
			}
		}
	}
	ifaces, above := p.interfaceAncestors(chain)
	var ifaceDecls []overloadCandidate
	for _, cr := range ifaces {
		if classKey(cr) == classKey(start) {
			continue // an interface receiver's own methods are in already
		}
		for _, sig := range cr.cm.methods[method] {
			if sig.access != accessPrivate {
				ifaceDecls = append(ifaceDecls, overloadCandidate{decl: cr, sig: sig})
			}
		}
	}
	same := func(a, b overloadCandidate) bool { return p.compareSigs(a, b) == typesSame }
	var cands []overloadCandidate
	for i, c := range classDecls {
		if !slices.ContainsFunc(classDecls[:i], func(n overloadCandidate) bool { return same(n, c) }) {
			cands = append(cands, c)
		}
	}
	fromIfaces := len(cands)
	for _, c := range ifaceDecls {
		ck := classKey(c.decl)
		overridden := slices.ContainsFunc(classDecls, func(n overloadCandidate) bool { return same(n, c) }) ||
			slices.ContainsFunc(ifaceDecls, func(o overloadCandidate) bool {
				ok := classKey(o.decl)
				// On a cycle, which the compiler rejects but a half-edited file under
				// watch can hold, each extends the other and neither overrides.
				return ok != ck && above[ok][ck] && !above[ck][ok] && same(o, c)
			})
		if overridden {
			continue
		}
		if j := slices.IndexFunc(cands[fromIfaces:], func(o overloadCandidate) bool { return same(o, c) }); j >= 0 {
			cands[fromIfaces+j].ambiguous = true
			continue
		}
		cands = append(cands, overloadCandidate{decl: c.decl, sig: c.sig, ambiguous: above[ck][ck]})
	}
	return cands
}

// typeMatch is what two parameter types, each as written in its declaring
// scope, are known to be.
type typeMatch int

const (
	typesUnknown typeMatch = iota
	typesSame
	typesDistinct
)

// compareSigs compares two declarations' signatures, a the nearer. Another
// kind or arity, or any distinct parameter pair, is distinct; all pairs same is
// same; otherwise unknown. Where a supertype's type argument replaces a
// parameter's type variable, overrides decides instead: same or unknown. A
// varargs `T...` is erased to `T[]` as Java erases it, so it matches an array
// override; the winning declaration keeps its own varargs flag for arity
// selection. The entity ID keeps its written-name suffix.
func (p *Parser) compareSigs(a, b overloadCandidate) typeMatch {
	ak, _, _ := strings.Cut(a.sig.key, "(")
	bk, _, _ := strings.Cut(b.sig.key, "(")
	if ak != bk || a.sig.params != b.sig.params || len(a.sig.types) != len(b.sig.types) {
		return typesDistinct
	}
	if substitutes(a) || substitutes(b) {
		if p.overrides(a, b) {
			return typesSame
		}
		return typesUnknown
	}
	at, bt := p.paramTypes(a.decl, a.sig), p.paramTypes(b.decl, b.sig)
	result := typesSame
	for i := range at {
		switch at[i].compare(bt[i]) {
		case typesDistinct:
			return typesDistinct
		case typesUnknown:
			result = typesUnknown
		}
	}
	return result
}

// paramType is one erased parameter type as written, with what its declaring
// scope tells about the type it denotes.
type paramType struct {
	simple   string // last segment of the written name
	dims     string // array brackets
	spelling string // the written name, without brackets
	binding  string // the type it certainly denotes, or "" when not known
	pkg      string // the declaring file's package
	onDemand string // the declaring file's wildcard imports, sorted
	withheld bool   // a binding the occurrence rule or the strict member walk withheld
	root     string // the declaring file's source root
}

// compare decides whether a and b denote one type. Different array ranks or
// simple names, or two known different bindings, are distinct. Two known equal
// bindings are the same; so is a known type T beside an unknown name the other
// file can only bind to T: one its package, java.lang or a wildcard import
// names. Two unknown names are the same only when spelled alike in one package
// under the same wildcard imports, where Java binds them alike. Otherwise
// unknown: a missing index entry proves no binding, and matching wildcard
// imports in two packages may still bind two package types.
//
// shortcut: a member type an out-of-tree supertype contributes can shadow an
// unknown name and is not read, until a corpus shows such a namesake.
func (a paramType) compare(b paramType) typeMatch {
	switch {
	case a.dims != b.dims || a.simple != b.simple:
		return typesDistinct
	case a.withheld || b.withheld:
		return typesUnknown // no spelling, package or java.lang reading proves it
	case a.binding != "" && b.binding != "":
		if a.binding == b.binding {
			return typesSame
		}
		return typesDistinct
	case a.binding != "":
		return b.couldOnlyBe(a.binding)
	case b.binding != "":
		return a.couldOnlyBe(b.binding)
	case a.spelling == b.spelling && a.pkg == b.pkg && a.onDemand == b.onDemand:
		// Two misses of a builtin spelling bind alike only in one source root,
		// on one class path (#834, review round 1 on #836).
		if isBuiltinType(a.simple) && a.root != b.root {
			return typesUnknown
		}
		return typesSame
	}
	return typesUnknown
}

// couldOnlyBe reports same when the unknown name a can only denote fqn in its
// own file: fqn's package is a's, java.lang or one a's file imports on demand.
func (a paramType) couldOnlyBe(fqn string) typeMatch {
	if a.spelling != a.simple {
		return typesUnknown // an Outer.Inner that did not resolve
	}
	i := strings.LastIndex(fqn, ".")
	if i < 0 || strings.Contains(fqn, "#") {
		return typesUnknown // an in-tree type's binding is its classKey, no name
	}
	pkg := fqn[:i]
	// An unresolved builtin spelling proves no type (#834, review round 1 on
	// #836): not java.lang, which its miss cannot recover, and not a package
	// it shares or imports on demand, whose class path may differ.
	if isBuiltinType(a.simple) {
		return typesUnknown
	}
	if pkg == a.pkg || pkg == "java.lang" || slices.Contains(strings.Split(a.onDemand, ","), pkg) {
		return typesSame
	}
	return typesUnknown
}

// paramTypes resolves sig's parameter types as written in cr's file and scope.
// Known: a primitive, an in-tree type, a full or explicitly imported name, a
// java.lang built-in, an Outer.Inner whose Outer is one of those. A name on
// demand, or spelled through such a name, is not; compare weighs it by its
// file's package and wildcard imports.
//
// A parameter typed by a type variable compares by its bound where that bound
// was written (#834, review round 1 on #836): an implicit bound is
// java.lang.Object; a class variable's written bound binds in its header
// (boundScope), a method variable's in the method's class; a bound whose scope
// is not known (an enclosing type's variable, a bound that is a variable or
// annotated) is withheld. The overload key is unchanged.
func (p *Parser) paramTypes(cr classRef, sig callableSig) []paramType {
	out := make([]paramType, len(sig.types))
	for i, t := range sig.types {
		var sh paramShape
		if i < len(sig.shapes) {
			sh = sig.shapes[i]
		}
		dims := t[len(strings.TrimRight(t, "[]")):]
		switch {
		case sh.methodVar && sh.bound == boundImplicit:
			out[i] = p.paramType("java.lang.Object"+dims, cr.rel, cr.cm.scope())
		case sh.methodVar && sh.bound == boundUnproved:
			out[i] = paramType{simple: simpleTypeName(strings.TrimRight(t, "[]")), dims: dims, withheld: true}
		case sh.classVar != "":
			scope, known := cr.cm.boundScope[sh.classVar]
			if !known {
				out[i] = paramType{simple: simpleTypeName(strings.TrimRight(t, "[]")), dims: dims, withheld: true}
				break
			}
			out[i] = p.paramType(cr.cm.boundText(sh.classVar)+dims, cr.rel, scope)
		default:
			out[i] = p.paramType(t, cr.rel, cr.cm.scope())
		}
	}
	return out
}

// adaptedParam is one parameter of a declaration as a member of the walk's
// start type (JLS 8.4.2): its erased name with brackets and where that is
// written, plus what erasure drops.
type adaptedParam struct {
	text, rel, scope string
	varKey           string // the class type variable it is, by identity, with brackets
	methodVar        bool
	args             string // its type arguments as written, in rel and scope
	argVars          bool   // they name a type variable
	qualified        bool   // a qualifying type has type arguments
	unproved         bool   // its text proves no type (a bound of unknown scope, a method's variable)
}

// substitutes reports whether a parameter of c is typed by a type variable
// its supertype path binds (#824).
func substitutes(c overloadCandidate) bool {
	for _, sh := range c.sig.shapes {
		if _, ok := c.decl.args[sh.classVar]; ok && sh.classVar != "" {
			return true
		}
	}
	return false
}

// adapted gives c's parameters with its class's bound type variables replaced
// by their arguments, each kept where it was written. An unbound one keeps its
// identity.
func adapted(c overloadCandidate) []adaptedParam {
	cr := c.decl
	out := make([]adaptedParam, len(c.sig.types))
	for i, t := range c.sig.types {
		var sh paramShape
		if i < len(c.sig.shapes) {
			sh = c.sig.shapes[i]
		}
		dims := t[len(strings.TrimRight(t, "[]")):]
		// A method's own variable erases to a bound written in the method's
		// header, which may name a class variable: it proves no type.
		ap := adaptedParam{text: t, rel: cr.rel, scope: cr.cm.scope(), methodVar: sh.methodVar,
			args: sh.args, argVars: sh.argVars, qualified: sh.qualified, unproved: sh.methodVar}
		arg, bound := cr.args[sh.classVar]
		if sh.classVar != "" && !bound {
			arg, bound = boundArg(cr, sh.classVar, ""), true // unbound: an enclosing or raw type's
		}
		if sh.classVar != "" && bound {
			ap = adaptedParam{text: arg.text + dims, rel: arg.rel, scope: arg.scope, varKey: arg.varKey,
				args: arg.args, argVars: arg.argVars, qualified: arg.qualified, unproved: arg.unproved}
			if ap.varKey != "" {
				ap.varKey += dims
			}
		}
		out[i] = ap
	}
	return out
}

// overrides decides, for a signature with a substituted type variable, whether
// child overrides parent (#824, the judge's rule on #830): only when child's
// signature provably matches parent's adapted to child, or is the erasure of
// that signature. Only proof hides the parent; anything uncertain is false,
// so both stay and a call of that arity gets no link (review round 1):
//   - a name proves its type only through provenName;
//   - type arguments prove theirs only as provenArgs reads them, and a
//     qualifying type with arguments (`Container<String>.Entry`) proves nothing;
//   - a child method with its own type parameters proves nothing, wherever
//     they appear, and a method's own type variable never matches.
//
// shortcut: a generic child method's override of a substituted signature, and
// a qualified name in type arguments, are never proved; both give no link,
// until a corpus shows the miss.
func (p *Parser) overrides(child, parent overloadCandidate) bool {
	if child.sig.generic {
		return false
	}
	cp, pp := adapted(child), adapted(parent)
	exact, erasure := true, true
	for i := range cp {
		c, q := cp[i], pp[i]
		if c.qualified || q.qualified {
			return false
		}
		sameErased := p.erasedMatch(c, q) == typesSame
		erasure = erasure && sameErased && c.varKey == "" && !c.methodVar && c.args == ""
		switch {
		case c.methodVar || q.methodVar:
			exact = false
		case c.varKey != "" || q.varKey != "":
			exact = exact && c.varKey == q.varKey
		default:
			ca, caok := p.provenArgs(c)
			qa, qaok := p.provenArgs(q)
			exact = exact && sameErased && caok && qaok && ca == qa
		}
	}
	return exact || erasure
}

// erasedMatch is the one answer, for a substituted signature, to whether two
// parameters' erased types are the same: proved same, proved distinct, or
// unknown when either name, or the scope it was written in, proves nothing.
func (p *Parser) erasedMatch(a, b adaptedParam) typeMatch {
	if a.unproved || b.unproved {
		return typesUnknown
	}
	at, aok := p.provenType(a.text, a.rel, a.scope)
	bt, bok := p.provenType(b.text, b.rel, b.scope)
	switch {
	case !aok || !bok:
		return typesUnknown
	case at == bt:
		return typesSame
	}
	return typesDistinct
}

// provenType is provenName for an erased name with its array brackets.
func (p *Parser) provenType(t, relPath, scope string) (string, bool) {
	base := strings.TrimRight(t, "[]")
	b, ok := p.provenName(base, relPath, scope)
	return b + t[len(base):], ok
}

// provenArgs rewrites a parameter's type arguments with every name replaced
// by the type it provably denotes where it was written. A name is a leaf the
// syntax tree calls a type_identifier; ok is false when one is a type
// variable or not proved, or when any leaf is neither such a name nor a token
// argTokens lists (a qualified name's dot included).
func (p *Parser) provenArgs(ap adaptedParam) (string, bool) {
	if ap.args == "" {
		return "", true
	}
	if ap.argVars || ap.unproved {
		return "", false
	}
	var out []string
	for _, tok := range strings.Fields(ap.args) {
		switch {
		case tok[0] == argName:
			b, ok := p.provenName(tok[1:], ap.rel, ap.scope)
			if !ok {
				return "", false
			}
			out = append(out, b)
		case argTokens[tok]:
			out = append(out, tok)
		default:
			return "", false
		}
	}
	return strings.Join(out, " "), true
}

// argTokens are the tokens a type argument list may hold besides names.
var argTokens = map[string]bool{
	"<": true, ">": true, ">>": true, ">>>": true, ",": true, "?": true, "&": true, "[": true, "]": true,
	"extends": true, "super": true, "boolean": true, "byte": true, "char": true, "short": true,
	"int": true, "long": true, "float": true, "double": true,
}

// provenName returns a key for the type a name denotes as written in
// relPath inside the type at scope, equal for two occurrences only when they
// denote one type, or ok false when that cannot be shown. A primitive is
// itself. A dotted name, and a simple name a single-type import binds, read
// the shared occurrence binding (boundKey). Any other simple name binds, in
// Java's order, to a member type in scope (an unread ancestor that could
// declare it makes it unproved, unreadAncestor), then at file level to a
// top-level type of its file or the eponymous file of its package. A name no
// member type can shadow and no file-level binding resolves is keyed by its
// file and spelling: written
// twice in one file it binds alike, by whatever package supplies it, but
// across files it proves nothing (#824, the judge's ruling on round 3).
func (p *Parser) provenName(name, relPath, scope string) (string, bool) {
	if isBuiltinType(name) && name == strings.ToLower(name) {
		return name, true
	}
	if strings.Contains(name, ".") {
		return p.boundKey(name, relPath, scope)
	}
	for s := scope; s != ""; s = outerScope(s) {
		self := p.fileMembers(relPath)[s]
		if self == nil {
			return "", false
		}
		if p.unreadAncestor(classRef{cm: self, rel: relPath}, name) {
			return "", false
		}
		owner, _, found := p.memberTypeOwner(name, classRef{cm: self, rel: relPath}, false)
		if owner.cm != nil {
			if cm := p.fileMembers(owner.rel)[owner.cm.scope()+"."+name]; cm != nil {
				return classKey(classRef{cm: cm, rel: owner.rel}), true
			}
			return "", false
		}
		if found {
			return "", false
		}
	}
	if cm := p.fileMembers(relPath)[name]; cm != nil {
		return classKey(classRef{cm: cm, rel: relPath}), true
	}
	if _, imported := p.importsFor(relPath)[name]; imported {
		return p.boundKey(name, relPath, scope)
	}
	rel, _, ok, doubt := p.resolveJavaTypeIn(name, relPath, nil)
	if ok {
		if cm := p.fileMembers(rel)[name]; cm != nil {
			return classKey(classRef{cm: cm, rel: rel}), true
		}
		return "", false
	}
	if doubt {
		return "", false
	}
	return "spelled:" + relPath + ":" + name, true
}

// boundKey is provenName's reading of the shared occurrence binding (#828, as
// #832's ruling has paramType read it): an in-tree type is its classKey, so a
// full, imported or short spelling of one nested type proves the same key; a
// type proved outside the tree is its full name; a withheld or unbound name
// proves nothing.
func (p *Parser) boundKey(name, relPath, scope string) (string, bool) {
	b := p.bindingOf(name, relPath, scope)
	switch {
	case b.cm != nil:
		return classKey(classRef{cm: b.cm, rel: b.rel}), true
	case b.withheld:
		return "", false
	case b.proved != "":
		return b.proved, true
	}
	return "", false
}

// unreadAncestor reports whether start has an ancestor outside the index
// that could declare a member type called name. A java.lang type declares
// none a call reaches; a JDK type listed in jdkMemberTypes declares exactly
// the member types listed. Any other unread ancestor could (#824, review round
// 1 on #830).
func (p *Parser) unreadAncestor(start classRef, name string) bool {
	unread, _ := p.unreadAncestorIn(start, name)
	return unread
}

// unreadAncestorIn is unreadAncestor, with inTree reporting that some such
// ancestor, at any depth the walk reads and in any order, is a type the tree
// declares but its binding withholds (no marker), not one outside the index:
// that doubt wins (review rounds 1 and 2 on #835).
func (p *Parser) unreadAncestorIn(start classRef, name string) (unread, inTree bool) {
	visited := map[string]bool{classKey(start): true}
	level := []classRef{start}
	for depth := 0; depth < ancestorDepthCap && len(level) > 0; depth++ {
		for _, cr := range level {
			for _, super := range cr.cm.supers {
				b := p.bindingOf(super, cr.rel, outerScope(cr.cm.scope()))
				if b.cm == nil && !p.readsAsJavaLang(super, cr, name) {
					members, listed := jdkMemberTypes[b.external]
					if !listed || slices.Contains(members, name) {
						unread = true
						if b.withheld && b.external == "" {
							return true, true
						}
					}
				}
			}
		}
		level, _ = p.nextAncestors(level, visited, name)
	}
	return unread, false
}

// jdkMemberTypes lists, for JDK supertypes the index cannot read, every member
// type each declares (JDK 21 API), so a name they cannot shadow is still proved.
//
// shortcut: only the JDK supertypes osh-core's generic overrides inherit are
// listed; any other makes a name unproved (no link) until a corpus needs it.
var jdkMemberTypes = map[string][]string{
	"java.io.Serializable":                 nil,
	"java.util.Collection":                 nil,
	"java.util.List":                       nil,
	"java.util.Map":                        {"Entry"},
	"java.util.Spliterator":                {"OfDouble", "OfInt", "OfLong", "OfPrimitive"},
	"java.util.concurrent.Flow.Subscriber": nil,
	"java.util.function.Predicate":         nil,
	"javax.xml.stream.XMLStreamReader":     nil,
	"javax.xml.stream.XMLStreamWriter":     nil,
}

// paramType resolves one erased type name, with its array brackets, as
// written in the file rel inside the type at scope.
func (p *Parser) paramType(t, relPath, scope string) paramType {
	var onDemand []string
	for k, fqn := range p.importsFor(relPath) {
		if strings.HasSuffix(k, ".*") {
			onDemand = append(onDemand, fqn)
		}
	}
	slices.Sort(onDemand)
	base := strings.TrimRight(t, "[]")
	pt := paramType{simple: simpleTypeName(base), dims: t[len(base):], spelling: base,
		pkg: p.packageFor(relPath), onDemand: strings.Join(onDemand, ","), root: p.sourceRootPrefix(relPath)}
	// The type binds once, where it was written, by the shared occurrence
	// resolver; a withheld binding proves nothing (the judge's ruling on
	// #832's third review).
	b := p.bindingOf(base, relPath, scope)
	switch {
	case b.withheld:
		pt.withheld = true
	case b.cm != nil:
		pt.binding = classKey(classRef{cm: b.cm, rel: b.rel})
	case b.proved != "":
		pt.binding = b.proved
	case isBuiltinType(base) && base == strings.ToLower(base):
		pt.binding = base // a primitive
	}
	return pt
}

// superclassChain is start followed by its in-tree superclasses, nearest first,
// up to the first one that does not resolve.
func (p *Parser) superclassChain(start classRef) []classRef {
	chain := []classRef{start}
	visited := map[string]bool{classKey(start): true}
	for cr := start; cr.cm.kind == ast.TypeClass && len(chain) <= ancestorDepthCap; {
		next, _ := p.nextAncestors([]classRef{cr}, visited, "")
		i := slices.IndexFunc(next, func(n classRef) bool { return n.cm.kind == ast.TypeClass })
		if i < 0 {
			break
		}
		cr = next[i]
		chain = append(chain, cr)
	}
	return chain
}

// inherited reports whether a method of decl with this access is a member of
// below[0], through the classes below it. Private never is. Package-private is
// only while every class on the way is in decl's package.
func (p *Parser) inherited(access fieldAccess, decl classRef, below []classRef) bool {
	switch access {
	case accessPrivate:
		return false
	case accessPackagePrivate:
		pkg := p.packageFor(decl.rel)
		return !slices.ContainsFunc(below, func(cr classRef) bool { return p.packageFor(cr.rel) != pkg })
	}
	return true
}

// interfaceAncestors lists the in-tree interfaces the types of chain extend or
// implement, directly or not, with the interfaces each one extends, by
// classKey. An interface at the head of chain is listed too.
func (p *Parser) interfaceAncestors(chain []classRef) (ifaces []classRef, above map[string]map[string]bool) {
	above = make(map[string]map[string]bool)
	var visit func(cr classRef, depth int) map[string]bool
	visit = func(cr classRef, depth int) map[string]bool {
		key := classKey(cr)
		if seen, ok := above[key]; ok {
			return seen // done, or on a cycle the compiler rejects
		}
		up := make(map[string]bool)
		above[key] = up
		if cr.cm.kind == ast.TypeInterface {
			ifaces = append(ifaces, cr)
		}
		if depth == ancestorDepthCap {
			return up
		}
		next, _ := p.nextAncestors([]classRef{cr}, map[string]bool{key: true}, "")
		for _, n := range next {
			if n.cm.kind != ast.TypeInterface {
				continue
			}
			up[classKey(n)] = true
			for k := range visit(n, depth+1) {
				up[k] = true
			}
		}
		return up
	}
	for _, cr := range chain {
		visit(cr, 0)
	}
	return ifaces, above
}

// nextAncestors resolves one BFS level's supers to the in-tree classes not yet
// visited. An unresolvable super is skipped, and unread reports that one was:
// its members are unknown. A java.lang super with no member types is not.
//
// name is the member type being looked up through the walk, or "": it decides
// which unresolved supers read as java.lang (readsAsJavaLang).
func (p *Parser) nextAncestors(level []classRef, visited map[string]bool, name string) (next []classRef, unread bool) {
	for _, cr := range level {
		for i, super := range cr.cm.supers {
			scm, srel, _ := p.resolveClass(super, cr.rel, outerScope(cr.cm.scope()))
			if scm == nil {
				unread = unread || !p.readsAsJavaLang(super, cr, name)
				continue
			}
			ref := classRef{cm: scm, rel: srel, args: superBindings(cr, i, scm)}
			if visited[classKey(ref)] {
				continue
			}
			visited[classKey(ref)] = true
			next = append(next, ref)
		}
	}
	return next, unread
}

// selectByArity returns the unique candidate whose parameter count accepts
// argc. None, several, or an ambiguous one is a failure: no edge, never a
// guess. The check applies even to a single candidate, so a call that cannot
// bind it (the right overload lives on an external ancestor) emits nothing.
func selectByArity(cands []overloadCandidate, argc int) (overloadCandidate, bool) {
	var match []overloadCandidate
	for _, c := range cands {
		if c.sig.accepts(argc) {
			match = append(match, c)
		}
	}
	if len(match) != 1 || match[0].ambiguous {
		return overloadCandidate{}, false
	}
	return match[0], true
}

func classKey(cr classRef) string {
	return cr.rel + "#" + strings.Join(cr.cm.methodScope, ".")
}

// sameTypeCollisionsLink decides a name declared more than once in one method,
// or declared in the body beside a field, component or enclosing name: when
// true, the name still links if every declaration's type resolves to one known
// type (`final ReentrantLock lock = this.lock;`); when false, any collision
// makes the name inert. The owner chose true on #819 ("#819: keep same-type
// links"); an unknown or differing type always suppresses.
const sameTypeCollisionsLink = true

// receiverTypes builds the declaration-derived type table a method's call sites
// resolve against. The parser does not track block scope, so it decides by
// counting (#819, the judge's ruling on #829):
//   - a method parameter takes precedence over a field, component or enclosing
//     name throughout the method;
//   - each declaration in the body (a local, for or for-each variable,
//     resource, catch parameter, lambda parameter or pattern variable) counts
//     once, typed or not. A name with one body declaration and no other
//     binding takes that declaration's type; with none it gives no target.
//   - a name declared twice in the body, or in the body beside a field,
//     component, enclosing name or parameter, is inert: no call through it
//     links, not even to a type of that name (sameTypeCollisionsLink).
//
// A local or anonymous type's header and body are its own scope.
func (p *Parser) receiverTypes(node *sitter.Node, content []byte, scope string, sigShadows, bodyShadows map[string]bool) (map[string]typedField, map[string]bool) {
	vars := make(map[string]typedField, len(p.classFields))
	conflicted := make(map[string]bool)
	for name, decl := range p.classFields {
		vars[name] = decl
	}
	// Params and locals are written in THIS file, so their type names bind
	// through it; an inherited field's entry keeps its ancestor file instead.
	// A parameter's type sees the method's own type variables; a body
	// declaration's also the local types the body declares (#825, review
	// round 1 on #831). Either shadows a type of its name.
	local := func(typeName string) typedField {
		return typedField{typeName: typeName, declRel: p.selfRel, declScope: scope, shadows: bodyShadows}
	}
	if list := node.ChildByFieldName("parameters"); list != nil {
		p.collectParamTypes(list, content, func(name, typeName string) {
			vars[name] = typedField{typeName: typeName, declRel: p.selfRel, declScope: scope, shadows: sigShadows}
		})
	}
	body := node.ChildByFieldName("body")
	if body == nil {
		return vars, conflicted
	}
	decls := map[string][]string{} // name -> each body declaration's type, "" when unread
	p.collectDeclarations(body, content, func(name, typeName string) {
		decls[name] = append(decls[name], typeName)
	})
	for name, types := range decls {
		prev, bound := vars[name]
		switch {
		case len(types) == 1 && !bound && types[0] != "":
			vars[name] = local(types[0])
		case sameTypeCollisionsLink && p.oneType(types, scope, bodyShadows, prev, bound):
			vars[name] = local(types[0])
		default:
			conflicted[name] = true // an untyped sole binding too: a variable, never a type
		}
	}
	return vars, conflicted
}

// methodShadows returns the names a method or constructor makes visible over
// its enclosing type's: sig holds its own type variables, body those plus the
// name of every local type its body declares, anywhere in it (the parser does
// not track block scope, so a declaration later in another block counts too).
func methodShadows(node *sitter.Node, content []byte) (sig, body map[string]bool) {
	sig = map[string]bool{}
	for _, v := range typeParamNames(node.ChildByFieldName("type_parameters"), content) {
		sig[v] = true
	}
	body = maps.Clone(sig)
	var walk func(n *sitter.Node)
	walk = func(n *sitter.Node) {
		if _, ok := typeDeclKind(n.Type()); ok {
			if name := n.ChildByFieldName("name"); name != nil {
				body[nodeText(name, content)] = true
			}
			return
		}
		if n.Type() == "class_body" {
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			walk(n.NamedChild(i))
		}
	}
	if b := node.ChildByFieldName("body"); b != nil {
		walk(b)
	}
	return sig, body
}

// oneType reports whether every body declaration's type, and the binding's
// beside them when bound, resolve to one type. Types that resolve to nothing
// may match: the name then gives no edge either way.
func (p *Parser) oneType(types []string, scope string, shadows map[string]bool, prev typedField, bound bool) bool {
	b := p.writtenBinding(types[0], p.selfRel, scope, shadows)
	// Every declaration must prove the same type: an in-tree class, or one
	// proved name outside the tree. An unknown or withheld binding, or an
	// equal marker that proves nothing, withholds (java-cross-repository-calls D3).
	proof := func(b typeBinding) string {
		switch {
		case b.withheld:
			return ""
		case b.cm != nil:
			return classKey(classRef{cm: b.cm, rel: b.rel})
		case b.proved != "":
			return "external " + b.proved
		}
		return ""
	}
	want := proof(b)
	if want == "" {
		return false
	}
	same := func(typeName, declRel, declScope string, shadows map[string]bool) bool {
		return typeName != "" && proof(p.writtenBinding(typeName, declRel, declScope, shadows)) == want
	}
	for _, t := range types[1:] {
		if !same(t, p.selfRel, scope, shadows) {
			return false
		}
	}
	return !bound || same(prev.typeName, prev.declRel, prev.declScope, prev.shadows)
}

// collectParamTypes records a parameter list's declared types, arrayType for
// an array.
func (p *Parser) collectParamTypes(params *sitter.Node, content []byte, note func(name, typeName string)) {
	for i := 0; i < int(params.NamedChildCount()); i++ {
		param := params.NamedChild(i)
		if param.Type() != "formal_parameter" && param.Type() != "spread_parameter" {
			continue
		}
		p.paramDeclaration(param, content, note)
	}
}

// paramDeclaration reports one formal or spread parameter.
func (p *Parser) paramDeclaration(param *sitter.Node, content []byte, note func(name, typeName string)) {
	if nameNode := param.ChildByFieldName("name"); nameNode != nil {
		note(nodeText(nameNode, content), p.receiverType(param.ChildByFieldName("type"), param, content))
		return
	}
	// A spread parameter is an array, its name in a variable_declarator.
	for j := 0; j < int(param.NamedChildCount()); j++ {
		if decl := param.NamedChild(j); decl.Type() == "variable_declarator" {
			if nameNode := decl.ChildByFieldName("name"); nameNode != nil {
				note(nodeText(nameNode, content), arrayType)
			}
		}
	}
}

// collectDeclarations reports each variable a body declares, once, with its
// declared type, arrayType for an array, or "" when none is written or read:
// locals, for and for-each variables, resources, catch parameters, lambda
// parameters, and instanceof, type-pattern and record-pattern variables. A
// local type's declaration, header included, and an anonymous class's body
// are their own scope and are not read; an anonymous class's constructor
// arguments are.
func (p *Parser) collectDeclarations(node *sitter.Node, content []byte, note func(name, typeName string)) {
	named := func(n, typeNode, declarator *sitter.Node) {
		if n != nil && n.Type() == "identifier" {
			typeName := ""
			if typeNode != nil {
				typeName = p.receiverType(typeNode, declarator, content)
			}
			note(nodeText(n, content), typeName)
		}
	}
	if _, ok := typeDeclKind(node.Type()); ok {
		return
	}
	switch node.Type() {
	case "class_body":
		return
	case "local_variable_declaration":
		typeNode := node.ChildByFieldName("type")
		for i := 0; i < int(node.NamedChildCount()); i++ {
			if decl := node.NamedChild(i); decl.Type() == "variable_declarator" {
				named(decl.ChildByFieldName("name"), typeNode, decl)
			}
		}
	case "enhanced_for_statement", "resource":
		named(node.ChildByFieldName("name"), node.ChildByFieldName("type"), node)
	case "catch_formal_parameter":
		var typeName string
		for i := 0; i < int(node.NamedChildCount()); i++ {
			if c := node.NamedChild(i); c.Type() == "catch_type" {
				typeName = p.catchType(c, content)
			}
		}
		if n := node.ChildByFieldName("name"); n != nil {
			note(nodeText(n, content), typeName)
		}
	case "lambda_expression":
		switch params := node.ChildByFieldName("parameters"); {
		case params == nil:
		case params.Type() == "identifier":
			note(nodeText(params, content), "")
		case params.Type() == "inferred_parameters":
			for i := 0; i < int(params.NamedChildCount()); i++ {
				named(params.NamedChild(i), nil, nil)
			}
		default:
			p.collectParamTypes(params, content, note)
		}
	case "instanceof_expression":
		named(node.ChildByFieldName("name"), node.ChildByFieldName("right"), node)
	case "type_pattern", "record_pattern_component":
		if c := node.NamedChildCount(); c >= 2 {
			named(node.NamedChild(int(c)-1), node.NamedChild(0), node)
		}
	}
	for i := 0; i < int(node.NamedChildCount()); i++ {
		p.collectDeclarations(node.NamedChild(i), content, note)
	}
}

func nodeText(n *sitter.Node, content []byte) string {
	return string(content[n.StartByte():n.EndByte()])
}

// catchType reads a catch clause's type. A multi-catch (`catch (A | B e)`) wraps
// several types; it has no single declared type, so it resolves to nothing.
func (p *Parser) catchType(typeNode *sitter.Node, content []byte) string {
	if typeNode == nil {
		return ""
	}
	if typeNode.Type() == "catch_type" {
		if typeNode.NamedChildCount() != 1 {
			return ""
		}
		return p.extractTypeReference(typeNode.NamedChild(0), content)
	}
	return p.extractTypeReference(typeNode, content)
}

// collectFieldTypes maps a class body's field names to their declared types
// (the own-class view, where visibility never filters).
func (p *Parser) collectFieldTypes(body *sitter.Node, content []byte) map[string]string {
	fields := make(map[string]string)
	for name, decl := range p.collectMemberFieldTypes(body, content) {
		fields[name] = decl.typeName
	}
	return fields
}

// collectMemberFieldTypes records each field with its declared visibility, so
// the inherited-field merge can apply Java's access rules: private never
// crosses to a subclass, package-private crosses only within the package.
func (p *Parser) collectMemberFieldTypes(body *sitter.Node, content []byte) map[string]fieldDecl {
	fields := make(map[string]fieldDecl)
	// reserve records a name this change introduces with no type when it holds
	// an array: the entry stops the lookup, so neither the element type nor a
	// type import of that name answers a call on it (D3, D4).
	reserve := func(name *sitter.Node, typeName string, array bool, access fieldAccess) {
		if name == nil {
			return
		}
		if array {
			typeName = ""
		}
		fields[string(content[name.StartByte():name.EndByte()])] = fieldDecl{typeName: typeName, access: access}
	}
	switch decl := body.Parent(); {
	case decl == nil:
	case decl.Type() == "record_declaration":
		// A record component is a private field of the record (JLS 8.10.3).
		if params := decl.ChildByFieldName("parameters"); params != nil {
			for i := 0; i < int(params.NamedChildCount()); i++ {
				switch param := params.NamedChild(i); param.Type() {
				case "formal_parameter":
					typeNode := param.ChildByFieldName("type")
					reserve(param.ChildByFieldName("name"), p.extractTypeReference(typeNode, content),
						isArrayDecl(typeNode, param), accessPrivate)
				case "spread_parameter":
					for j := 0; j < int(param.NamedChildCount()); j++ {
						if d := param.NamedChild(j); d.Type() == "variable_declarator" {
							reserve(d.ChildByFieldName("name"), "", true, accessPrivate)
						}
					}
				}
			}
		}
	case decl.Type() == "enum_body":
		// An enum constant is a field of its enum; a call on one has no target.
		for i := 0; i < int(decl.NamedChildCount()); i++ {
			if c := decl.NamedChild(i); c.Type() == "enum_constant" {
				reserve(c.ChildByFieldName("name"), "", true, accessPrivate)
			}
		}
	}
	for i := 0; i < int(body.NamedChildCount()); i++ {
		child := body.NamedChild(i)
		if child.Type() != "field_declaration" && child.Type() != "constant_declaration" {
			continue
		}
		typeNode := child.ChildByFieldName("type")
		typeName := p.extractTypeReference(typeNode, content)
		access := fieldAccessOf(child, content)
		if child.Type() == "constant_declaration" {
			access = accessPublic // an interface's constant (JLS 9.3)
		}
		for j := 0; j < int(child.NamedChildCount()); j++ {
			decl := child.NamedChild(j)
			if decl.Type() != "variable_declarator" || typeName == "" && !isArrayDecl(typeNode, decl) {
				continue
			}
			reserve(decl.ChildByFieldName("name"), typeName, isArrayDecl(typeNode, decl), access)
		}
	}
	return fields
}

// isArrayDecl reports a declaration of an array: an array type, or C-style
// dimensions on the declarator (`int x[]`).
func isArrayDecl(typeNode, declarator *sitter.Node) bool {
	return typeNode != nil && typeNode.Type() == "array_type" || declarator.ChildByFieldName("dimensions") != nil
}

// arrayType stands for any array type in a receiver table. No type, imported,
// in the package or nested, can bear the name, so it resolves to nothing and a
// call on an array gives no edge.
const arrayType = "[]"

// receiverType is the type a declared variable gives a call on it: arrayType
// for an array, whose methods are not its element type's.
func (p *Parser) receiverType(typeNode, declarator *sitter.Node, content []byte) string {
	if isArrayDecl(typeNode, declarator) {
		return arrayType
	}
	return p.extractTypeReference(typeNode, content)
}

// withOuterNames adds to a nested type's receiver table each name the
// enclosing type's table holds and it does not, with no target: Java binds
// such a bare name to the enclosing type's variable, never to a type.
func withOuterNames(table, outer map[string]typedField) map[string]typedField {
	for name := range outer {
		if _, ok := table[name]; !ok {
			table[name] = typedField{outer: true}
		}
	}
	return table
}

// fieldAccessOf reads a field_declaration's access modifier; no modifier is
// package-private. The modifiers node's CHILD TOKENS are compared, never its
// raw text: substring matching over the text broke on tab- or newline-
// separated modifiers (`@Deprecated\n\tprivate ...`, the Eclipse-format
// shape), silently misclassifying private fields as package-private.
func fieldAccessOf(field *sitter.Node, content []byte) fieldAccess {
	for i := 0; i < int(field.NamedChildCount()); i++ {
		child := field.NamedChild(i)
		if child.Type() != "modifiers" {
			continue
		}
		// Access-modifier keywords are anonymous tokens, so walk ALL children.
		for j := 0; j < int(child.ChildCount()); j++ {
			switch string(content[child.Child(j).StartByte():child.Child(j).EndByte()]) {
			case "private":
				return accessPrivate
			case "protected":
				return accessProtected
			case "public":
				return accessPublic
			}
		}
	}
	return accessPackagePrivate
}

// classFieldsWithInherited merges a class's own field table with the visible
// (non-private) fields of its ancestors, walked breadth-first through the same
// resolution and cap as declaringClass. Nearest declaration wins — an own
// field shadows an inherited one, a depth-1 field shadows depth-2 — and a name
// two SAME-depth ancestors declare with different types is dropped from the
// table entirely (inert, never guessed). This is what lets an inherited-field
// receiver resolve: the OSH P01 gap (#141), where `rootPerm` lives on the
// superclass in another file.
func (p *Parser) classFieldsWithInherited(start classRef, own map[string]string) map[string]typedField {
	if start.cm == nil {
		return ownFieldTable(own, start.rel, "")
	}
	merged := ownFieldTable(own, start.rel, start.cm.scope())
	visited := map[string]bool{classKey(start): true}
	level := []classRef{start}
	for depth := 0; depth < ancestorDepthCap && len(level) > 0; depth++ {
		var next []classRef
		for _, cr := range level {
			for _, super := range cr.cm.supers {
				scm, srel, _ := p.resolveClass(super, cr.rel, outerScope(cr.cm.scope()))
				if scm == nil {
					continue
				}
				ref := classRef{cm: scm, rel: srel}
				if visited[classKey(ref)] {
					continue
				}
				visited[classKey(ref)] = true
				next = append(next, ref)
			}
		}
		// Merge one depth level at a time so nearer declarations always win
		// and same-depth conflicts are detectable. Each entry keeps the
		// ANCESTOR file it was declared in: its type name binds through that
		// file's package and imports, not the subclass's (a same-named type
		// in the subclass's package must not capture it).
		//
		// A name two same-depth ancestors declare differently is dropped: two
		// interfaces' constants, which Java rejects only where one is used.
		levelSeen := make(map[string]typedField)
		levelDrop := make(map[string]bool)
		for _, cr := range next {
			for name, decl := range cr.cm.fields {
				if !fieldVisibleToSubclass(decl.access, cr.rel, start.rel) {
					continue
				}
				if _, shadowed := merged[name]; shadowed {
					continue
				}
				entry := typedField{typeName: decl.typeName, declRel: cr.rel, declScope: cr.cm.scope()}
				if prev, ok := levelSeen[name]; ok && (prev.typeName != entry.typeName ||
					prev.declRel != entry.declRel || prev.declScope != entry.declScope) {
					levelDrop[name] = true
					continue
				}
				levelSeen[name] = entry
			}
		}
		for name, entry := range levelSeen {
			if !levelDrop[name] {
				merged[name] = entry
			}
		}
		level = next
	}
	return merged
}

// fieldVisibleToSubclass applies Java's access rules to the inherited-field
// merge: private never crosses, package-private crosses only within the
// package (directory is the package proxy — the layout Java tooling
// enforces), protected and public always cross.
//
// Two known-inexact corners of the directory proxy (re-review NIT 2), both
// accepted: the same package split across multi-module source roots compares
// as different packages (missing edge, safe direction), and a hierarchy that
// leaves and re-enters a package compares the END points, reporting a
// package-private field visible where Java would not inherit it through the
// foreign middle class (requires that exact shape; the walk's declaring-file
// binding still types it correctly when it fires).
func fieldVisibleToSubclass(access fieldAccess, declRel, subclassRel string) bool {
	switch access {
	case accessPrivate:
		return false
	case accessPackagePrivate:
		return filepath.Dir(declRel) == filepath.Dir(subclassRel)
	default:
		return true
	}
}

// extractCalls walks a method or constructor body and returns the entity IDs of
// the callees it can confirm, deduped and in source order.
func (p *Parser) extractCalls(body *sitter.Node, content []byte, cs callScope) []string {
	if body == nil {
		return nil
	}
	var calls []string
	seen := make(map[string]bool)
	add := func(id string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		calls = append(calls, id)
	}
	var walk func(n *sitter.Node)
	walk = func(n *sitter.Node) {
		switch n.Type() {
		case "method_invocation":
			add(p.callTargetID(n, content, cs))
		case "object_creation_expression":
			add(p.constructorTargetID(n, content, cs))
		case "class_body", "interface_body", "enum_body":
			// An anonymous or local type body (class, record, interface, enum)
			// rebinds unqualified and `this.` calls to the nested type first,
			// and its methods are not this caller's; resolving them against
			// cs.self would be a wrong edge, so the whole body stays inert
			// (#339). Lambdas are deliberately walked: they do not rebind.
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			walk(n.NamedChild(i))
		}
	}
	walk(body)
	return calls
}

// callTargetID resolves one invocation to a callee entity ID, or "" when the
// target cannot be confirmed.
func (p *Parser) callTargetID(node *sitter.Node, content []byte, cs callScope) string {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return ""
	}
	method := string(content[nameNode.StartByte():nameNode.EndByte()])
	obj := node.ChildByFieldName("object")
	argc := argCount(node)

	// Unqualified and `this.` calls target the enclosing class, or the nearest
	// ancestor that declares the method.
	if obj == nil || obj.Type() == "this" {
		return p.methodIDIn(cs.self, method, argc)
	}
	// Anything that is not a plain name receiver — a chained call, `super`, a
	// field access, a literal, a cast — stays inert: typing it would need
	// expression inference, and a guess here is exactly the wrong edge.
	if obj.Type() != "identifier" {
		return ""
	}
	name := string(content[obj.StartByte():obj.EndByte()])
	if cs.conflicted[name] {
		return ""
	}
	if decl, ok := cs.vars[name]; ok {
		// Resolve the type name as written in its DECLARING file — for an
		// inherited field that is the ancestor's file, whose package and
		// imports may bind the simple name differently than this one's.
		return p.callOn(p.writtenBinding(decl.typeName, decl.declRel, decl.declScope, decl.shadows), method, argc)
	}
	// Not a declared variable: treat the name as a type, i.e. a static call,
	// bound as any type written in this body is (review round 1 on #832).
	return p.callOn(p.writtenBinding(name, cs.relPath, cs.scope, cs.shadows), method, argc)
}

// callOn resolves a call of method with argc arguments on a receiver of the
// type b binds: an in-tree overload, else the overload of another indexed
// repository's admitted type when b proves its name (peerType), else the
// external marker.
func (p *Parser) callOn(b typeBinding, method string, argc int) string {
	if t := p.peerType(b); t != nil && argc >= 0 {
		if id, ok := selectPeer(t.Methods[method], argc); ok {
			return id
		}
	}
	if b.cm == nil && b.external != "" {
		return "external:" + b.external + "." + method
	}
	return p.methodIDIn(classRef{cm: b.cm, rel: b.rel}, method, argc)
}

// methodIDIn resolves a call with argc arguments to the one in-repo overload
// it binds by arity, built through the same callableID path the definition
// uses so the edge byte-matches it instead of dangling.
func (p *Parser) methodIDIn(start classRef, method string, argc int) string {
	if start.cm == nil || method == "" || argc < 0 {
		return ""
	}
	c, ok := selectByArity(p.methodCandidates(start, method), argc)
	if !ok || c.sig.implicit {
		return ""
	}
	return p.callableID(c.decl.cm.methodScope, method, c.decl.rel, c.sig.suffix)
}

// constructorTargetID resolves `new Type(...)` to the one constructor of Type
// that accepts its argument count. A class with only the implicit default
// constructor has no constructor entity, so it emits nothing rather than a
// dangling target; so does a call no single constructor accepts.
func (p *Parser) constructorTargetID(node *sitter.Node, content []byte, cs callScope) string {
	// o.new Inner() names a member of o's type, not the Inner in scope here,
	// so it never consults another repository's view (review round 1 on #837).
	// In-tree resolution is unchanged.
	qualified := false
	for i := 0; i < int(node.ChildCount()); i++ {
		qualified = qualified || node.Child(i).Type() == "."
	}
	typeName := p.extractTypeReference(node.ChildByFieldName("type"), content)
	b := p.writtenBinding(typeName, cs.relPath, cs.scope, cs.shadows)
	cm, rel := b.cm, b.rel
	argc := argCount(node)
	if t := p.peerType(b); t != nil && argc >= 0 && !qualified {
		id, _ := selectPeer(t.Ctors, argc)
		return id
	}
	if cm == nil || argc < 0 {
		return ""
	}
	cands := make([]overloadCandidate, 0, len(cm.ctors))
	for _, sig := range cm.ctors {
		cands = append(cands, overloadCandidate{sig: sig})
	}
	c, ok := selectByArity(cands, argc)
	if !ok || c.sig.implicit {
		return ""
	}
	return p.callableID(cm.methodScope, cm.name, rel, c.sig.suffix)
}

// callScopeFor builds the resolution context for a member declared at scope.
func (p *Parser) callScopeFor(node *sitter.Node, content []byte, filePath string, scope []string) callScope {
	dotted := strings.Join(scope, ".")
	sigShadows, shadows := methodShadows(node, content)
	vars, conflicted := p.receiverTypes(node, content, dotted, sigShadows, shadows)
	return callScope{
		shadows:    shadows,
		relPath:    filePath,
		scope:      dotted,
		self:       classRef{cm: p.selfByScope[dotted], rel: p.selfRel},
		vars:       vars,
		conflicted: conflicted,
	}
}

// ownFieldTable lifts an own-class field map into receiver-table entries, all
// declared in one type.
func ownFieldTable(own map[string]string, declRel, declScope string) map[string]typedField {
	table := make(map[string]typedField, len(own))
	for name, typeName := range own {
		table[name] = typedField{typeName: typeName, declRel: declRel, declScope: declScope}
	}
	return table
}

// hasModifier reports whether a declaration's modifiers include the keyword.
func hasModifier(decl *sitter.Node, content []byte, keyword string) bool {
	for i := 0; i < int(decl.NamedChildCount()); i++ {
		mods := decl.NamedChild(i)
		if mods.Type() != "modifiers" {
			continue
		}
		for j := 0; j < int(mods.ChildCount()); j++ {
			if string(content[mods.Child(j).StartByte():mods.Child(j).EndByte()]) == keyword {
				return true
			}
		}
	}
	return false
}
