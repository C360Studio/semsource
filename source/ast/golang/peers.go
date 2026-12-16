package golang

import (
	goast "go/ast"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"sort"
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
	Name   string               // the package name every candidate file agrees on
	Funcs  map[string]PeerFunc  // functions with exactly one eligible declaration
	Types  map[string]*PeerType // types declared once, unconstrained
	Values map[string]string    // admitted ID of each constant and variable declared once, unconstrained
}

// PeerFunc is a uniquely declared package function: its admitted ID and its
// declared results, expanded per name. A result that names no type of the
// View has a zero PeerTypeRef, so arity still counts. A generic function has
// no Results, whose types its type parameters may name, so it types no local
// (link-cross-repo-go-uses D2).
type PeerFunc struct {
	ID      string
	Results []PeerTypeRef
}

// PeerType is a type's admitted ID ("" when another kind of declaration shares
// its name), its directly declared fields (named types of the View only) and
// the admitted ID of each method declared directly on it: in Methods for a
// plain type, in genericMethods for a generic one. Only the type checker's
// mapping reads genericMethods (peerID): the hand resolver cannot tell whether
// the version its caller compiles against has a generic type of that name
// (#755).
type PeerType struct {
	ID             string
	Fields         map[string]PeerTypeRef
	Methods        map[string]string
	genericMethods map[string]string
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
// caller's own module has no package for (D1), with rootModule, the module
// path the caller's root go.mod declared when read for this pass or parse
// (ReadRootModule). A nil lookup disables it.
func (p *Parser) SetPeers(lookup PeerLookup, rootModule string) {
	p.peers = lookup
	p.peerRoot = rootModule
	p.rootSupplied = true
}

// passDecls is what one walk parse of a production Go file read, carried on
// its ParseResult to the pass's BuildView: the declarations (bodies and object
// links dropped) and the directory of the module that held the file
// (go-cross-repository-call-edges R1-A).
type passDecls struct {
	decls     *goast.File
	moduleDir string
}

// passDeclsOf is rel's passDecls, or nil for a test or non-Go file. The parse
// is done with f, so its identifiers' object links can be dropped.
func (p *Parser) passDeclsOf(rel string, f *goast.File) *passDecls {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || filepath.IsAbs(rel) {
		return nil
	}
	// The module that holds the file now, read without the module cache; a
	// file whose module cannot be read is withheld with its directory
	// (moduleDir "?" is never the root's; round-5 ruling 7532080306).
	moduleDir, known := p.currentModuleDir(filepath.Dir(rel))
	if !known {
		moduleDir = "?"
	}
	return &passDecls{decls: declSkeleton(f), moduleDir: moduleDir}
}

// declSkeleton is f's package clause, build-constraint comments, imports,
// type declarations, constant and variable names and function signatures: what
// a package scan harvests.
func declSkeleton(f *goast.File) *goast.File {
	s := &goast.File{Package: f.Package, Name: f.Name, Imports: f.Imports}
	for _, g := range f.Comments {
		if g.Pos() >= f.Package {
			break
		}
		s.Comments = append(s.Comments, g)
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *goast.FuncDecl:
			fn := *d
			fn.Body, fn.Doc = nil, nil
			s.Decls = append(s.Decls, &fn)
		case *goast.GenDecl:
			switch d.Tok {
			case token.TYPE:
				s.Decls = append(s.Decls, d)
			case token.CONST, token.VAR:
				s.Decls = append(s.Decls, valueNames(d))
			}
		}
	}
	goast.Inspect(s, func(n goast.Node) bool {
		if id, ok := n.(*goast.Ident); ok {
			id.Obj = nil
		}
		return true
	})
	return s
}

// valueNames is the const or var declaration d with its names alone.
func valueNames(d *goast.GenDecl) *goast.GenDecl {
	out := &goast.GenDecl{TokPos: d.TokPos, Tok: d.Tok}
	for _, spec := range d.Specs {
		if vs, ok := spec.(*goast.ValueSpec); ok {
			out.Specs = append(out.Specs, &goast.ValueSpec{Names: vs.Names})
		}
	}
	return out
}

