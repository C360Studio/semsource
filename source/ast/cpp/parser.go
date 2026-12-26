// Package cpp provides C++ AST parsing and code entity extraction using tree-sitter.
package cpp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/cpp"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/source/ast"
)

func init() {
	// ".h" is claimed here as well as by the C parser. Which one reads a header
	// is decided per watch path from the declared language set, not by this
	// registration — see processor/ast-source/routing.go.
	ast.DefaultRegistry.Register("cpp", []string{".cpp", ".cc", ".cxx", ".hpp", ".hh", ".hxx", ".h"},
		func(authority entityid.Authority, project, repoRoot string) ast.FileParser {
			return NewParser(authority, project, repoRoot)
		})
}

// Parser extracts code entities from C++ source files using tree-sitter.
//
// No preprocessor runs, so a symbol that exists only after macro expansion or
// inside an inactive #if branch is not extracted. Identity is carried by the
// defining file's path (ast.BuildScopedInstanceID) plus the enclosing namespace
// and class chain, which is what keeps two same-named methods on different
// classes — or the same class compiled into two files — from colliding.
type Parser struct {
	authority entityid.Authority
	project   string
	repoRoot  string
	parser    *sitter.Parser

	// defs marks the current file's entities built from a definition rather
	// than a prototype, for the same-ID fold.
	defs map[*ast.CodeEntity]bool
}

// NewParser creates a new C++ AST parser.
func NewParser(authority entityid.Authority, project, repoRoot string) *Parser {
	p := sitter.NewParser()
	p.SetLanguage(cpp.GetLanguage())
	return &Parser{
		authority: authority,
		project:   project,
		repoRoot:  repoRoot,
		parser:    p,
	}
}

// ParseFile parses a single C++ file and extracts code entities.
func (p *Parser) ParseFile(ctx context.Context, filePath string) (*ast.ParseResult, error) {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	hash := ast.ComputeHash(content)

	relPath, err := filepath.Rel(p.repoRoot, filePath)
	if err != nil {
		relPath = filePath
	}

	tree, err := p.parser.ParseCtx(ctx, nil, content)
	if err != nil {
		return nil, fmt.Errorf("parse file: %w", err)
	}
	defer tree.Close()

	root := tree.RootNode()

	result := &ast.ParseResult{
		Path:     relPath,
		Hash:     hash,
		Imports:  make([]string, 0),
		Entities: make([]*ast.CodeEntity, 0),
	}

	fileEntity := ast.NewCodeEntity(p.authority, "cpp", p.project, ast.TypeFile, filepath.Base(filePath), relPath)
	fileEntity.Hash = hash
	fileEntity.StartLine = 1
	fileEntity.EndLine = int(root.EndPoint().Row) + 1
	result.FileEntity = fileEntity
	result.Entities = append(result.Entities, fileEntity)

	p.defs = map[*ast.CodeEntity]bool{}
	places := map[*ast.CodeEntity]place{}
	containers := map[string]string{} // placement key -> container entity ID
	// The same key with unnamed namespaces left out: a scope sees the members
	// of an unnamed namespace inside it, so net::Impl may name a class in
	// `namespace net { namespace { ... } }`. Several IDs here are ambiguous.
	seen := map[string][]string{}
	p.walk(root, content, relPath, nil, func(entity *ast.CodeEntity, at place, container bool) {
		if container {
			path := append(normalizeScope(at.lexical), splitQualified(entity.Name)...)
			if key := placementKey(path); containers[key] == "" {
				containers[key] = entity.ID
			}
			if key := placementKey(withoutAnonymous(path)); !slices.Contains(seen[key], entity.ID) {
				seen[key] = append(seen[key], entity.ID)
			}
		}
		// Copied: walk extends scope with append, so a later sibling's
		// chain could overwrite this one's backing array.
		places[entity] = place{
			lexical: append([]string(nil), at.lexical...),
			qual:    append([]string(nil), at.qual...),
		}
		result.Entities = append(result.Entities, entity)
	})
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if inc := includePath(root.NamedChild(i), content); inc != "" {
			result.Imports = append(result.Imports, inc)
			fileEntity.Imports = append(fileEntity.Imports, inc)
		}
	}

	// A prototype and its definition, or a symbol in both branches of an #if,
	// share one ID: they are one symbol. A definition supplies the facts;
	// otherwise the first in source order does (#338).
	result.Entities = ast.FoldDeclarations(result.Entities, func(candidate, kept *ast.CodeEntity) bool {
		return p.defs[candidate] && !p.defs[kept]
	})
	p.defs = nil

	// Each symbol's parent is the namespace or class this file defines that it
	// is a member of, else its nearest enclosing one, else the file; that
	// parent lists it (#595). Placement runs after the fold, so each surviving
	// symbol is placed once, and after the walk, so an out-of-line
	// `void A::m() {}` finds class A wherever it is written. It reads only
	// this parse, so parent and child always agree. IDs are not touched.
	byID := make(map[string]*ast.CodeEntity, len(result.Entities))
	for _, e := range result.Entities {
		byID[e.ID] = e
	}
	lookup := func(path []string) *ast.CodeEntity {
		// The spelling as written first, so an explicit specialization wins;
		// then without template arguments, for a primary template's member
		// spelled Box<T>::reset. Each tries the exact chain, then one match
		// through unnamed namespaces.
		for _, try := range [][]string{path, stripTemplateArgs(path)} {
			if id, ok := containers[placementKey(try)]; ok {
				return byID[id]
			}
			if ids := seen[placementKey(withoutAnonymous(try))]; len(ids) == 1 {
				return byID[ids[0]]
			}
		}
		return nil
	}
	fileEntity.Contains = make([]string, 0)
	for _, e := range result.Entities {
		if e == fileEntity {
			continue
		}
		parent := placeSymbol(places[e], lookup)
		if parent == nil {
			parent = fileEntity
		}
		e.ContainedBy = parent.ID
		parent.Contains = append(parent.Contains, e.ID)
	}
	return result, nil
}

