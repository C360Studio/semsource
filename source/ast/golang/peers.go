package golang

import (
	goast "go/ast"
	"os"
	"path/filepath"
	"strings"

	"github.com/c360studio/semsource/source/ast"
)

// View is a read-only snapshot of the Go declarations one source path's index
// admitted: its root module path and, per admitted package of that root module,
// the declarations a caller in another repository can link to, each with the ID
// that index published (go-cross-repository-call-edges D2). A View is never
// mutated after BuildView returns, so any goroutine may read it.
type View struct {
	ModulePath string
	Packages   map[string]*PeerPackage // by import path
}

// PeerPackage is one admitted package of a View.
type PeerPackage struct {
	Name  string               // the package name every candidate file agrees on
	Funcs map[string]PeerFunc  // functions with exactly one eligible declaration
	Types map[string]*PeerType // types declared once, unconstrained
}

// PeerFunc is a uniquely declared package function: its admitted ID and its
// declared results, expanded per name. A result that names no type of the
// View has a zero PeerTypeRef, so arity still counts.
type PeerFunc struct {
	ID      string
	Results []PeerTypeRef
}

// PeerType is a type's directly declared fields (named types of the View
// only) and the admitted ID of each method declared directly on it.
type PeerType struct {
	Fields  map[string]PeerTypeRef
	Methods map[string]string
}

// PeerTypeRef names a type of a View: its package and its name. A type's
// declaring repository travels with it, so a same-named type of the caller
// can never capture it (D3).
type PeerTypeRef struct {
	Pkg  *PeerPackage
	Name string
}

// PeerLookup returns the package another indexed repository serves at an
// import path, or nil. The owning source answers it from one synchronized
// read of its peers' views per pass (D2).
type PeerLookup func(importPath string) *PeerPackage

// SetPeers installs the lookup call resolution consults for an import the
// caller's own module has no package for (D1); nil disables it.
func (p *Parser) SetPeers(lookup PeerLookup) {
	p.peers = lookup
}

// BuildView snapshots the Go declarations of results, the folded results of
// one full pass, keeping only what that pass published: a function, method or
// type is kept when the pass published the ID this parser mints for it from
// the same file, so a declaration folded onto another file's ID, or stripped
// by a cap, is left out, and a field hop exists only on a published type. Only
// packages of the root module (no nested go.mod in between) are served. It
// reads this parser's package scans, so the owner calls it under its parse
// lock.
//
// ok is false when a file the pass parsed has changed since (an edit inside
// the pass): the scans would describe declarations the pass never indexed, so
// the candidate is withheld and the owner keeps its previous view. A nil View
// with ok means the root declares no module.
func (p *Parser) BuildView(results []*ast.ParseResult) (view *View, ok bool) {
	saved := p.peers
	p.peers = nil // the owner's own bindings never consult its peers
	defer func() { p.peers = saved }()

	root := p.moduleOrigin(".")
	if root.modulePath == "" || root.moduleDir != "." {
		return nil, true
	}
	admitted, dirs, parsed := passFacts(results)

	view = &View{ModulePath: root.modulePath, Packages: make(map[string]*PeerPackage)}
	byDir := make(map[string]*PeerPackage)
	scans := make(map[string]pkgTypesEntry)
	for dir := range dirs {
		origin := p.moduleOrigin(dir)
		if origin.moduleDir != "." || origin.modulePath != root.modulePath || !p.admitsDir(dir) {
			continue // a nested module, or a directory the walk skips
		}
		scan := p.packageScan(dir)
		if scan.pkgName == "" {
			continue
		}
		pkg := &PeerPackage{Name: scan.pkgName, Funcs: make(map[string]PeerFunc), Types: make(map[string]*PeerType)}
		importPath := root.modulePath
		if dir != "." {
			importPath += "/" + filepath.ToSlash(dir)
		}
		view.Packages[importPath] = pkg
		byDir[dir] = pkg
		scans[dir] = scan
	}

	bind := func(t goDeclType) PeerTypeRef {
		dir := filepath.Dir(t.fromRel)
		if t.qual != "" {
			path, ok := p.uniqueBinding(t.qual, t.imports, t.fromRel)
			if !ok {
				return PeerTypeRef{}
			}
			if dir, ok = p.methodImportDir(path, t.fromRel); !ok {
				return PeerTypeRef{}
			}
		}
		if pkg := byDir[dir]; pkg != nil {
			return PeerTypeRef{Pkg: pkg, Name: t.name}
		}
		return PeerTypeRef{} // outside this module, or not admitted
	}
	for dir, pkg := range byDir {
		p.fillPeerPackage(pkg, scans[dir], admitted, bind)
	}
	if !p.unchangedSincePass(parsed, byDir) {
		return nil, false
	}
	return view, true
}