// BuildView snapshots the Go declarations one full pass indexed, from that
// pass's folded results alone: the declarations each walk parse carried
// (passDecls) and rootModule, the module path the pass read from the root
// go.mod before its walk (R2-A). It reads nothing from disk and no parser
// cache. A function, method, type, constant or variable is kept when the pass published the ID
// this parser mints for it from the same file, so a declaration folded onto
// another file's ID, or stripped by a cap, is left out, and a field hop exists
// only on a published type. A result without passDecls (the asset guard's
// file-only result) supplies nothing, and the rest of its package is served
// (R3-A). Only packages of the root module are served; a directory whose files
// disagree on their module serves none.
//
// The View claims rootModule even when it serves no package, so a root holding
// only tests or a go.mod still counts as an owner. Nil when rootModule is "".
func (p *Parser) BuildView(results []*ast.ParseResult, rootModule string) *View {
	if rootModule == "" {
		return nil
	}
	admitted, files, dirs := passInputs(results)

	view := &View{ModulePath: rootModule, Packages: make(map[string]*PeerPackage)}
	byDir := make(map[string]*PeerPackage)
	scans := make(map[string]pkgTypesEntry)
	names := make(map[string]string)
	for dir, rels := range dirs {
		sort.Strings(rels) // the directory order a package scan reads
		asts := make([]*goast.File, len(rels))
		for i, rel := range rels {
			asts[i] = files[rel].decls
		}
		scan := newPkgTypesEntry("")
		scan.harvestFiles(asts, rels)
		if scan.pkgName == "" {
			continue
		}
		importPath := rootModule
		if dir != "." {
			importPath += "/" + filepath.ToSlash(dir)
		}
		pkg := &PeerPackage{Name: scan.pkgName, Funcs: make(map[string]PeerFunc), Types: make(map[string]*PeerType), Values: make(map[string]string)}
		view.Packages[importPath] = pkg
		byDir[dir] = pkg
		scans[dir] = scan
		names[dir] = scan.pkgName
	}

	bind := func(t goDeclType) PeerTypeRef {
		dir := filepath.Dir(t.fromRel)
		if t.qual != "" {
			var bound bool
			if dir, bound = viewBinding(t.qual, t.imports, rootModule, names); !bound {
				return PeerTypeRef{}
			}
		}
		if pkg := byDir[dir]; pkg != nil {
			return PeerTypeRef{Pkg: pkg, Name: t.name}
		}
		return PeerTypeRef{} // outside this module, or not served
	}
	for dir, pkg := range byDir {
		p.fillPeerPackage(pkg, scans[dir], admitted, bind)
	}
	return view
}

// passInputs reads a folded pass's results: each published ID with the file
// it was published from, each root-module production file's passDecls, and
// those files by directory. A directory the pass saw in two modules is left
// out; a result without passDecls (file-only) supplies nothing.
func passInputs(results []*ast.ParseResult) (admitted map[string]string, files map[string]*passDecls, dirs map[string][]string) {
	admitted = make(map[string]string)
	files = make(map[string]*passDecls)
	dirs = make(map[string][]string)
	split := make(map[string]bool)
	for _, r := range results {
		if r == nil {
			continue
		}
		for _, e := range r.Entities {
			if e != nil {
				admitted[e.ID] = e.Path
			}
		}
		pd, ok := r.GoDecls.(*passDecls)
		if !ok || pd == nil {
			continue
		}
		dir := filepath.Dir(r.Path)
		if pd.moduleDir != "." {
			split[dir] = true
			continue
		}
		files[r.Path] = pd
		dirs[dir] = append(dirs[dir], r.Path)
	}
	for dir := range split {
		delete(dirs, dir)
	}
	return admitted, files, dirs
}

// viewBinding binds a type's qualifier the way the go tool does, from the
// pass's own facts: through exactly one of its file's imports, by explicit
// name or, unaliased, by the declared name of a served package of the root
// module. It returns that package's directory.
func viewBinding(qual string, imports []goImport, rootPath string, names map[string]string) (string, bool) {
	found, matches := "", 0
	for _, imp := range imports {
		dir, inModule := moduleDirOf(imp.path, rootPath)
		switch imp.name {
		case "_", ".":
			continue
		case "":
			if inModule && names[dir] == qual {
				found = dir
				matches++
			}
		default:
			if imp.name == qual {
				found = ""
				if inModule {
					found = dir
				}
				matches++
			}
		}
	}
	return found, matches == 1 && found != ""
}

// moduleDirOf maps an import path onto a directory of the module at rootPath.
func moduleDirOf(importPath, rootPath string) (string, bool) {
	if importPath == rootPath {
		return ".", true
	}
	if rest, ok := strings.CutPrefix(importPath, rootPath+"/"); ok {
		return filepath.FromSlash(rest), true
	}
	return "", false
}