// place is where the walk found a symbol: the lexical namespace/class chain
// around it, and the qualifier its own name carried (`A::m` gives [A];
// `::n::A::m` gives ["", n, A], the empty head marking the global scope).
type place struct {
	lexical, qual []string
}

// placeSymbol finds the container a symbol belongs to. C++ requires an
// out-of-line definition to sit in a namespace enclosing its class, so a
// qualified name is looked up from the innermost enclosing scope outward
// (from the global scope only, after a leading ::), but only where the result
// lies inside the enclosing namespace: `net::Client::start` written inside
// `namespace net` may repeat net, and never resolves to a Client outside it,
// which would be another class. Otherwise the nearest lexical container holds
// it. Nil means the file.
func placeSymbol(at place, lookup func([]string) *ast.CodeEntity) *ast.CodeEntity {
	lexical := normalizeScope(at.lexical)
	qual := at.qual
	global := len(qual) > 0 && qual[0] == ""
	if global {
		qual = qual[1:]
	}
	if q := normalizeScope(qual); len(q) > 0 {
		start := len(lexical)
		if global {
			start = 0
		}
		for k := start; k >= 0; k-- {
			candidate := append(lexical[:k:k], q...)
			if len(candidate) < len(lexical) || !slices.Equal(candidate[:len(lexical)], lexical) {
				continue
			}
			if c := lookup(candidate); c != nil {
				return c
			}
		}
	}
	for n := len(lexical); n > 0; n-- {
		if c := lookup(lexical[:n]); c != nil {
			return c
		}
	}
	return nil
}

// withoutAnonymous drops unnamed-namespace components from a placement path.
func withoutAnonymous(path []string) []string {
	out := make([]string, 0, len(path))
	for _, c := range path {
		if c != anonymousScope {
			out = append(out, c)
		}
	}
	return out
}

// anonymousScope stands for an unnamed namespace in a placement key. It is no
// identifier, so no qualifier can spell it, and a class there stays distinct
// from a same-named class beside the namespace.
const anonymousScope = "\x01"

// normalizeScope rewrites a scope chain into placement components: a
// C++17 `a::b` namespace becomes [a b], spacing is normalized, and an unnamed
// namespace becomes anonymousScope. Placement only; IDs keep the raw chain.
func normalizeScope(scope []string) []string {
	out := make([]string, 0, len(scope))
	for _, c := range scope {
		if c == "" {
			out = append(out, anonymousScope)
			continue
		}
		out = append(out, splitQualified(c)...)
	}
	return out
}

