package ts

import (
	"path"
	"path/filepath"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"

	"github.com/c360studio/semsource/source/ast"
)

// tsExtensions is the probe order for resolving a relative module specifier to a
// file: a same-named source file first, then a directory index. Mirrors the
// extensions ParseFile accepts.
var tsExtensions = []string{".ts", ".tsx", ".d.ts", ".js", ".jsx", ".mts", ".cts", ".mjs", ".cjs"}

// tsExplicitExtensions maps an extension written in a relative specifier to
// the files it can name, in TypeScript's order: an emitted-JS extension names
// its TypeScript source before the JS file itself.
var tsExplicitExtensions = map[string][]string{
	".ts": {".ts"}, ".tsx": {".tsx"}, ".mts": {".mts"}, ".cts": {".cts"},
	".js": {".ts", ".tsx", ".d.ts", ".js"}, ".jsx": {".tsx", ".d.ts", ".jsx"},
	".mjs": {".mts", ".mjs"}, ".cjs": {".cts", ".cjs"},
}

// tsBinding records where a locally-bound imported name came from, so a type
// reference to that name resolves to the entity ID of its DEFINITION in the
// imported module's file (task #46, code-reference-resolution).
//
//	import { Base } from './base'        -> Base -> {spec:"./base", origin:"Base"}
//	import { Base as B } from './base'   -> B    -> {spec:"./base", origin:"Base"}
//	import Def from './def'              -> Def  -> {spec:"./def",  origin:"Def"}
type tsBinding struct {
	spec   string // module specifier ('./base', 'react', …)
	origin string // name as defined in that module (the aliased-from name)
}

// extractImportBindings walks a file's import statements into a
// localName -> tsBinding map. Namespace imports (`import * as NS`) are skipped —
// a `NS.Type` reference is dotted and handled as external.
func extractImportBindings(root *sitter.Node, source []byte) map[string]tsBinding {
	bindings := make(map[string]tsBinding)
	var walk func(n *sitter.Node)
	walk = func(n *sitter.Node) {
		if n.Type() == "import_statement" {
			addImportStatement(n, source, bindings)
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			walk(n.NamedChild(i))
		}
	}
	walk(root)
	return bindings
}

func addImportStatement(node *sitter.Node, source []byte, bindings map[string]tsBinding) {
	spec := ""
	if s := node.ChildByFieldName("source"); s != nil {
		spec = strings.Trim(nodeText(s, source), `'"`)
	}
	if spec == "" {
		return
	}
	clause := findChild(node, "import_clause")
	if clause == nil {
		return
	}
	for i := 0; i < int(clause.NamedChildCount()); i++ {
		child := clause.NamedChild(i)
		switch child.Type() {
		case "identifier": // default import: `import Def from '...'`
			// A default import's origin is taken as the local name: the module's
			// real default-export symbol name is not knowable without parsing the
			// target. The common `import Base from './base'` (matching the exported
			// name) resolves; a *renamed* default import binds a name the definition
			// does not use, so it stays inert (dropped) — never a wrong edge.
			// A parameter or return type resolves it through the target's default
			// export instead (importedType), so there a renamed one resolves too.
			bindings[nodeText(child, source)] = tsBinding{spec: spec, origin: nodeText(child, source)}
		case "named_imports":
			for j := 0; j < int(child.NamedChildCount()); j++ {
				spec2 := child.NamedChild(j)
				if spec2.Type() != "import_specifier" {
					continue
				}
				addNamedImport(spec2, source, spec, bindings)
			}
		}
	}
}

