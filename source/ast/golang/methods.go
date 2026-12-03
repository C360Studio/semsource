package golang

import (
	goast "go/ast"
	"path/filepath"
	"strings"

	"github.com/c360studio/semsource/source/ast"
)

// goDeclType is a named type as a declaration writes it: a bare name in the
// declaring file's package, or a name behind a package qualifier. imports and
// fromRel are the declaring file's, against which the qualifier binds to an
// in-repo package directory (go-method-call-edges D2).
type goDeclType struct {
	name    string
	qual    string // "" = the declaring file's own package
	imports []goImport
	fromRel string
}

// goImport is one import spec: its explicit name ("" when unaliased, "_" or
// "." for blank and dot imports) and its path.
type goImport struct {
	name string
	path string
}

// fileImports maps each import's local name (alias, else the last path
// segment) to its import path. It serves package-function calls and their
// `external:` markers; method resolution binds qualifiers strictly instead
// (see resolveQualifier).
func fileImports(f *goast.File) map[string]string {
	m := make(map[string]string, len(f.Imports))
	for _, imp := range f.Imports {
		importPath := strings.Trim(imp.Path.Value, `"`)
		var localName string
		if imp.Name != nil && imp.Name.Name != "." && imp.Name.Name != "_" {
			localName = imp.Name.Name
		} else {
			parts := strings.Split(importPath, "/")
			localName = parts[len(parts)-1]
		}
		m[localName] = importPath
	}
	return m
}

// importSpecs lists a file's imports with their explicit names.
func importSpecs(f *goast.File) []goImport {
	specs := make([]goImport, 0, len(f.Imports))
	for _, imp := range f.Imports {
		spec := goImport{path: strings.Trim(imp.Path.Value, `"`)}
		if imp.Name != nil {
			spec.name = imp.Name.Name
		}
		specs = append(specs, spec)
	}
	return specs
}

// declaredType reads a written type: `T`, `*T`, `pkg.T` or `*pkg.T`. Any other
// form (slice, map, func, chan, literal interface or struct, generic
// instantiation) has no method table to look in and reports false.
func declaredType(expr goast.Expr, imports []goImport, fromRel string) (goDeclType, bool) {
	switch t := expr.(type) {
	case *goast.StarExpr:
		return declaredType(t.X, imports, fromRel)
	case *goast.Ident:
		return goDeclType{name: t.Name, imports: imports, fromRel: fromRel}, true
	case *goast.SelectorExpr:
		x, ok := t.X.(*goast.Ident)
		if !ok {
			return goDeclType{}, false
		}
		return goDeclType{name: t.Sel.Name, qual: x.Name, imports: imports, fromRel: fromRel}, true
	}
	return goDeclType{}, false
}

// resolveQualifier binds a package qualifier to an import path the way the
// compiler does, or reports false: a blank or dot import binds no name; an
// explicit alias binds its own name; an unaliased import binds the name its
// package declares, which is known only for an admitted in-repo package and
// must be unique. An unaliased external import is never guessed from its path.
func (p *Parser) resolveQualifier(qual string, imports []goImport, fromRel string) (string, bool) {
	var found string
	matches := 0
	for _, imp := range imports {
		switch imp.name {
		case "_", ".":
			continue
		case "":
			dir, ok := p.inRepoImportDir(imp.path, fromRel)
			if ok && p.admitsDir(dir) && p.packageScan(dir).pkgName == qual {
				found = imp.path
				matches++
			}
		default:
			if imp.name == qual {
				return imp.path, true
			}
		}
	}
	return found, matches == 1
}

// typeDir is the repo-relative package directory declaring t, admitted by the
// source walk; an external, unbound or excluded package reports false.
func (p *Parser) typeDir(t goDeclType) (string, bool) {
	if t.qual == "" {
		return filepath.Dir(t.fromRel), true
	}
	path, ok := p.resolveQualifier(t.qual, t.imports, t.fromRel)
	if !ok {
		return "", false
	}
	dir, ok := p.inRepoImportDir(path, t.fromRel)
	if !ok || !p.admitsDir(dir) {
		return "", false
	}
	return dir, true
}

// admitsDir applies the owning source's walk rules to a package directory, so
// no lookup reaches a declaration the walk never publishes (D1). Without an
// admission rule every in-root directory is admitted.
func (p *Parser) admitsDir(dir string) bool {
	if p.admitDir == nil {
		return true
	}
	if p.memo == nil {
		return p.admitDir(dir)
	}
	ok, seen := p.memo.admits[dir]
	if !seen {
		ok = p.admitDir(dir)
		p.memo.admits[dir] = ok
	}
	return ok
}

// parseMemo holds directory answers for the file being parsed: a package's
// declarations, a directory's module and its admission are read once per
// ParseFile, not once per call site. Each ParseFile starts empty, so a watch
// edit between two parses is always seen.
type parseMemo struct {
	scans   map[string]pkgTypesEntry
	origins map[string]modOrigin
	admits  map[string]bool
}