// passFacts reads a folded pass's results: each published ID with the file it
// was published from, the directories of its production files, and each such
// file's content hash as parsed.
func passFacts(results []*ast.ParseResult) (admitted map[string]string, dirs map[string]bool, parsed map[string]string) {
	admitted = make(map[string]string)
	dirs = make(map[string]bool)
	parsed = make(map[string]string)
	for _, r := range results {
		if r == nil {
			continue
		}
		for _, e := range r.Entities {
			if e != nil {
				admitted[e.ID] = e.Path
			}
		}
		if strings.HasSuffix(r.Path, ".go") && !strings.HasSuffix(r.Path, "_test.go") {
			dirs[filepath.Dir(r.Path)] = true
			parsed[r.Path] = r.Hash
		}
	}
	return admitted, dirs, parsed
}

// unchangedSincePass reports whether every production file of a served
// package still has the bytes the pass parsed (parsed: file -> content hash).
// It runs after the view's scans, so an edit landing between the parse and
// the scan is seen; a file that changed, or vanished, withholds the view.
func (p *Parser) unchangedSincePass(parsed map[string]string, byDir map[string]*PeerPackage) bool {
	for rel, hash := range parsed {
		if _, served := byDir[filepath.Dir(rel)]; !served {
			continue
		}
		content, err := os.ReadFile(filepath.Join(p.repoRoot, rel))
		if err != nil || ast.ComputeHash(content) != hash {
			return false
		}
	}
	return true
}

// fillPeerPackage records a package's uniquely declared functions and its
// unambiguous types, keeping only the IDs the pass admitted.
func (p *Parser) fillPeerPackage(pkg *PeerPackage, scan pkgTypesEntry, admitted map[string]string, bind func(goDeclType) PeerTypeRef) {
	for name, decls := range scan.funcDecls {
		fn, ok := uniqueFunc(decls)
		if !ok {
			continue
		}
		id := ast.NewCodeEntity(p.authority, "golang", p.project, ast.TypeFunction, name, fn.rel).ID
		if admitted[id] == fn.rel {
			pkg.Funcs[name] = PeerFunc{ID: id, Results: p.peerResults(fn, bind)}
		}
	}
	for name, decl := range scan.decls {
		if scan.ambiguousTypes[name] {
			continue
		}
		if id := ast.NewCodeEntity(p.authority, "golang", p.project, goTypeKind(decl.spec.Type), name, decl.rel).ID; admitted[id] != decl.rel {
			continue // folded or capped: its fields and methods are no hop
		}
		pt := &PeerType{Methods: make(map[string]string)}
		for method, def := range scan.methods[name] {
			if def == "" {
				continue // competing or constrained declarations
			}
			id := ast.NewScopedCodeEntity(p.authority, "golang", p.project, ast.TypeMethod, []string{name}, method, def).ID
			if admitted[id] == def {
				pt.Methods[method] = id
			}
		}
		if fields := scan.fields[name]; fields != nil {
			pt.Fields = make(map[string]PeerTypeRef, len(fields))
			for field, ft := range fields {
				if ref := bind(ft); ref.Pkg != nil {
					pt.Fields[field] = ref
				}
			}
		}
		pkg.Types[name] = pt
	}
}

// peerResults binds fn's declared results, expanded per name, to types of the
// View; an unsupported result keeps its position as a zero PeerTypeRef.
func (p *Parser) peerResults(fn goFuncDecl, bind func(goDeclType) PeerTypeRef) []PeerTypeRef {
	if fn.ft.Results == nil {
		return nil
	}
	var out []PeerTypeRef
	for _, f := range fn.ft.Results.List {
		ref := PeerTypeRef{}
		if t, ok := declaredType(f.Type, fn.imports, fn.rel); ok {
			ref = bind(t)
		}
		for range max(len(f.Names), 1) {
			out = append(out, ref)
		}
	}
	return out
}

// hasLocalPackage reports whether the caller's repository has a package in
// dir: the existing package scan finds a production Go file there. A directory
// inferred from the caller's module prefix alone has none (D1).
func (p *Parser) hasLocalPackage(dir string) bool {
	return len(p.packageScan(dir).symbols) > 0
}