// addNamedImport binds one `import_specifier` (a `name` and optional `alias`) to
// its module and original name.
func addNamedImport(spec2 *sitter.Node, source []byte, spec string, bindings map[string]tsBinding) {
	name := spec2.ChildByFieldName("name")
	alias := spec2.ChildByFieldName("alias")
	if name == nil {
		// Grammar exposes name/alias as positional identifiers on some versions.
		var ids []*sitter.Node
		for k := 0; k < int(spec2.NamedChildCount()); k++ {
			if spec2.NamedChild(k).Type() == "identifier" {
				ids = append(ids, spec2.NamedChild(k))
			}
		}
		if len(ids) == 0 {
			return
		}
		origin := nodeText(ids[0], source)
		local := origin
		if len(ids) > 1 {
			local = nodeText(ids[1], source)
		}
		bindings[local] = tsBinding{spec: spec, origin: origin}
		return
	}
	origin := nodeText(name, source)
	local := origin
	if alias != nil {
		local = nodeText(alias, source)
	}
	bindings[local] = tsBinding{spec: spec, origin: origin}
}

// extractLocalKinds pre-scans a file's module-level type declarations into a
// name -> entity-kind table (D5), so a same-file unknown-kind reference (a
// parameter/return type) resolves to that type's real kind. Namespace members
// and locals are not module-level types: a namespace's own types are resolved
// through its walk frame (namespaceType), and locals are not entities (#329).
func extractLocalKinds(root *sitter.Node, source []byte) map[string]ast.CodeEntityType {
	kinds := make(map[string]ast.CodeEntityType)
	for i := 0; i < int(root.NamedChildCount()); i++ {
		collectTopLevelKind(root.NamedChild(i), source, kinds)
	}
	return kinds
}

// collectTopLevelKind records the kind of a type declared by node, a direct
// child of a module or namespace body, unwrapping `export` and `declare`.
func collectTopLevelKind(node *sitter.Node, source []byte, kinds map[string]ast.CodeEntityType) {
	var kind ast.CodeEntityType
	switch node.Type() {
	case "class_declaration":
		kind = ast.TypeClass
	case "interface_declaration":
		kind = ast.TypeInterface
	case "type_alias_declaration":
		kind = ast.TypeType
	case "enum_declaration":
		kind = ast.TypeEnum
	case "export_statement":
		if decl := node.ChildByFieldName("declaration"); decl != nil {
			collectTopLevelKind(decl, source, kinds)
		}
		return
	case "ambient_declaration":
		// `declare class X {}` wraps one declaration; `declare global {}` wraps
		// a statement_block whose members are module-level for references and
		// are emitted unscoped. `declare module "m" {}` and `declare namespace`
		// are namespaces: their members resolve through the namespace frames.
		// A bare statement_block anywhere else is a local scope (#329).
		for i := 0; i < int(node.NamedChildCount()); i++ {
			child := node.NamedChild(i)
			if child.Type() == "statement_block" {
				for j := 0; j < int(child.NamedChildCount()); j++ {
					collectTopLevelKind(child.NamedChild(j), source, kinds)
				}
				continue
			}
			collectTopLevelKind(child, source, kinds)
		}
		return
	}
	if kind == "" {
		return
	}
	if nameNode := node.ChildByFieldName("name"); nameNode != nil {
		kinds[nodeText(nameNode, source)] = kind
	}
}

// hierarchyRefID builds the entity ID for an `extends`/`implements` target whose
// kind is fixed by syntactic position (D2), routed through NewCodeEntity so the
// kind and SystemSlug segments match the definition (D1). The defining file is
// resolved via a relative import (D3); a bare/`node_modules` import stays
// external; an unimported name falls back to the current file (same-file base
// type), staying inert if no such entity exists.
func (p *Parser) hierarchyRefID(name string, kind ast.CodeEntityType, fromRelPath string) string {
	name = cleanTSTypeName(name)
	if name == "" {
		return ""
	}
	if isTSBuiltinType(name) {
		return "builtin:" + name
	}
	if strings.Contains(name, ".") {
		return "external:" + name // e.g. React.Component / NS.Type
	}
	if scope, _, found, inert := p.namespaceType(name); inert {
		return "" // a merged namespace body's local: not an entity
	} else if found {
		// A sibling in an enclosing namespace shadows imports and module-level
		// types; the kind stays positional (D2).
		return ast.NewScopedCodeEntity(p.authority, p.detectLanguage(fromRelPath), p.project, kind, scope, name, fromRelPath).ID
	}
	if rel, origin, ok := p.resolveTSImport(name, fromRelPath); ok {
		return ast.NewCodeEntity(p.authority, p.detectLanguage(rel), p.project, kind, origin, rel).ID
	}
	if _, imported := p.importBindings[name]; imported {
		return "external:" + name // bare specifier or unresolved relative import
	}
	return ast.NewCodeEntity(p.authority, p.detectLanguage(fromRelPath), p.project, kind, name, fromRelPath).ID
}