func newParseMemo() *parseMemo {
	return &parseMemo{
		scans:   make(map[string]pkgTypesEntry),
		origins: make(map[string]modOrigin),
		admits:  make(map[string]bool),
	}
}

// SetDirAdmission installs the owning source's directory admission rule:
// admit reports whether the walk indexes the repo-relative directory dir.
func (p *Parser) SetDirAdmission(admit func(dir string) bool) {
	p.admitDir = admit
}

// typedParams collects the receiver and parameter fields of fn and of every
// function literal in its body: the only declarations whose written type types
// a method call's receiver (D2). A generic function, or a method on a generic
// type, yields none, since a parameter's type may name a type parameter (D4).
//
// shortcut: generic functions resolve no method calls at all, even on
// non-generic parameters; track type-parameter names when a measured miss asks.
func typedParams(fn *goast.FuncDecl) map[*goast.Field]bool {
	if fn.Type.TypeParams != nil {
		return nil
	}
	set := make(map[*goast.Field]bool)
	if fn.Recv != nil {
		for _, f := range fn.Recv.List {
			if genericReceiver(f.Type) {
				return nil // e.g. (s *Set[T]): T may type a parameter
			}
			set[f] = true
		}
	}
	add := func(ft *goast.FuncType) {
		if ft.Params == nil {
			return
		}
		for _, f := range ft.Params.List {
			set[f] = true
		}
	}
	add(fn.Type)
	if fn.Body != nil {
		goast.Inspect(fn.Body, func(n goast.Node) bool {
			if lit, ok := n.(*goast.FuncLit); ok {
				add(lit.Type)
			}
			return true
		})
	}
	return set
}

// genericReceiver reports a receiver on an instantiated generic type.
func genericReceiver(expr goast.Expr) bool {
	if s, ok := expr.(*goast.StarExpr); ok {
		expr = s.X
	}
	switch expr.(type) {
	case *goast.IndexExpr, *goast.IndexListExpr:
		return true
	}
	return false
}

// resolveMethodCall returns the entity ID of the method a selector call
// reaches, or "" when it cannot be confirmed. The chain must start at an ident
// bound to one of params, whose written type is a package-level type of this
// file's own package or an import-qualified type, follow only fields declared
// directly on each type, and end at a method declared directly on the final
// type, in this package or an admitted in-repo import (D1-D3). Promotion,
// interfaces, external, local, ambiguous and unknown types all report "" (D4).
func (p *Parser) resolveMethodCall(sel *goast.SelectorExpr, params map[*goast.Field]bool, filePath string) string {
	var path []string // field names, outermost last
	x := sel.X
	for {
		s, ok := x.(*goast.SelectorExpr)
		if !ok {
			break
		}
		path = append(path, s.Sel.Name)
		x = s.X
	}
	base, ok := x.(*goast.Ident)
	if !ok || base.Obj == nil || base.Obj.Kind != goast.Var {
		return ""
	}
	field, ok := base.Obj.Decl.(*goast.Field)
	if !ok || !params[field] {
		return ""
	}
	t, ok := p.paramType(field.Type, filePath)
	if !ok {
		return ""
	}
	for i := len(path) - 1; i >= 0; i-- {
		dir, ok := p.typeDir(t)
		if !ok {
			return ""
		}
		scan := p.packageScan(dir)
		if scan.ambiguousTypes[t.name] {
			return ""
		}
		if t, ok = scan.fields[t.name][path[i]]; !ok {
			return ""
		}
	}
	dir, ok := p.typeDir(t)
	if !ok {
		return ""
	}
	def := p.packageScan(dir).methods[t.name][sel.Sel.Name]
	if def == "" { // absent, or declared in competing files (build variants)
		return ""
	}
	return ast.NewScopedCodeEntity(p.authority, "golang", p.project, ast.TypeMethod, []string{t.name}, sel.Sel.Name, def).ID
}

// paramType reads a receiver's or parameter's written type in the file being
// parsed. An unqualified name must denote a package-level type of the package
// the directory scan describes: a type declared inside a function (its object
// is not the file scope's) or a file of another package in the same directory
// (an external `p_test`) reports false.
func (p *Parser) paramType(expr goast.Expr, filePath string) (goDeclType, bool) {
	t, ok := declaredType(expr, p.importSpecs, filePath)
	if !ok || t.qual != "" {
		return t, ok
	}
	for {
		s, isStar := expr.(*goast.StarExpr)
		if !isStar {
			break
		}
		expr = s.X
	}
	id, _ := expr.(*goast.Ident) // declaredType reported an unqualified name
	if id == nil {
		return goDeclType{}, false
	}
	if id.Obj != nil && (p.fileScope == nil || p.fileScope.Lookup(t.name) != id.Obj) {
		return goDeclType{}, false
	}
	if p.packageScan(filepath.Dir(filePath)).pkgName != p.filePkg {
		return goDeclType{}, false
	}
	return t, true
}