// fillPeerPackage records a package's uniquely declared functions, constants
// and variables and its unambiguous types, keeping only the IDs the pass
// admitted.
func (p *Parser) fillPeerPackage(pkg *PeerPackage, scan pkgTypesEntry, admitted map[string]string, bind func(goDeclType) PeerTypeRef) {
	// once reports whether the package's own files declare name exactly once,
	// as any kind.
	once := func(name string) bool {
		return len(scan.funcDecls[name])+len(scan.valueDecls[name])+len(scan.typeCands[name]) == 1
	}
	for name, decls := range scan.funcDecls {
		if !once(name) || decls[0].constrained {
			continue
		}
		fn := decls[0]
		id := ast.NewCodeEntity(p.authority, "golang", p.project, ast.TypeFunction, name, fn.rel).ID
		if admitted[id] == fn.rel {
			pf := PeerFunc{ID: id}
			if !fn.generic {
				pf.Results = p.peerResults(fn, bind)
			}
			pkg.Funcs[name] = pf
		}
	}
	for name, decls := range scan.valueDecls {
		if !once(name) || decls[0].constrained {
			continue
		}
		v := decls[0]
		if id := ast.NewCodeEntity(p.authority, "golang", p.project, v.kind, name, v.rel).ID; admitted[id] == v.rel {
			pkg.Values[name] = id
		}
	}
	for name, decl := range scan.decls {
		if scan.ambiguousTypes[name] {
			continue
		}
		typeID := ast.NewCodeEntity(p.authority, "golang", p.project, goTypeKind(decl.spec.Type), name, decl.rel).ID
		if admitted[typeID] != decl.rel {
			continue // folded or capped: no target, and its fields and methods are no hop
		}
		pt := &PeerType{Methods: make(map[string]string), genericMethods: make(map[string]string)}
		if once(name) {
			pt.ID = typeID // otherwise no target, though its methods stay callable
		}
		methods, published := scan.methods[name], pt.Methods
		if decl.spec.TypeParams != nil {
			methods, published = scan.genericMethods[name], pt.genericMethods
		}
		for method, def := range methods {
			if def == "" {
				continue // competing or constrained declarations
			}
			id := ast.NewScopedCodeEntity(p.authority, "golang", p.project, ast.TypeMethod, []string{name}, method, def).ID
			if admitted[id] == def {
				published[method] = id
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

// localPackage reports whether the caller's repository has a package in
// dir: the existing package scan finds a production Go file there. A directory
// inferred from the caller's module prefix alone has none (D1). known is false
// when the scan could not read the directory or one of its files: ownership is
// then unknown, and no peer is chosen (round-5 ruling 7532080306).
func (p *Parser) localPackage(dir string) (present, known bool) {
	scan := p.packageScan(dir)
	if scan.failed {
		return false, false
	}
	return len(scan.symbols) > 0, true
}

// peerPackageFor returns the package another indexed repository serves at
// importPath, as seen from the file fromRel, or nil. A package the caller's own
// module has is local and never a peer's, even when the symbol it is asked for
// is missing or ineligible there (D1).
//
// The module cache may be stale, so the decision reads the current module
// evidence instead (importIsLocal); when that evidence cannot be read no peer
// is chosen (approval ruling 7529962718, round-4 ruling 7531034217).
func (p *Parser) peerPackageFor(importPath, fromRel string) *PeerPackage {
	if p.peers == nil {
		return nil
	}
	if local, known := p.importIsLocal(importPath, fromRel); local || !known {
		return nil
	}
	if p.importWithheld(importPath, fromRel) {
		return nil
	}
	return p.peers(importPath)
}

// importIsLocal reports whether the caller's repository has a package at
// importPath now: first the module the file fromRel belongs to, then, for a
// file of a nested module, the repository's root module, which a nested module
// reaches through a replace directive (graph review of 54bab86). known is false
// when the module evidence cannot be read.
//
// A go.work's use directives are not read here; its presence alone withholds
// every peer (importWithheld).
func (p *Parser) importIsLocal(importPath, fromRel string) (local, known bool) {
	modDir, ok := p.currentModuleDir(filepath.Dir(fromRel))
	if !ok || modDir == "" {
		return false, false // no module, or one that cannot be read
	}
	mods := []string{modDir}
	if modDir != "." {
		root, ok := p.currentModuleDir(".")
		if !ok {
			return false, false
		}
		if root == "." {
			mods = append(mods, ".")
		}
	}
	for _, m := range mods {
		if local, known := p.moduleHasImport(m, importPath); local || !known {
			return local, known
		}
	}
	return false, true
}

// replaceSet is one module's replacedPaths answer.
type replaceSet struct {
	olds  []string
	known bool
}

// importWithheld reports whether a call through importPath from the file
// fromRel is withheld from every other checkout by the round-6 fail-closed
// narrowing (ruling 7533520338): the file lies under a go.work, or its own
// module's go.mod replaces the import's module path or a slash-delimited
// parent of it, whatever the target or version. Evidence that cannot be read
// withholds too. Only presence and path coverage are read; which directory the
// go command would select is not decided.
func (p *Parser) importWithheld(importPath, fromRel string) bool {
	dir := filepath.Dir(fromRel)
	if p.underWorkspace(dir) {
		return true
	}
	modDir, ok := p.currentModuleDir(dir)
	if !ok {
		return true
	}
	if modDir == "" {
		return false // no module, so no replace; importIsLocal leaves it unknown
	}
	set, cached := replaceSet{}, false
	if p.memo != nil {
		set, cached = p.memo.replaces[modDir]
	}
	if !cached {
		olds, err := replacedPaths(p.repoRoot, filepath.Join(modDir, "go.mod"))
		set = replaceSet{olds: olds, known: err == nil}
		if p.memo != nil {
			p.memo.replaces[modDir] = set
		}
	}
	if !set.known {
		return true
	}
	for _, old := range set.olds {
		if _, under := moduleDirOf(importPath, old); under {
			return true
		}
	}
	return false
}

// importUnresolved reports whether a lookup through importPath from fromRel
// stays unresolved: the import is withheld (importWithheld) and is not a
// package directly in the caller's own module (ownModulePackage). Such a
// lookup gets neither another checkout's ID nor a caller-repository ID derived
// from the import path alone; independently established local packages still
// resolve. It reads only the caller's own evidence, so the answer is the same
// whether or not a peer is registered (go-local-fallback-honours-replace D1,
// #641); the impact note discloses the same-repository callers it withholds.
func (p *Parser) importUnresolved(importPath, fromRel string) bool {
	if !p.importWithheld(importPath, fromRel) {
		return false
	}
	return !p.ownModulePackage(importPath, fromRel)
}

// ownModulePackage reports whether importPath names a package directly in the
// module the file fromRel belongs to now: the go command always reads such a
// package from the main module, whatever a replace or workspace says. A nested
// module, or the root module seen from a nested one, is reached through a
// replace or workspace that may select another directory, so it does not count
// (graph review of 161d996).
func (p *Parser) ownModulePackage(importPath, fromRel string) bool {
	modDir, ok := p.currentModuleDir(filepath.Dir(fromRel))
	if !ok || modDir == "" {
		return false
	}
	modPath, ok := p.currentModulePath(modDir)
	if !ok {
		return false
	}
	dir, under := moduleDirOf(importPath, modPath)
	if !under {
		return false
	}
	dir = filepath.Join(modDir, dir)
	if owner, ok := p.currentModuleDir(dir); !ok || owner != modDir {
		return false
	}
	present, known := p.localPackage(dir)
	return present && known
}

// underWorkspace reports whether a go.work file lies in dir (repo-relative) or
// any directory above it, inside the root or above it, as the go command finds
// one; a lookup the operating system refused counts as one. Only presence is
// read (a stat), never the file.
func (p *Parser) underWorkspace(dir string) bool {
	if p.memo != nil {
		if w, ok := p.memo.workspace[dir]; ok {
			return w
		}
	}
	w := p.findWorkspace(dir)
	if p.memo != nil {
		p.memo.workspace[dir] = w
	}
	return w
}

// findWorkspace is underWorkspace without the per-parse memo.
//
// shortcut: the GOWORK environment variable (off, or a file elsewhere) is not
// consulted, and a go.work above the source root withholds every peer of that
// source without a log line; honour GOWORK and log the withholding if an
// operator's parent-directory workspace ever hides links they expect.
func (p *Parser) findWorkspace(dir string) bool {
	if filepath.IsAbs(dir) {
		return true // a path the parser could not make repo-relative
	}
	logical, err := filepath.Abs(filepath.Join(p.repoRoot, dir))
	if err != nil || workspaceAbove(logical) {
		return true
	}
	// A source configured through a symbolic link builds where the link
	// resolves, so a go.work above that directory applies too (round-7 ruling
	// 7534523549); entity identity keeps the configured path. A directory that
	// cannot be resolved withholds.
	physical, err := filepath.EvalSymlinks(logical)
	if err != nil {
		return true
	}
	return physical != logical && workspaceAbove(physical)
}

// workspaceAbove reports whether a go.work lies in abs or any directory above
// it; a lookup the operating system refused counts as one.
func workspaceAbove(abs string) bool {
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.work")); err == nil || !isAbsent(err) {
			return true
		}
		if filepath.Dir(d) == d {
			return false
		}
	}
}

// moduleHasImport reports whether the module in modDir has a package at
// importPath now: the import lies under the module's path and names a
// directory the same module holds (no go.mod of its own in between) with a
// production Go file. known is false when the module of that directory, or the
// module's path, cannot be read.
func (p *Parser) moduleHasImport(modDir, importPath string) (local, known bool) {
	modPath, ok := p.currentModulePath(modDir)
	if !ok {
		return false, false
	}
	dir, under := moduleDirOf(importPath, modPath)
	if !under {
		return false, true
	}
	dir = filepath.Join(modDir, dir)
	owner, ok := p.currentModuleDir(dir)
	if !ok {
		return false, false
	}
	if owner != modDir {
		// A nested module holds that directory. It supplies importPath when
		// its own module path and the directory's path within it spell the
		// import (a replace => ./api); otherwise it supplies another path
		// (round-5 ruling 7532080306).
		nested, ok := p.currentModulePath(owner)
		if !ok {
			return false, false
		}
		within, err := filepath.Rel(owner, dir)
		if err != nil {
			return false, false
		}
		if supplied := path.Join(nested, filepath.ToSlash(within)); supplied != importPath {
			return false, true
		}
	}
	return p.localPackage(dir)
}

// curModule is one answer of currentModuleDir or currentModulePath.
type curModule struct {
	val   string
	known bool
}

// currentModuleDir is the nearest directory at or above dir (repo-relative)
// whose go.mod is present now, read without the module cache; "" when there is
// none. known is false when a go.mod on the way could not be classified.
func (p *Parser) currentModuleDir(dir string) (string, bool) {
	if filepath.IsAbs(dir) {
		return "", false // a path the parser could not make repo-relative
	}
	if p.memo != nil {
		if c, ok := p.memo.current[dir]; ok {
			return c.val, c.known
		}
	}
	c := curModule{known: true}
	if present, err := manifestPresent(p.repoRoot, filepath.Join(dir, "go.mod")); err != nil {
		c.known = false
	} else if present {
		c.val = dir
	} else if up := filepath.Dir(dir); dir != "." && dir != "" && up != dir {
		c.val, c.known = p.currentModuleDir(up)
	}
	if p.memo != nil {
		p.memo.current[dir] = c
	}
	return c.val, c.known
}

// currentModulePath is the module path the go.mod in modDir declares: the
// root module's from the claim an owning source read for this pass or parse
// (peerRoot), a nested module's, or the root's when no source supplied a claim
// (a standalone parser, #641 review round 1), from one confined read per parse
// (readManifest).
func (p *Parser) currentModulePath(modDir string) (string, bool) {
	if modDir == "." && p.rootSupplied {
		return p.peerRoot, p.peerRoot != ""
	}
	if p.memo != nil {
		if c, ok := p.memo.modPaths[modDir]; ok {
			return c.val, c.known
		}
	}
	mod, present, err := readManifest(p.repoRoot, filepath.Join(modDir, "go.mod"))
	c := curModule{val: mod, known: err == nil && present}
	if p.memo != nil {
		p.memo.modPaths[modDir] = c
	}
	return c.val, c.known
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
// A qualifier that binds to an import a peer serves, which the caller's current
// module has no package for (peerPackageFor), places it there; otherwise the
// caller's local rule (typeDir or uniqueTypeDir) decides (D1). The local rule
// reads the module cache, so it is not asked first (round-4 ruling 7531034217).
func (p *Parser) locateType(t goDeclType, local func(goDeclType) (string, bool)) (typeLoc, bool) {
	if t.peer != nil {
		return typeLoc{peer: t.peer}, true
	}
	if t.qual != "" && p.peers != nil {
		if path, bound := p.uniqueBinding(t.qual, t.imports, t.fromRel); bound {
			if pkg := p.peerPackageFor(path, t.fromRel); pkg != nil {
				return typeLoc{peer: pkg}, true
			}
		}
	}
	dir, ok := local(t)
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
