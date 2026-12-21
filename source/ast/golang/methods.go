package golang

import (
	"context"
	goast "go/ast"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/c360studio/semsource/internal/buildoutput"
	"github.com/c360studio/semsource/internal/gitboundary"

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
	// peer is the package another indexed repository admitted that declares
	// the type; set, it locates the type alone (go-cross-repository-call-edges
	// D3).
	peer *PeerPackage
}

// goImport is one import spec: its explicit name ("" when unaliased, "_" or
// "." for blank and dot imports) and its path.
type goImport struct {
	name string
	path string
}

// fileImports maps each import's local name (alias, else the last path
// segment) to its import path: base's table, now read only for type
// references' markers (typeNameToEntityID). Function-kind calls refuse a key
// that provably does not bind (funcCallImport, #642); method resolution binds
// qualifiers strictly (see resolveQualifier).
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

// importSpecs lists a file's imports with their explicit names. The path
// literal is decoded as the compiler decodes it (an escape, a backquoted
// path); a literal that does not decode binds nothing (review round 10).
func importSpecs(f *goast.File) []goImport {
	specs := make([]goImport, 0, len(f.Imports))
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		spec := goImport{path: path}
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
			dir, ok := p.methodImportDir(imp.path, fromRel)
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
	dir, ok := p.methodImportDir(path, t.fromRel)
	if !ok || !p.admitsDir(dir) {
		return "", false
	}
	return dir, true
}

// admitsDir applies the owning source's walk rules to a package directory, so
// no lookup reaches a declaration the walk never publishes (D1). Without an
// admission rule every in-root directory is admitted.
func (p *Parser) admitsDir(dir string) bool {
	if p.memo == nil {
		return p.dirAdmitted(dir)
	}
	ok, seen := p.memo.admits[dir]
	if !seen {
		ok = p.dirAdmitted(dir)
		p.memo.admits[dir] = ok
	}
	return ok
}

// dirAdmitted applies the walk rules to dir. Every walk here (filepath.Walk
// under inroot.Walk) lists an in-root link to a directory without descending
// it, so a directory reached through a linked segment is never indexed. Past
// that, the owning source's rule decides; without one, the rule of this
// parser's own ParseDirectory: no path containing "vendor/", no nested git
// root, no Cargo output.
func (p *Parser) dirAdmitted(dir string) bool {
	dir = filepath.Clean(dir)
	if dir == "." {
		return true
	}
	if p.admitDir == nil && strings.Contains(filepath.ToSlash(dir)+"/", "vendor/") {
		return false
	}
	cur := p.repoRoot
	for _, seg := range strings.Split(filepath.ToSlash(dir), "/") {
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
		if p.admitDir == nil && (gitboundary.IsBoundary(cur) || buildoutput.IsCargoTarget(cur)) {
			return false
		}
	}
	return p.admitDir == nil || p.admitDir(dir)
}

// admitsFile reports whether the owning source publishes the symbols of the
// repo-relative file rel, which declares symbols of them (a per-file cap or
// an asset guard can publish its file entity only). Without a rule, all are.
func (p *Parser) admitsFile(rel string, symbols int) bool {
	if p.admitFile == nil {
		return true
	}
	if p.memo == nil {
		return p.admitFile(rel, symbols)
	}
	ok, seen := p.memo.files[rel]
	if !seen {
		ok = p.admitFile(rel, symbols)
		p.memo.files[rel] = ok
	}
	return ok
}

// SetFileAdmission installs the owning source's file admission rule: admit
// reports whether it publishes the symbols of the repo-relative file rel,
// which declares symbols of them.
func (p *Parser) SetFileAdmission(admit func(rel string, symbols int) bool) {
	p.admitFile = admit
}