// typeRefID builds the entity ID for an unknown-kind reference (a parameter or
// return type). Its kind is not knowable from position, so it resolves against
// a SAME-FILE definition via the local-kind table (D5), or, for a name imported
// from an in-tree module, against the declaration that module exports under
// the imported name (#850). A confirmed binding shadows a built-in of the same
// name (`import { Map } from './model'`). Where nothing establishes the kind,
// it keeps the historical local construction (inert if no entity exists).
//
// shortcut: only a type the imported file itself declares and exports
// resolves; a re-export barrel (`export * from`, `export { X } from`) stays
// inert. Upgrade when a measured corpus shows barrel-file signatures missing
// from code_impact.
func (p *Parser) typeRefID(name, fromRelPath string) string {
	name = cleanTSTypeName(name)
	if name == "" {
		return ""
	}
	if strings.Contains(name, ".") {
		return "external:" + name
	}
	lang := p.detectLanguage(fromRelPath)
	if scope, kind, found, inert := p.namespaceType(name); inert {
		return "" // a merged namespace body's local: not an entity
	} else if found {
		return ast.NewScopedCodeEntity(p.authority, lang, p.project, kind, scope, name, fromRelPath).ID
	}
	if kind, ok := p.localKinds[name]; ok {
		return ast.NewCodeEntity(p.authority, lang, p.project, kind, name, fromRelPath).ID
	}
	if rel, origin, ok := p.resolveSignatureImport(name, fromRelPath); ok {
		if decl, found := p.importedType(name, origin, rel); found {
			return ast.NewCodeEntity(p.authority, p.detectLanguage(rel), p.project, decl.kind, decl.name, rel).ID
		}
	}
	if isTSBuiltinType(name) {
		return "builtin:" + name
	}
	return ast.NewCodeEntity(p.authority, lang, p.project, ast.TypeType, name, fromRelPath).ID
}

// resolveSignatureImport is resolveTSImport for a parameter or return type: a
// relative specifier with an explicit extension (`./model.js`, Node ESM /
// nodenext) first names the file TypeScript would pick, its TypeScript source
// before the emitted JS, ahead of extensionless probing, which would look for
// `model.js.ts`. Only signatures use it: they confirm the export (importedType),
// while `extends`/`implements` and calls keep the extensionless resolver.
func (p *Parser) resolveSignatureImport(name, fromRelPath string) (relPath, origin string, ok bool) {
	if b, imported := p.importBindings[name]; imported && strings.HasPrefix(b.spec, ".") {
		joined := path.Join(path.Dir(filepath.ToSlash(fromRelPath)), b.spec)
		subs, explicit := tsExplicitExtensions[path.Ext(joined)]
		if explicit && joined != ".." && !strings.HasPrefix(joined, "../") {
			stem := strings.TrimSuffix(joined, path.Ext(joined))
			for _, ext := range subs {
				if cand := stem + ext; ast.FileExists(p.repoRoot, filepath.Join(p.repoRoot, filepath.FromSlash(cand))) {
					return filepath.FromSlash(cand), b.origin, true
				}
			}
		}
	}
	return p.resolveTSImport(name, fromRelPath)
}

