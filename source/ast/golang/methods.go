package golang

import (
	goast "go/ast"
	"path/filepath"
	"strings"

	"github.com/c360studio/semsource/source/ast"
)

// goDeclType is a named type as a declaration writes it: a bare name in the
// declaring file's package, or a name qualified by an import path. fromRel is
// the declaring file, against which the import path resolves to an in-repo
// package directory (go-method-call-edges D2).
type goDeclType struct {
	name    string
	pkgPath string // "" = the declaring file's own package
	fromRel string
}

// fileImports maps each import's local name (alias, else the last path
// segment) to its import path.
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

// declaredType reads a written type: `T`, `*T`, `pkg.T` or `*pkg.T`. Any other
// form (slice, map, func, chan, literal interface or struct, generic
// instantiation) has no method table to look in and reports false.
func declaredType(expr goast.Expr, imports map[string]string, fromRel string) (goDeclType, bool) {
	switch t := expr.(type) {
	case *goast.StarExpr:
		return declaredType(t.X, imports, fromRel)
	case *goast.Ident:
		return goDeclType{name: t.Name, fromRel: fromRel}, true
	case *goast.SelectorExpr:
		x, ok := t.X.(*goast.Ident)
		if !ok {
			return goDeclType{}, false
		}
		path, ok := imports[x.Name]
		if !ok {
			return goDeclType{}, false
		}
		return goDeclType{name: t.Sel.Name, pkgPath: path, fromRel: fromRel}, true
	}
	return goDeclType{}, false
}

// typeDir is the repo-relative package directory declaring t; an external
// import reports false.
func (p *Parser) typeDir(t goDeclType) (string, bool) {
	if t.pkgPath == "" {
		return filepath.Dir(t.fromRel), true
	}
	return p.inRepoImportDir(t.pkgPath, t.fromRel)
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
// bound to one of params, follow only fields declared directly on each type,
// and end at a method declared directly on the final type, in this package or
// an in-repo import (D1-D3). Promotion, interfaces, external and unknown types
// all report "" (D4).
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
	t, ok := declaredType(field.Type, p.importMap, filePath)
	if !ok {
		return ""
	}
	for i := len(path) - 1; i >= 0; i-- {
		dir, ok := p.typeDir(t)
		if !ok {
			return ""
		}
		if t, ok = p.packageScan(dir).fields[t.name][path[i]]; !ok {
			return ""
		}
	}
	dir, ok := p.typeDir(t)
	if !ok {
		return ""
	}
	def, ok := p.packageScan(dir).methods[t.name][sel.Sel.Name]
	if !ok {
		return ""
	}
	return ast.NewScopedCodeEntity(p.authority, "golang", p.project, ast.TypeMethod, []string{t.name}, sel.Sel.Name, def).ID
}