// splitQualified splits a name on :: outside template arguments, so
// `Box<std::string>` stays one component.
func splitQualified(name string) []string {
	var parts []string
	depth, from := 0, 0
	for i := 0; i < len(name); i++ {
		switch name[i] {
		case '<':
			depth++
		case '>':
			depth--
		case ':':
			if depth == 0 && i+1 < len(name) && name[i+1] == ':' {
				parts = append(parts, name[from:i])
				from = i + 2
				i++
			}
		}
	}
	parts = append(parts, name[from:])
	out := parts[:0]
	for _, p := range parts {
		if p = normalizeSpacing(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// normalizeSpacing keeps a space only between two identifier characters, so
// `Serializer<int, double>` and `Serializer<int,double>` share a key while
// `unsigned int` keeps its token boundary. Placement only.
func normalizeSpacing(s string) string {
	var b strings.Builder
	for _, tok := range strings.Fields(s) {
		if b.Len() > 0 && isIdentByte(b.String()[b.Len()-1]) && isIdentByte(tok[0]) {
			b.WriteByte(' ')
		}
		b.WriteString(tok)
	}
	return b.String()
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// stripTemplateArgs drops each component's template arguments.
func stripTemplateArgs(path []string) []string {
	out := make([]string, len(path))
	for i, c := range path {
		if j := strings.Index(c, "<"); j >= 0 {
			c = strings.TrimSpace(c[:j])
		}
		out[i] = c
	}
	return out
}

// emit receives each extracted entity with where it was found; container
// marks a namespace or class whose members carry its name as the next scope
// element.
type emit func(entity *ast.CodeEntity, at place, container bool)

// placementKey joins placement components into a map key. NUL cannot occur
// in an identifier, so distinct chains never share a key.
func placementKey(path []string) string {
	return strings.Join(path, "\x00")
}

// walk descends a declaration list, carrying the enclosing namespace/class chain
// as scope. Scope is what disambiguates two methods of the same name on
// different classes in one file.
func (p *Parser) walk(node *sitter.Node, content []byte, relPath string, scope []string, out emit) {
	for i := 0; i < int(node.NamedChildCount()); i++ {
		p.visit(node.NamedChild(i), content, relPath, scope, out)
	}
}

func (p *Parser) visit(node *sitter.Node, content []byte, relPath string, scope []string, out emit) {
	switch node.Type() {
	case "namespace_definition":
		// A namespace is recorded as a type rather than a package: the package
		// entity type deliberately drops the name from its instance ID, so two
		// namespaces in one file would collide on a single identity.
		name := nodeText(node.ChildByFieldName("name"), content)
		if name != "" {
			entity := p.newEntity(ast.TypeType, name, relPath, scope, node)
			entity.DocComment = docComment(node, content)
			out(entity, place{lexical: scope}, true)
		}
		if body := node.ChildByFieldName("body"); body != nil {
			p.walk(body, content, relPath, append(scope, name), out)
		}

	case "template_declaration":
		// The templated class or function is an unnamed child alongside the
		// parameter list. Instantiations are not visible without a compiler, so
		// the declaration is what gets indexed.
		for i := 0; i < int(node.NamedChildCount()); i++ {
			child := node.NamedChild(i)
			if child.Type() != "template_parameter_list" {
				p.visit(child, content, relPath, scope, out)
			}
		}

	case "class_specifier", "struct_specifier", "union_specifier":
		p.classEntity(node, content, relPath, scope, out)

	case "enum_specifier":
		if name := nodeText(node.ChildByFieldName("name"), content); name != "" {
			entity := p.newEntity(ast.TypeEnum, name, relPath, scope, node)
			entity.DocComment = docComment(node, content)
			out(entity, place{lexical: scope}, false)
		}

	case "alias_declaration":
		if name := nodeText(node.ChildByFieldName("name"), content); name != "" {
			entity := p.newEntity(ast.TypeType, name, relPath, scope, node)
			entity.DocComment = docComment(node, content)
			out(entity, place{lexical: scope}, false)
		}

	case "type_definition":
		if name := declaratorName(node.ChildByFieldName("declarator"), content); name != "" {
			entity := p.newEntity(ast.TypeType, name, relPath, scope, node)
			entity.DocComment = docComment(node, content)
			out(entity, place{lexical: scope}, false)
		}

	case "function_definition", "declaration", "field_declaration":
		p.callableOrField(node, content, relPath, scope, out)

	case "preproc_def", "preproc_function_def":
		if name := nodeText(node.ChildByFieldName("name"), content); name != "" {
			entity := p.newEntity(ast.TypeConst, name, relPath, scope, node)
			if params := node.ChildByFieldName("parameters"); params != nil {
				entity.Signature = name + params.Content(content)
			}
			entity.DocComment = docComment(node, content)
			out(entity, place{lexical: scope}, false)
		}

	case "preproc_ifdef", "preproc_if", "preproc_else", "preproc_elif",
		"preproc_ifdef_in_field_declaration_list", "preproc_if_in_field_declaration_list":
		// Both branches are read — see the C parser for why. A symbol appearing
		// in two mutually exclusive branches is one logical symbol and correctly
		// shares one entity ID; ParseFile folds the twins into one entity.
		p.walk(node, content, relPath, scope, out)

	case "linkage_specification":
		// extern "C" { … } — a linkage wrapper, not a scope.
		if body := node.ChildByFieldName("body"); body != nil {
			p.walk(body, content, relPath, scope, out)
		}
	}
}

// classEntity emits a class, struct, or union and then descends into its body so
// members carry the class as scope.
func (p *Parser) classEntity(node *sitter.Node, content []byte, relPath string, scope []string, out emit) {
	name := nodeText(node.ChildByFieldName("name"), content)
	if name == "" {
		return // anonymous: nothing to find it by
	}
	body := node.ChildByFieldName("body")
	if body == nil {
		// A forward declaration (`class GpioNotTransformer;`) promises a type
		// exists; it does not define one. Emitting it produces a second entity
		// for the same class — with the same identity as the real definition
		// when both are in one file — and a body-less duplicate is not what a
		// reader searching for the class wants to find.
		return
	}

	entityType := ast.TypeClass
	if node.Type() != "class_specifier" {
		entityType = ast.TypeStruct
	}
	entity := p.newEntity(entityType, name, relPath, scope, node)
	entity.DocComment = docComment(node, content)
	entity.Extends = baseClasses(node, content)
	out(entity, place{lexical: scope}, true)
	p.walk(body, content, relPath, append(scope, name), out)
}

// callableOrField handles the three nodes that may hold a function or a
// variable, inside a class or at file scope.
func (p *Parser) callableOrField(node *sitter.Node, content []byte, relPath string, scope []string, out emit) {
	declarator := node.ChildByFieldName("declarator")
	if declarator == nil {
		return
	}
	if fn := functionDeclarator(declarator); fn != nil {
		inner := fn.ChildByFieldName("declarator")
		name, extraScope := callableName(inner, content)
		if name == "" {
			return
		}

		// A method is a method wherever it is written: inside the class body, or
		// out of line as `int Radio::send(...)`. The qualified form contributes
		// its own scope so both spellings agree on the enclosing class.
		effectiveScope := append(append([]string(nil), scope...), extraScope...)
		entityType := ast.TypeFunction
		if len(effectiveScope) > 0 {
			entityType = ast.TypeMethod
		}

		entity := p.newEntity(entityType, name, relPath, effectiveScope, node)
		entity.ID = p.overloadID(entityType, name, relPath, effectiveScope, fn, content)
		entity.Signature = functionSignature(node, fn, content)
		entity.DocComment = docComment(node, content)
		out(entity, place{lexical: scope, qual: extraScope}, false)
		return
	}

	name := declaratorName(declarator, content)
	if name == "" {
		return
	}
	entity := p.newEntity(ast.TypeVar, name, relPath, scope, node)
	entity.DocComment = docComment(node, content)
	out(entity, place{lexical: scope}, false)
}

// callableName returns a callable's name and any scope its declarator carries.
// A destructor keeps its "~" so it cannot be confused with the constructor, and
// a qualified name yields the class it was defined against.
func callableName(node *sitter.Node, content []byte) (name string, scope []string) {
	if node == nil {
		return "", nil
	}
	switch node.Type() {
	case "destructor_name":
		return "~" + nodeText(node.NamedChild(0), content), nil
	case "qualified_identifier":
		var qualifiers []string
		cur := node
		for cur != nil && cur.Type() == "qualified_identifier" {
			qualifiers = append(qualifiers, nodeText(cur.ChildByFieldName("scope"), content))
			cur = cur.ChildByFieldName("name")
		}
		inner, innerScope := callableName(cur, content)
		return inner, append(qualifiers, innerScope...)
	case "identifier", "field_identifier", "operator_name":
		return node.Content(content), nil
	}
	return declaratorName(node, content), nil
}

// UnresolvedPrefix marks a base-class reference that is still a NAME rather than
// an entity ID. C++ has no package-to-path convention, so unlike Go, Java, and
// Python a parser cannot predict where `class Foo` is defined from the name
// alone — the answer depends on which header was included, which needs a
// preprocessor and include paths. Resolution therefore happens after the whole
// watch path is parsed, in ResolveTypeRefs, where every definition is known.
//
// The marker makes the intermediate state self-describing: an edge that never
// gets resolved dangles as "unresolved:Base" rather than masquerading as a
// malformed entity ID, mirroring the "external:" convention the Java parser uses
// for references it cannot place.
const UnresolvedPrefix = "unresolved:"

// ResolveTypeRefs rewrites unresolved base-class references into entity IDs,
// using every class and struct definition found across the parsed set.
//
// It is deterministic and order-independent: the index is built from the
// complete result set before any rewriting happens, so the same tree always
// produces the same edges regardless of walk order.
//
// A name that matches more than one definition is DROPPED rather than guessed.
// Measured on Meshtastic, 3% of class names are defined in more than one file;
// picking one would invent an inheritance edge that does not exist, and a wrong
// edge is worse than a missing one — code_impact would report a dependent that
// no compiler agrees with.
func ResolveTypeRefs(results []*ast.ParseResult) {
	byName := map[string][]string{}
	for _, res := range results {
		if res == nil {
			continue
		}
		for _, e := range res.Entities {
			if e.Type == ast.TypeClass || e.Type == ast.TypeStruct {
				byName[e.Name] = append(byName[e.Name], e.ID)
			}
		}
	}

	for _, res := range results {
		if res == nil {
			continue
		}
		for _, e := range res.Entities {
			if len(e.Extends) == 0 {
				continue
			}
			resolved := e.Extends[:0]
			for _, ref := range e.Extends {
				name, ok := strings.CutPrefix(ref, UnresolvedPrefix)
				if !ok {
					resolved = append(resolved, ref) // already an ID; idempotent
					continue
				}
				ids := byName[baseName(name)]
				if len(ids) == 1 && ids[0] != e.ID {
					resolved = append(resolved, ids[0])
				}
				// zero matches, or ambiguous: drop rather than emit a wrong edge
			}
			e.Extends = resolved
		}
	}
}

// baseName strips namespace qualification and template arguments so
// "meshtastic::Buffer<int>" indexes as "Buffer". Both are dropped rather than
// matched on, because a qualified name cannot be checked without knowing which
// namespaces are in scope, and a template instantiation has no separate
// definition to point at.
func baseName(s string) string {
	if i := strings.Index(s, "<"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "::"); i >= 0 {
		s = s[i+2:]
	}
	return strings.TrimSpace(s)
}

// baseClasses lists the types a class derives from, for the extends edge.
func baseClasses(node *sitter.Node, content []byte) []string {
	var out []string
	for i := 0; i < int(node.NamedChildCount()); i++ {
		child := node.NamedChild(i)
		if child.Type() != "base_class_clause" {
			continue
		}
		for j := 0; j < int(child.NamedChildCount()); j++ {
			base := child.NamedChild(j)
			if base.Type() == "type_identifier" || base.Type() == "qualified_identifier" {
				out = append(out, UnresolvedPrefix+base.Content(content))
			}
		}
	}
	return out
}

// overloadID builds a callable's entity ID with a discriminator derived from its
// parameter types.
//
// C++ overloading means a name plus a scope is not an identity: Meshtastic has
// 147 name/scope pairs that occur more than once in a single file — two
// ConvertToNodeInfo declarations differing only in their parameters, two
// readBytes, two operator!=. Without this they collapse onto one entity and the
// graph silently keeps whichever was published last.
//
// The discriminator is applied to EVERY callable rather than only to ones that
// currently collide. Applying it on demand would mean that adding a second
// overload later changed the identity of the first — re-identifying an entity
// that had not itself changed.
func (p *Parser) overloadID(t ast.CodeEntityType, name, relPath string, scope []string, decl *sitter.Node, content []byte) string {
	instance := ast.BuildScopedInstanceID(relPath, scope, name, t)
	if params := decl.ChildByFieldName("parameters"); params != nil {
		sum := sha256.Sum256([]byte(collapseSpace(params.Content(content))))
		instance += "-" + hex.EncodeToString(sum[:3])
	}
	return p.authority.Build(entityid.SystemSlug(p.project), "cpp", string(t), instance)
}

// newEntity constructs a scoped entity with the fields every kind shares.
func (p *Parser) newEntity(t ast.CodeEntityType, name, relPath string, scope []string, node *sitter.Node) *ast.CodeEntity {
	entity := ast.NewScopedCodeEntity(p.authority, "cpp", p.project, t, scope, name, relPath)
	entity.StartLine = int(node.StartPoint().Row) + 1
	entity.EndLine = int(node.EndPoint().Row) + 1
	if p.defs != nil && (node.Type() == "function_definition" || node.ChildByFieldName("body") != nil) {
		p.defs[entity] = true
	}
	return entity
}

// functionDeclarator unwraps pointer and reference declarators to the function
// declarator beneath.
func functionDeclarator(node *sitter.Node) *sitter.Node {
	for node != nil {
		switch node.Type() {
		case "function_declarator":
			return node
		case "pointer_declarator", "reference_declarator", "parenthesized_declarator":
			node = node.ChildByFieldName("declarator")
		default:
			return nil
		}
	}
	return nil
}

// declaratorName unwraps a declarator chain to the identifier being declared.
func declaratorName(node *sitter.Node, content []byte) string {
	for node != nil {
		switch node.Type() {
		case "identifier", "type_identifier", "field_identifier", "namespace_identifier":
			return node.Content(content)
		case "init_declarator", "array_declarator", "pointer_declarator",
			"reference_declarator", "parenthesized_declarator", "function_declarator":
			node = node.ChildByFieldName("declarator")
		default:
			return ""
		}
	}
	return ""
}

// functionSignature renders a single-line signature.
func functionSignature(node, decl *sitter.Node, content []byte) string {
	var b strings.Builder
	if ret := node.ChildByFieldName("type"); ret != nil {
		b.WriteString(collapseSpace(ret.Content(content)))
		b.WriteString(" ")
	}
	b.WriteString(collapseSpace(decl.Content(content)))
	return strings.TrimSpace(b.String())
}

// includePath returns the header named by a #include, without its delimiters.
func includePath(node *sitter.Node, content []byte) string {
	if node.Type() != "preproc_include" {
		return ""
	}
	pathNode := node.ChildByFieldName("path")
	if pathNode == nil {
		return ""
	}
	return strings.Trim(pathNode.Content(content), `"<>`)
}

// docComment returns the Doxygen documentation immediately above node. C++ uses
// the same conventions as C — `///` and `//!` runs, `/** */` and `/*! */` blocks
// — so the shared Javadoc-only helper would miss most of it.
func docComment(node *sitter.Node, content []byte) string {
	if node == nil {
		return ""
	}
	prev := node.PrevNamedSibling()
	if prev == nil || prev.Type() != "comment" {
		return ""
	}
	if int(node.StartPoint().Row)-int(prev.EndPoint().Row) > 1 {
		return "" // separated by a blank line: it documents something else
	}

	text := strings.TrimSpace(prev.Content(content))
	switch {
	case strings.HasPrefix(text, "/**"), strings.HasPrefix(text, "/*!"):
		return ast.CleanDocCommentBlock("/**" + strings.TrimPrefix(strings.TrimPrefix(text, "/*!"), "/**"))
	case strings.HasPrefix(text, "///"), strings.HasPrefix(text, "//!"):
		return lineCommentRun(prev, content)
	}
	return ""
}

// lineCommentRun collects a run of adjacent Doxygen line comments, oldest first.
func lineCommentRun(last *sitter.Node, content []byte) string {
	var lines []string
	node := last
	prevRow := int(last.EndPoint().Row)

	for node != nil && node.Type() == "comment" {
		text := strings.TrimSpace(node.Content(content))
		if !strings.HasPrefix(text, "///") && !strings.HasPrefix(text, "//!") {
			break
		}
		if row := int(node.EndPoint().Row); prevRow-row > 1 {
			break
		}
		prevRow = int(node.StartPoint().Row)

		text = strings.TrimPrefix(strings.TrimPrefix(text, "///"), "//!")
		lines = append([]string{strings.TrimSpace(text)}, lines...)
		node = node.PrevNamedSibling()
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// nodeText returns a node's source text, or "" when the node is absent.
func nodeText(node *sitter.Node, content []byte) string {
	if node == nil {
		return ""
	}
	return node.Content(content)
}

// collapseSpace flattens a wrapped construct onto one line.
func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