// importedType returns the type declaration the module at rel exports under
// the name the local binding imports: the default export for a default import.
func (p *Parser) importedType(local, origin, rel string) (exportedType, bool) {
	if _, isDefault := p.defaultImports[local]; isDefault {
		origin = "default"
	}
	decl, found := p.moduleInfo(rel).types[origin]
	return decl, found
}

// resolveTSImport resolves an imported name to (definingRelPath, originName) when
// it is bound to an in-tree relative module. Returns ok=false for unimported
// names and for bare/`node_modules` specifiers (which stay external/inert).
func (p *Parser) resolveTSImport(name, fromRelPath string) (relPath, origin string, ok bool) {
	b, imported := p.importBindings[name]
	if !imported {
		return "", "", false
	}
	rel, ok := p.resolveTSModulePath(b.spec, fromRelPath)
	if !ok {
		return "", "", false
	}
	return rel, b.origin, true
}

// resolveTSModulePath resolves a relative module specifier (e.g. "./util"), as
// written in fromRelPath, to an in-tree file: a same-named source file first,
// then a directory index. Factored out of resolveTSImport so calls.go's
// namespace- and default-import resolution — which key off a raw specifier, not
// a name bound in importBindings — share the identical probe order instead of a
// parallel copy that could drift from it.
//
// A specifier that resolves OUTSIDE repoRoot (`../../shared/util` walking
// above the watch root) is rejected before ever reaching FileExists: ast-source
// only watches paths under repoRoot, so a match there is neither in-tree (it
// will never be ingested, so any edge to it dangles) nor a package dependency
// — it could only ever be a coincidental hit against an unrelated file (e.g. a
// sibling checkout on disk), which is exactly the kind of guess the design
// forbids. path.Join already fully normalizes `spec` against `dir`, so a
// single post-join prefix check catches every escaping form regardless of how
// many intermediate ".." segments were written or how deep `dir` is.
//
// A non-relative specifier resolves only through a path alias (aliases.go):
// tsconfig/jsconfig `paths`, then SvelteKit's `$lib`; a bare package stays
// unresolved.
func (p *Parser) resolveTSModulePath(spec, fromRelPath string) (relPath string, ok bool) {
	if !strings.HasPrefix(spec, ".") {
		return p.resolveTSAlias(spec, fromRelPath)
	}
	dir := path.Dir(filepath.ToSlash(fromRelPath))
	return p.probeTSModule(path.Join(dir, spec))
}

// probeTSModule resolves joined, a normalized repo-root-relative module path
// without extension, to an in-tree file: a same-named source file first, then
// a directory index. A path above the root never resolves.
func (p *Parser) probeTSModule(joined string) (relPath string, ok bool) {
	if joined == ".." || strings.HasPrefix(joined, "../") {
		return "", false
	}
	for _, ext := range tsExtensions {
		if cand := joined + ext; ast.FileExists(p.repoRoot, filepath.Join(p.repoRoot, filepath.FromSlash(cand))) {
			return filepath.FromSlash(cand), true
		}
	}
	for _, ext := range tsExtensions {
		if cand := path.Join(joined, "index"+ext); ast.FileExists(p.repoRoot, filepath.Join(p.repoRoot, filepath.FromSlash(cand))) {
			return filepath.FromSlash(cand), true
		}
	}
	return "", false
}

// cleanTSTypeName trims whitespace, a leading `:` (return-type annotations), and
// generic type parameters, leaving the bare type name.
func cleanTSTypeName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimPrefix(name, ":")
	name = strings.TrimSpace(name)
	if idx := strings.IndexAny(name, "<[|&"); idx > 0 {
		name = strings.TrimSpace(name[:idx])
	}
	return name
}

// findChild returns the first direct child of the given type, or nil.
func findChild(node *sitter.Node, typ string) *sitter.Node {
	for i := 0; i < int(node.NamedChildCount()); i++ {
		if node.NamedChild(i).Type() == typ {
			return node.NamedChild(i)
		}
	}
	return nil
}