// parseMemo holds directory answers for the file being parsed: a package's
// declarations, a directory's module and its admission are read once per
// ParseFile, not once per call site. Each ParseFile starts empty, so a watch
// edit between two parses is always seen.
type parseMemo struct {
	scans     map[string]pkgTypesEntry
	testScans map[string]testDeclEntry
	origins   map[string]modOrigin
	admits    map[string]bool
	files     map[string]bool // file admission answers, by repo-relative path

	// walk is the bulk walk's scope when this parse belongs to one; nil for a
	// watch or standalone parse (go-test-implementers D5).
	walk *ast.WalkScope
	// rel and imports are the parsed file's repo-relative path and imports,
	// which a recording walk's parse evaluates for peer ownership at its end
	// (recordInputs).
	rel     string
	imports []goImport
	// ctx is the parse's context, which importer discovery polls; err is the
	// first cancellation it met, which ParseFile returns.
	ctx context.Context
	err error
	// importers is the per-file importer map (module directory -> imported
	// directory -> importing directories) when walk is nil.
	importers map[string]map[string][]string
	// current holds, by repo-relative directory, the module directory that
	// holds it now, read without the module cache (currentModuleDir); modPaths
	// holds, by module directory, the module path read the same way
	// (currentModulePath). Both answer peer eligibility (approval ruling
	// 7529962718, round-4 ruling 7531034217).
	current  map[string]curModule
	modPaths map[string]curModule
	// replaces holds, by module directory, the module paths that module's
	// go.mod replaces (replacedPaths); workspace holds, by directory, whether
	// a go.work lies at or above it (underWorkspace).
	replaces  map[string]replaceSet
	workspace map[string]bool
	// failedScans is the walk's table of failed package scans (walkScan),
	// fetched once when the parse starts; nil outside a walk.
	failedScans *failedScans
}

func newParseMemo() *parseMemo {
	return &parseMemo{
		scans:     make(map[string]pkgTypesEntry),
		testScans: make(map[string]testDeclEntry),
		origins:   make(map[string]modOrigin),
		admits:    make(map[string]bool),
		files:     make(map[string]bool),
		importers: make(map[string]map[string][]string),
		current:   make(map[string]curModule),
		modPaths:  make(map[string]curModule),
		replaces:  make(map[string]replaceSet),
		workspace: make(map[string]bool),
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
// file's own package or an import-qualified type, or at a short-declared local
// localType types (go-local-receiver-call-edges D1), follow only fields declared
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
	var t goDeclType
	local := false
	switch decl := base.Obj.Decl.(type) {
	case *goast.Field:
		if !params[decl] {
			return ""
		}
		t, ok = p.paramType(decl.Type, filePath)
	case *goast.AssignStmt:
		if params == nil { // a generic function resolves nothing (typedParams)
			return ""
		}
		t, ok = p.localType(base, decl, params, filePath)
		local = true
	default:
		return ""
	}
	if !ok {
		return ""
	}
	// A typed local's path binds every qualifier uniquely in the file that
	// wrote it, and in an internal test reads the package's combined field
	// declarations at each same-package hop (go-local-receiver-call-edges
	// review round 1); the final method stays production-only.
	typeDir := p.typeDir
	if local {
		typeDir = p.uniqueTypeDir
	}
	testView := local && p.internalTest(filePath)
	for i := len(path) - 1; i >= 0; i-- {
		loc, ok := p.locateType(t, typeDir)
		if !ok {
			return ""
		}
		withTests := testView && loc.peer == nil && t.qual == "" && loc.dir == filepath.Dir(filePath)
		fields, ok := p.fieldsAt(loc, t.name, withTests)
		if !ok {
			return ""
		}
		if t, ok = fields[path[i]]; !ok {
			return ""
		}
	}
	loc, ok := p.locateType(t, typeDir)
	if !ok {
		return ""
	}
	return p.methodAt(loc, t.name, sel.Sel.Name)
}

// methodAt returns the ID of the method name declared directly on type
// typeName at loc: the ID a peer admitted (go-cross-repository-call-edges D1),
// or the caller's own definition, or "" when it cannot be confirmed.
func (p *Parser) methodAt(loc typeLoc, typeName, name string) string {
	if loc.peer != nil {
		if pt := loc.peer.Types[typeName]; pt != nil {
			return pt.Methods[name]
		}
		return ""
	}
	scan := p.packageScan(loc.dir)
	if scan.ambiguousTypes[typeName] { // the receiver type differs between builds
		return ""
	}
	def := scan.methods[typeName][name]
	if def == "" { // absent, or declared in competing or constrained files
		return ""
	}
	if !p.admitsFile(def, scan.symbols[def]) { // its symbols are never published
		return ""
	}
	return ast.NewScopedCodeEntity(p.authority, "golang", p.project, ast.TypeMethod, []string{typeName}, name, def).ID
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