// peerPackageFor returns the package another indexed repository serves at
// importPath, as seen from the file fromRel, or nil. A package the caller's own
// module has is local and never a peer's, even when the symbol it is asked for
// is missing or ineligible there (D1).
func (p *Parser) peerPackageFor(importPath, fromRel string) *PeerPackage {
	if p.peers == nil {
		return nil
	}
	if dir, ok := p.inRepoImportDir(importPath, fromRel); ok && p.hasLocalPackage(dir) {
		return nil
	}
	return p.peers(importPath)
}

// peerFuncID resolves a package-qualified call `qual.name` against a peer:
// the qualifier must bind through exactly one of the file's imports and the
// import must be served by a peer (served). The ID is set only when the peer
// admitted exactly one eligible declaration of name (D1). path is the bound
// import path, the one an unresolved marker names.
func (p *Parser) peerFuncID(qual, name, filePath string) (id, path string, served bool) {
	if p.peers == nil {
		return "", "", false
	}
	path, ok := p.uniqueBinding(qual, p.importSpecs, filePath)
	if !ok {
		return "", "", false
	}
	pkg := p.peerPackageFor(path, filePath)
	if pkg == nil {
		return "", "", false
	}
	return pkg.Funcs[name].ID, path, true
}

// peerInitializer finds the peer function a local's initializer `q.F(...)`
// calls, when q binds uniquely to an import a peer serves (D3).
func (p *Parser) peerInitializer(call *goast.CallExpr, filePath string) (PeerFunc, bool) {
	if p.peers == nil {
		return PeerFunc{}, false
	}
	sel, ok := call.Fun.(*goast.SelectorExpr)
	if !ok {
		return PeerFunc{}, false
	}
	q, ok := sel.X.(*goast.Ident)
	if !ok || q.Obj != nil {
		return PeerFunc{}, false
	}
	path, ok := p.uniqueBinding(q.Name, p.importSpecs, filePath)
	if !ok {
		return PeerFunc{}, false
	}
	pkg := p.peerPackageFor(path, filePath)
	if pkg == nil {
		return PeerFunc{}, false
	}
	fn, ok := pkg.Funcs[sel.Sel.Name]
	return fn, ok
}

// typeLoc is where a type is declared: a directory of the caller's
// repository, or a package a peer admitted (D3).
type typeLoc struct {
	dir  string
	peer *PeerPackage
}

// locateType places t. A type already carrying its peer package stays there.
// Otherwise the caller's local rule (typeDir or uniqueTypeDir) decides, unless
// t's qualifier binds to an import the caller's module has no package for and
// a peer serves (D1).
func (p *Parser) locateType(t goDeclType, local func(goDeclType) (string, bool)) (typeLoc, bool) {
	if t.peer != nil {
		return typeLoc{peer: t.peer}, true
	}
	dir, ok := local(t)
	if t.qual == "" || p.peers == nil || (ok && p.hasLocalPackage(dir)) {
		return typeLoc{dir: dir}, ok
	}
	if path, bound := p.uniqueBinding(t.qual, t.imports, t.fromRel); bound {
		if pkg := p.peerPackageFor(path, t.fromRel); pkg != nil {
			return typeLoc{peer: pkg}, true
		}
	}
	return typeLoc{dir: dir}, ok
}

// peerFields returns the declared fields of a peer type as goDeclTypes that
// carry their peer package.
func peerFields(pkg *PeerPackage, name string) (map[string]goDeclType, bool) {
	pt := pkg.Types[name]
	if pt == nil {
		return nil, false
	}
	fields := make(map[string]goDeclType, len(pt.Fields))
	for f, ref := range pt.Fields {
		fields[f] = goDeclType{name: ref.Name, peer: ref.Pkg}
	}
	return fields, true
}

// fieldsAt returns the directly declared fields of type name at loc. withTests
// applies to a directory of the caller's own package only (declaredFields).
func (p *Parser) fieldsAt(loc typeLoc, name string, withTests bool) (map[string]goDeclType, bool) {
	if loc.peer != nil {
		return peerFields(loc.peer, name)
	}
	return p.declaredFields(name, loc.dir, withTests)
}

// peerResult types a local from a peer function's declared result at pos,
// when its results number exactly n.
func peerResult(fn PeerFunc, pos, n int) (goDeclType, bool) {
	if len(fn.Results) != n || fn.Results[pos].Pkg == nil {
		return goDeclType{}, false
	}
	r := fn.Results[pos]
	return goDeclType{name: r.Name, peer: r.Pkg}, true
}
