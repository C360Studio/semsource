package golang

import (
	"context"
	"fmt"
	goast "go/ast"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/modfile"
	"golang.org/x/tools/go/packages"

	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/source/ast"
)

// CheckTimeout bounds one package load (go-type-checked-uses-trial D5).
//
// shortcut: fixed at 10 minutes; make it a setting when a measured corpus
// needs a longer one.
const CheckTimeout = 10 * time.Minute

// CheckLoad is one package load: the directory the go command runs in and
// the pattern it loads ("./..." for a module, "." for one package).
type CheckLoad struct {
	Dir     string
	Pattern string
	// Also are directory patterns ("./api") loaded beside Pattern in the same
	// type universe, only for the interfaces they declare: a watch re-check
	// of one package compares its types with the module's interfaces.
	Also []string
}

// CheckFailure is a load, or a package of it, the type checker could not use.
type CheckFailure struct {
	Dir    string
	Reason string
}

// CheckConfig is what Check needs besides the parse results.
type CheckConfig struct {
	// Root is the watch path; each result's Path is relative to it.
	Root string
	// Loads are the package loads to run.
	Loads []CheckLoad
	// Admission is the hand resolver's import admission, which every checked
	// target passes too (the zero value admits every local target and no peer).
	Admission Admission
	// Decls are declarations of files outside results that the check may
	// target (a watch re-check holds only the edited package's results).
	Decls DeclIndex
	// Timeout bounds each load; zero means CheckTimeout.
	Timeout time.Duration
}

// Admission is how the hand resolver decides, for an import seen from a file,
// whether a declaration under the root may be targeted and which other
// repository's package it names; Check applies the same answers.
type Admission struct {
	// Local reports whether a declaration under the root, in the package at
	// importPath, may be targeted from the file fromRel (nil admits all).
	Local func(importPath, fromRel string) bool
	// Peer is the other repository's package importPath names from fromRel,
	// or nil (nil maps no peer).
	Peer func(importPath, fromRel string) *PeerPackage
}

// Admission is p's import admission, for Check. Peer reads the lookup
// SetPeers installed, so the caller sets it, and holds whatever lock
// serializes p's parses, for the duration of the check.
func (p *Parser) Admission() Admission {
	return Admission{
		Local: func(importPath, fromRel string) bool { return !p.importUnresolved(importPath, fromRel) },
		Peer:  p.peerPackageFor,
	}
}

// Decl is one declaration a check may target: its name's line, name, ID and
// entity type.
type Decl struct {
	Line int
	Name string
	ID   string
	Type ast.CodeEntityType
	// NameLine and Column are a field's physical name position, which a
	// field use matches (go-field-entities D3); zero for every other
	// declaration.
	NameLine, Column int
}

// DeclIndex is declarations by root-relative file.
type DeclIndex map[string][]Decl

// DeclsOf is the Go declarations results hold, for CheckConfig.Decls.
func DeclsOf(results []*ast.ParseResult) DeclIndex {
	out := DeclIndex{}
	for _, r := range results {
		if !isGoResult(r) {
			continue
		}
		rel := filepath.ToSlash(r.Path)
		decls := []Decl{}
		for _, e := range r.Entities {
			if e.Type == ast.TypeFile || e.Type == ast.TypePackage || e.StartLine <= 0 {
				continue
			}
			decls = append(decls, Decl{Line: e.StartLine, Name: e.Name, ID: e.ID, Type: e.Type, NameLine: e.NameLine, Column: e.NameColumn})
		}
		out[rel] = decls
	}
	return out
}

// checkMode is what a load reads: syntax and type information for the
// loaded packages, their dependencies from export data.
const checkMode = packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
	packages.NeedImports | packages.NeedTypes | packages.NeedSyntax | packages.NeedTypesInfo

// declKey finds a hand-pass entity from a declaration's position: its file
// relative to the root, the line of its name and the name.
type declKey struct {
	path string
	line int
	name string
}

// fieldKey finds a field entity from the exact position of its name: a field
// can share file, line and name with another declaration (type T struct{ T
// int }) or with a nested struct's field on one line, so fields never enter
// byDecl (go-field-entities D3).
type fieldKey struct {
	path      string
	line, col int
	name      string
}

// checkIndex is the pass's Go entities, by declaration and by file, and its
// field entities by position.
type checkIndex struct {
	byDecl  map[declKey]string
	byFile  map[string][]*ast.CodeEntity
	byField map[fieldKey]string
}

func newCheckIndex(results []*ast.ParseResult, extra DeclIndex) *checkIndex {
	ix := &checkIndex{byDecl: map[declKey]string{}, byFile: map[string][]*ast.CodeEntity{}, byField: map[fieldKey]string{}}
	for _, r := range results {
		if !isGoResult(r) {
			continue
		}
		rel := filepath.ToSlash(r.Path)
		for _, e := range r.Entities {
			if e.Type == ast.TypeFile || e.Type == ast.TypePackage || e.StartLine <= 0 {
				continue
			}
			if e.Type == ast.TypeField {
				ix.byField[fieldKey{rel, e.NameLine, e.NameColumn, e.Name}] = e.ID
				continue
			}
			ix.byDecl[declKey{rel, e.StartLine, e.Name}] = e.ID
			ix.byFile[rel] = append(ix.byFile[rel], e)
		}
	}
	for rel, decls := range extra {
		if _, own := ix.byFile[rel]; own {
			continue
		}
		for _, d := range decls {
			if d.Type == ast.TypeField {
				ix.byField[fieldKey{rel, d.NameLine, d.Column, d.Name}] = d.ID
				continue
			}
			if _, taken := ix.byDecl[declKey{rel, d.Line, d.Name}]; !taken {
				ix.byDecl[declKey{rel, d.Line, d.Name}] = d.ID
			}
		}
	}
	return ix
}

// enclosing is the innermost entity of file rel whose lines hold line, for
// a use outside any declaration the hand pass made an entity of.
func (ix *checkIndex) enclosing(rel string, line int) *ast.CodeEntity {
	var best *ast.CodeEntity
	for _, e := range ix.byFile[rel] {
		if line < e.StartLine || line > e.EndLine {
			continue
		}
		if best == nil || e.EndLine-e.StartLine < best.EndLine-best.StartLine {
			best = e
		}
	}
	return best
}

func isGoResult(r *ast.ParseResult) bool {
	return r != nil && strings.EqualFold(filepath.Ext(r.Path), ".go")
}

// pairs is a set of edges by source entity ID.
type pairs map[string]map[string]bool

func (p pairs) add(src, tgt string) {
	if p[src] == nil {
		p[src] = map[string]bool{}
	}
	p[src][tgt] = true
}

func (p pairs) has(src, tgt string) bool { return p[src][tgt] }

func (p pairs) clone() pairs {
	out := make(pairs, len(p))
	for src, tgts := range p {
		out[src] = maps.Clone(tgts)
	}
	return out
}

// checker is one Check run.
type checker struct {
	cfg   CheckConfig
	roots []string
	ix    *checkIndex
	calls pairs
	uses  pairs
	impls pairs
	// good holds the root-relative files every loaded package containing them
	// type-checked cleanly; bad those in a package that did not.
	good, bad map[string]bool
	// local and peer cache the admission's answers by import path and the
	// importing directory, which is all they read.
	local map[[2]string]bool
	peer  map[[2]string]*PeerPackage
	// refs are the uses of declarations outside the root.
	refs map[peerRef]bool
	// fromSyntax are the packages a load type-checked from source, whose
	// objects carry real positions; a dependency read from export data may
	// not (#722 review 1, finding 1).
	fromSyntax map[*types.Package]bool
}

// admitsLocal is Admission.Local, cached.
func (c *checker) admitsLocal(path, fromRel string) bool {
	if c.cfg.Admission.Local == nil {
		return true
	}
	k := [2]string{path, filepath.Dir(fromRel)}
	ok, known := c.local[k]
	if !known {
		ok = c.cfg.Admission.Local(path, fromRel)
		c.local[k] = ok
	}
	return ok
}

// peerPackage is Admission.Peer, cached.
func (c *checker) peerPackage(path, fromRel string) *PeerPackage {
	if c.cfg.Admission.Peer == nil {
		return nil
	}
	k := [2]string{path, filepath.Dir(fromRel)}
	pp, known := c.peer[k]
	if !known {
		pp = c.cfg.Admission.Peer(path, fromRel)
		c.peer[k] = pp
	}
	return pp
}

// Check loads the Go packages a pass parsed with Go's package loader and,
// for every file whose packages all type-check, applies the checker's edges
// to the hand pass's entities (go-type-checked-uses-trial). Every Go entity
// gets a Provider. A load that fails, or a package with errors, leaves its
// files' hand edges untouched and is reported as a failure; Check never
// fails the pass.
func Check(ctx context.Context, cfg CheckConfig, results []*ast.ParseResult) []CheckFailure {
	res, failures := Resolve(ctx, cfg, results)
	res.Apply(results, cfg.Admission)
	return failures
}

// Resolution is what a check found, before peer mapping: which files
// type-checked, the edges among the root's declarations, and the uses of
// declarations outside the root. Applying it again to the same
// parse, with other peers, reproduces the check without running the go
// command, as a frozen re-link needs (one-shot-relationship-links D2).
type Resolution struct {
	good, bad          map[string]bool
	calls, uses, impls pairs
	refs               []peerRef
}

// Resolve runs Check's loads and collection, leaving the results untouched.
// cfg.Admission's local answers apply here; its peers apply in Apply.
func Resolve(ctx context.Context, cfg CheckConfig, results []*ast.ParseResult) (*Resolution, []CheckFailure) {
	c := &checker{
		cfg: cfg, ix: newCheckIndex(results, cfg.Decls),
		calls: pairs{}, uses: pairs{}, impls: pairs{},
		good: map[string]bool{}, bad: map[string]bool{},
		local: map[[2]string]bool{}, peer: map[[2]string]*PeerPackage{},
		refs: map[peerRef]bool{}, fromSyntax: map[*types.Package]bool{},
		roots: []string{cfg.Root},
	}
	if resolved, err := filepath.EvalSymlinks(cfg.Root); err == nil && resolved != cfg.Root {
		c.roots = append(c.roots, resolved)
	}
	var failures []CheckFailure
	for _, l := range cfg.Loads {
		pkgs, fails := c.load(ctx, l)
		failures = append(failures, fails...)
		for _, pkg := range pkgs {
			if c.holdsResult(pkg) {
				c.collect(pkg)
			}
		}
		c.collectImplements(pkgs)
	}
	res := &Resolution{good: c.good, bad: c.bad, calls: c.calls, uses: c.uses, impls: c.impls}
	for ref := range c.refs {
		res.refs = append(res.refs, ref)
	}
	return res, failures
}

// Apply sets every Go entity's provider and checked edges from r (Check's
// D3 rules), mapping r's outside uses through adm's peers. r is not changed.
func (r *Resolution) Apply(results []*ast.ParseResult, adm Admission) {
	c := &checker{
		cfg: CheckConfig{Admission: adm}, good: r.good, bad: r.bad,
		calls: r.calls.clone(), uses: r.uses.clone(), impls: r.impls,
		peer: map[[2]string]*PeerPackage{},
	}
	for _, ref := range r.refs {
		id := c.peerID(ref)
		switch {
		case id == "":
		case ref.Call:
			c.calls.add(ref.Src, id)
		case id != ref.Src:
			c.uses.add(ref.Src, id)
		}
	}
	c.apply(results)
}

// holdsResult reports whether one of pkg's files is one of the pass's
// results, whose uses Check applies; a package loaded only for its
// interfaces has none.
func (c *checker) holdsResult(pkg *packages.Package) bool {
	for _, f := range pkg.CompiledGoFiles {
		if rel, in := c.rel(f); in && c.ix.byFile[rel] != nil {
			return true
		}
	}
	return false
}

// load runs one package load and sorts its files into good and bad. A load
// that would read a link resolving outside the root fails before the go
// command runs (asset-ingestion-guards: a source never reads a file that
// resolves outside its root).
func (c *checker) load(ctx context.Context, l CheckLoad) ([]*packages.Package, []CheckFailure) {
	if reason := c.escapingInput(l); reason != "" {
		return nil, []CheckFailure{{Dir: l.Dir, Reason: reason}}
	}
	timeout := c.cfg.Timeout
	if timeout <= 0 {
		timeout = CheckTimeout
	}
	lctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	pkgs, err := packages.Load(&packages.Config{
		Context: lctx, Mode: checkMode, Dir: l.Dir, Tests: true,
		Env: append(os.Environ(), "GOWORK="+c.workspace(l.Dir)),
	}, append([]string{l.Pattern}, l.Also...)...)
	if err != nil {
		return nil, []CheckFailure{{Dir: l.Dir, Reason: err.Error()}}
	}
	var failures []CheckFailure
	var clean []*packages.Package
	for _, pkg := range pkgs {
		if pkg.Types != nil && len(pkg.Syntax) > 0 {
			c.fromSyntax[pkg.Types] = true
		}
		ok := len(pkg.Errors) == 0 && len(pkg.TypeErrors) == 0 && pkg.TypesInfo != nil && pkg.Types != nil
		for _, f := range pkg.CompiledGoFiles {
			rel, in := c.rel(f)
			if !in {
				continue
			}
			if ok {
				c.good[rel] = true
			} else {
				c.bad[rel] = true
			}
		}
		if ok {
			clean = append(clean, pkg)
			continue
		}
		reason := "no type information"
		if len(pkg.Errors) > 0 {
			reason = pkg.Errors[0].Error()
		} else if len(pkg.TypeErrors) > 0 {
			reason = pkg.TypeErrors[0].Error()
		}
		failures = append(failures, CheckFailure{Dir: l.Dir, Reason: fmt.Sprintf("%s: %s", pkg.ID, reason)})
	}
	return clean, failures
}

// workspace is the go.work a load from dir uses: the nearest at or above
// dir within the root, or "off", so the go command never reads a workspace
// file outside the root (or one GOWORK names), as the hand resolver reads
// only the root's.
func (c *checker) workspace(dir string) string {
	for {
		if _, in := c.rel(dir); !in {
			return "off"
		}
		w := filepath.Join(dir, "go.work")
		if _, err := os.Stat(w); err == nil {
			return w
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "off"
		}
		dir = parent
	}
}

// moduleFiles are the files beside or above a package that decide how the
// go command loads it.
var moduleFiles = map[string]bool{"go.mod": true, "go.sum": true, "go.work": true, "go.work.sum": true}

// packageInputExts are the extensions of the files the go command reads to
// build a package's type information (Go, assembly, cgo sources and objects).
var packageInputExts = map[string]bool{".go": true, ".s": true, ".S": true, ".c": true, ".h": true,
	".cc": true, ".cpp": true, ".cxx": true, ".hh": true, ".hpp": true, ".hxx": true, ".m": true, ".syso": true}

// escapingInput is why the go command could read a local input for l that
// resolves outside the root, or "": a module or workspace file from l's
// directory up to the root, and anything in every module l can reach (its
// own, its local replacements' and its workspace's), walked whole, since any
// directory of a module is importable: a package input or a directory that
// resolves outside the root, as a link or through a linked parent. A
// directory link resolving inside the root is walked where it leads. A module
// outside the root by path (a replacement directory, the module cache) is a
// dependency, not the root's content, and is not walked. Every check runs
// before the file it guards is read.
func (c *checker) escapingInput(l CheckLoad) string {
	outside := func(p string) string { return p + " resolves outside the root" }
	for up := filepath.Join(l.Dir, strings.TrimSuffix(l.Pattern, "/...")); ; up = filepath.Dir(up) {
		if _, in := c.rel(up); !in {
			break
		}
		for _, name := range []string{"go.mod", "go.sum", "go.work", "go.work.sum", filepath.Join("vendor", "modules.txt")} {
			if p := filepath.Join(up, name); inroot.Escapes(c.cfg.Root, p) {
				return outside(p)
			}
		}
		if filepath.Dir(up) == up {
			break
		}
	}
	mods, reason := c.reachableModules(l.Dir)
	if reason != "" {
		return reason
	}
	visited := map[string]bool{}
	for _, mod := range mods {
		if _, in := c.rel(mod); !in {
			continue
		}
		if f := c.walkInputs(mod, visited); f != "" {
			return outside(f)
		}
	}
	return ""
}

// reachableModules is the directories of the modules a load from dir can
// read source from: its own module (the nearest go.mod at or above dir in
// the root, else dir), every local replacement directory their go.mod files
// name, and, under a workspace, its use and replacement directories. Before
// a module directory inside the root by path, or its go.mod, or the
// workspace file is read, it must resolve inside the root; a file that does
// not, or that does not parse (so its replacements are unknown), is the
// reason returned, unread or unused.
func (c *checker) reachableModules(dir string) (mods []string, reason string) {
	own := dir
	for d := dir; ; d = filepath.Dir(d) {
		if _, in := c.rel(d); !in {
			break
		}
		if _, err := os.Lstat(filepath.Join(d, "go.mod")); err == nil {
			own = d
			break
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	seen := map[string]bool{}
	queue := []string{own}
	if w := c.workspace(dir); w != "off" {
		if inroot.Escapes(c.cfg.Root, w) {
			return nil, w + " resolves outside the root"
		}
		data, err := os.ReadFile(w)
		if err != nil {
			return nil, w + ": " + err.Error()
		}
		wf, err := modfile.ParseWork(w, data, nil)
		if err != nil {
			return nil, err.Error()
		}
		for _, u := range wf.Use {
			queue = append(queue, localDir(filepath.Dir(w), u.Path))
		}
		for _, r := range wf.Replace {
			if modfile.IsDirectoryPath(r.New.Path) {
				queue = append(queue, localDir(filepath.Dir(w), r.New.Path))
			}
		}
	}
	for len(queue) > 0 {
		mod := filepath.Clean(queue[0])
		queue = queue[1:]
		if seen[mod] {
			continue
		}
		seen[mod] = true
		mods = append(mods, mod)
		if _, in := c.rel(mod); !in {
			continue
		}
		gomod := filepath.Join(mod, "go.mod")
		for _, p := range []string{mod, gomod} {
			if inroot.Escapes(c.cfg.Root, p) {
				return nil, p + " resolves outside the root"
			}
		}
		data, err := os.ReadFile(gomod)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, gomod + ": " + err.Error()
		}
		// Parse, not ParseLax: ParseLax drops replace directives.
		mf, err := modfile.Parse(gomod, data, nil)
		if err != nil {
			return nil, err.Error()
		}
		for _, r := range mf.Replace {
			if modfile.IsDirectoryPath(r.New.Path) {
				queue = append(queue, localDir(mod, r.New.Path))
			}
		}
	}
	return mods, ""
}

// localDir is path, a module file's directory path, from base.
func localDir(base, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, filepath.FromSlash(path))
}

// walkInputs walks dir, part of one module, for a package input or a
// directory that is a link resolving outside the root, returning the first.
// A nested module (another go.mod) is not this one's and is left to its own walk;
// .git holds no package.
func (c *checker) walkInputs(dir string, visited map[string]bool) string {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || visited[resolved] {
		return ""
	}
	visited[resolved] = true
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		name, p := e.Name(), filepath.Join(dir, e.Name())
		switch {
		case e.Type()&os.ModeSymlink != 0:
			info, err := os.Stat(p)
			if err != nil {
				continue // a link that resolves nowhere: the go command cannot read it either
			}
			if inroot.Escapes(c.cfg.Root, p) {
				if info.IsDir() || packageInputExts[filepath.Ext(name)] || moduleFiles[name] {
					return p
				}
				continue
			}
			if info.IsDir() {
				if f := c.walkInputs(p, visited); f != "" {
					return f
				}
			}
		case e.IsDir():
			if name == ".git" {
				continue
			}
			if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
				continue
			}
			if f := c.walkInputs(p, visited); f != "" {
				return f
			}
		}
	}
	return ""
}

// rel is file relative to the root, and whether it is under it. The go
// command may report the root with its symlinks resolved, so both spellings
// are tried.
func (c *checker) rel(file string) (string, bool) {
	for _, root := range c.roots {
		r, err := filepath.Rel(root, file)
		if err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(r), true
		}
	}
	return "", false
}

// checked reports whether rel type-checked in every package holding it.
func (c *checker) checked(rel string) bool { return c.good[rel] && !c.bad[rel] }

// collect records the edges one clean package's files show.
func (c *checker) collect(pkg *packages.Package) {
	for i, file := range pkg.Syntax {
		if i >= len(pkg.CompiledGoFiles) {
			break
		}
		rel, in := c.rel(pkg.CompiledGoFiles[i])
		if !in {
			continue
		}
		fc := &fileCollect{c: c, pkg: pkg, rel: rel, callees: calleeIdents(file, pkg.TypesInfo)}
		for _, d := range file.Decls {
			fc.decl(d)
		}
	}
}

// fileCollect is collect over one file.
type fileCollect struct {
	c       *checker
	pkg     *packages.Package
	rel     string
	callees map[*goast.Ident]bool
}

// owner is the entity the declaration named id is, or "".
func (fc *fileCollect) owner(id *goast.Ident) string {
	return fc.c.ix.byDecl[declKey{fc.rel, fc.pkg.Fset.Position(id.Pos()).Line, id.Name}]
}

// decl walks one top-level declaration, attributing each use to the entity
// of the declaration it sits in, by the syntax tree rather than by lines: a
// function's or type's own entity (the hand pass makes entities of top-level
// declarations only, so none nests inside), and in a var or const spec naming
// several, the name its value initializes.
func (fc *fileCollect) decl(d goast.Decl) {
	switch d := d.(type) {
	case *goast.FuncDecl:
		fc.walkOwned(d, d.Name)
	case *goast.GenDecl:
		for _, spec := range d.Specs {
			switch sp := spec.(type) {
			case *goast.TypeSpec:
				fc.walkOwned(sp, sp.Name)
			case *goast.ValueSpec:
				fc.valueSpec(sp)
			default:
				fc.walk(sp)
			}
		}
	default:
		fc.walk(d)
	}
}

// walkOwned records n's uses from the entity the declaration named name is,
// or by lines when the hand pass has no entity for it.
func (fc *fileCollect) walkOwned(n goast.Node, name *goast.Ident) {
	if own := fc.owner(name); own != "" {
		fc.walkAs(n, own)
		return
	}
	fc.walk(n)
}

// valueSpec attributes a var or const spec's type to every name and, when
// names and values pair up, each value to its own name; otherwise (one call
// initializing several names) every value to every name.
func (fc *fileCollect) valueSpec(sp *goast.ValueSpec) {
	for i, name := range sp.Names {
		own := fc.owner(name)
		if own == "" {
			continue
		}
		if sp.Type != nil {
			fc.walkAs(sp.Type, own)
		}
		switch {
		case len(sp.Values) == len(sp.Names):
			fc.walkAs(sp.Values[i], own)
		default:
			for _, v := range sp.Values {
				fc.walkAs(v, own)
			}
		}
	}
}

// walk records n's uses, each from the innermost entity enclosing it.
func (fc *fileCollect) walk(n goast.Node) {
	goast.Inspect(n, func(n goast.Node) bool {
		if id, ok := n.(*goast.Ident); ok {
			if src := fc.c.ix.enclosing(fc.rel, fc.pkg.Fset.Position(id.Pos()).Line); src != nil {
				fc.record(id, src.ID)
			}
		}
		return true
	})
}

// walkAs records n's uses all from src.
func (fc *fileCollect) walkAs(n goast.Node, src string) {
	goast.Inspect(n, func(n goast.Node) bool {
		if id, ok := n.(*goast.Ident); ok {
			fc.record(id, src)
		}
		return true
	})
}

// record adds id's use from src: calls when id is a call's callee, uses
// otherwise.
func (fc *fileCollect) record(id *goast.Ident, src string) {
	obj := fc.pkg.TypesInfo.Uses[id]
	if obj == nil {
		return
	}
	tgt, ref := fc.c.target(fc.pkg, fc.rel, obj)
	if ref != nil {
		// Calling a variable uses it: only a function is called by name.
		ref.Src, ref.Call = src, fc.callees[id] && ref.Kind == refFunc
		fc.c.refs[*ref] = true
		return
	}
	if tgt == "" {
		return
	}
	if fc.callees[id] && !isField(obj) { // a call through a field uses the field
		fc.c.calls.add(src, tgt)
	} else if src != tgt {
		fc.c.uses.add(src, tgt)
	}
}

// calleeIdents is every identifier that names the function a call calls. A
// conversion (T(x)) calls no function, and an index expression is unwrapped
// only for a generic instantiation (F[int](x)), never for indexing (m[k]()).
func calleeIdents(file *goast.File, info *types.Info) map[*goast.Ident]bool {
	out := map[*goast.Ident]bool{}
	goast.Inspect(file, func(n goast.Node) bool {
		call, ok := n.(*goast.CallExpr)
		if !ok {
			return true
		}
		if tv, ok := info.Types[call.Fun]; ok && tv.IsType() {
			return true
		}
		fun := goast.Unparen(call.Fun)
		instantiated := false
		switch f := fun.(type) {
		case *goast.IndexExpr:
			fun, instantiated = goast.Unparen(f.X), true
		case *goast.IndexListExpr:
			fun, instantiated = goast.Unparen(f.X), true
		}
		var id *goast.Ident
		switch f := fun.(type) {
		case *goast.Ident:
			id = f
		case *goast.SelectorExpr:
			id = f.Sel
		}
		if id == nil {
			return true
		}
		if _, generic := info.Instances[id]; instantiated && !generic {
			return true
		}
		out[id] = true
		return true
	})
	return out
}

// target is the entity ID of the declaration obj names under the root, or
// "" when it is not a package-level declaration or method the index holds.
// A declaration outside the root comes back as a peerRef instead, for Apply to
// map through the peers of the moment.
func (c *checker) target(pkg *packages.Package, fromRel string, obj types.Object) (string, *peerRef) {
	switch o := obj.(type) {
	case *types.Func:
		obj = o.Origin()
	case *types.Var:
		if o.IsField() {
			return c.fieldTarget(pkg, fromRel, o.Origin()), nil
		}
		if o.Pkg() == nil || o.Parent() != o.Pkg().Scope() {
			return "", nil
		}
	case *types.Const, *types.TypeName:
		if o.Pkg() == nil || o.Parent() != o.Pkg().Scope() {
			return "", nil
		}
	default:
		return "", nil
	}
	pos := pkg.Fset.Position(obj.Pos())
	if !pos.IsValid() || obj.Pkg() == nil {
		return "", nil
	}
	path := obj.Pkg().Path()
	if rel, in := c.rel(pos.Filename); in {
		// The source's own package needs no admission; any other passes the
		// hand resolver's (a nested or replaced module stays unresolved).
		if path != pkg.Types.Path() && !c.admitsLocal(path, fromRel) {
			return "", nil
		}
		id := c.ix.byDecl[declKey{rel, pos.Line, obj.Name()}]
		if path != pkg.Types.Path() && vendored(rel, path) {
			if ref := outsideRef(path, fromRel, obj); ref != nil {
				ref.Copy = id
				return "", ref
			}
		}
		return id, nil
	}
	return "", outsideRef(path, fromRel, obj)
}

// vendored reports whether the root-relative file rel is in the vendor
// directory's copy of the package at importPath: another module's package,
// though its file is under the root. A repository's own package in a directory
// named vendor has that name in its import path, so it does not match.
func vendored(rel, importPath string) bool {
	return strings.HasSuffix("/"+filepath.ToSlash(filepath.Dir(rel)), "/vendor/"+importPath)
}

// fieldTarget is the field entity whose name sits at field's exact physical
// position under the root, or "" (go-field-entities D3): an unmatched field,
// such as an unexported one or a nested anonymous struct's, and a field outside
// the root yield no edge. Only a field of a package this load checked from
// source is matched: export data's positions can be synthetic. A field of
// another package passes the same local admission as every other target.
//
// The field's file must also have type-checked in every package holding it
// (a field of a package with errors, or whose test variant has errors, is the
// hand resolver's, which links none; #722 review 2, finding 2).
//
// shortcut: a field declared in a cgo file is never matched (its physical
// file is the go command's generated copy, outside the root); upgrade if cgo
// structs show up in a question.
func (c *checker) fieldTarget(pkg *packages.Package, fromRel string, field *types.Var) string {
	if field.Pkg() == nil || !c.fromSyntax[field.Pkg()] {
		return ""
	}
	pos := pkg.Fset.PositionFor(field.Pos(), false)
	rel, in := c.rel(pos.Filename)
	if !pos.IsValid() || !in || !c.checked(rel) {
		return ""
	}
	if path := field.Pkg().Path(); path != pkg.Types.Path() && !c.admitsLocal(path, fromRel) {
		return ""
	}
	return c.ix.byField[fieldKey{rel, pos.Line, pos.Column, field.Name()}]
}

// isField reports whether obj is a struct field.
func isField(obj types.Object) bool {
	v, ok := obj.(*types.Var)
	return ok && v.IsField()
}

// refKind is what a peerRef names.
type refKind uint8

const (
	refFunc  refKind = iota // a function, or a method when Recv is set
	refType                 // a type
	refValue                // a constant or variable
)

// peerRef is a checked use of a package-level declaration or method outside
// the root, by import path, kind, receiver type name ("" unless a method) and
// name, from the entity Src in file FromRel: what peer mapping needs, without
// the load.
type peerRef struct {
	Src, Path, FromRel, Recv, Name string
	Kind                           refKind
	Call                           bool
	// Generic says Recv is a generic type: only then did the call or value
	// select a method a generic type declares (#755).
	Generic bool
	// Copy is the indexed entity of the vendored copy the root holds, the
	// target while no other repository serves Path.
	Copy string
}

// outsideRef is obj's peerRef, or nil when obj is a method of no named type, or
// of an interface in the version the load read: that selects no implementation,
// though the other repository may now declare a concrete type there (#765).
// obj is what target admits: a function, a method, or a package-level type,
// constant or variable.
func outsideRef(path, fromRel string, obj types.Object) *peerRef {
	ref := &peerRef{Path: path, FromRel: fromRel, Name: obj.Name()}
	fn, ok := obj.(*types.Func)
	if !ok {
		ref.Kind = refValue
		if _, isType := obj.(*types.TypeName); isType {
			ref.Kind = refType
		}
		return ref
	}
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil || sig.Recv() == nil {
		return ref
	}
	recv := sig.Recv().Type()
	if p, ok := recv.(*types.Pointer); ok {
		recv = p.Elem()
	}
	named, ok := recv.(*types.Named)
	if !ok || types.IsInterface(named) {
		return nil
	}
	ref.Recv = named.Obj().Name()
	ref.Generic = named.Origin().TypeParams().Len() > 0
	return ref
}

// peerID maps ref through its admitted declaration in another indexed
// repository, by import path and name, as call resolution does: only a
// package the hand resolver's admission names from ref.FromRel. With no such
// package the target is ref's vendored copy, if the index holds one.
func (c *checker) peerID(ref peerRef) string {
	pp := c.peerPackage(ref.Path, ref.FromRel)
	if pp == nil {
		return ref.Copy
	}
	switch ref.Kind {
	case refType:
		if t := pp.Types[ref.Name]; t != nil {
			return t.ID
		}
		return ""
	case refValue:
		return pp.Values[ref.Name]
	}
	if ref.Recv == "" {
		return pp.Funcs[ref.Name].ID
	}
	if t := pp.Types[ref.Recv]; t != nil {
		if id := t.Methods[ref.Name]; id != "" || !ref.Generic {
			return id
		}
		return t.genericMethods[ref.Name]
	}
	return ""
}

// collectImplements records, for every non-interface named type of one
// load's clean packages, each interface of those packages it implements
// (value or pointer method set; D2: every interface in the loaded packages).
// Generic types and interfaces, empty interfaces and constraint interfaces
// are left out; interfaces are never implementers. Test variants repeat a
// package's types; the edge set absorbs the repeats.
func (c *checker) collectImplements(pkgs []*packages.Package) {
	type named struct {
		obj *types.TypeName
		pkg *packages.Package
		id  string
	}
	var impls, ifaces []named
	for _, pkg := range pkgs {
		scope := pkg.Types.Scope()
		for _, name := range scope.Names() {
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue
			}
			t, ok := tn.Type().(*types.Named)
			if !ok || t.TypeParams().Len() > 0 {
				continue
			}
			rel, in := c.rel(pkg.Fset.Position(tn.Pos()).Filename)
			if !in {
				continue
			}
			id := c.ix.byDecl[declKey{rel, pkg.Fset.Position(tn.Pos()).Line, tn.Name()}]
			if id == "" {
				continue
			}
			if it, ok := t.Underlying().(*types.Interface); ok {
				if it.NumMethods() > 0 && it.IsMethodSet() {
					ifaces = append(ifaces, named{tn, pkg, id})
				}
				continue
			}
			impls = append(impls, named{tn, pkg, id})
		}
	}
	for _, t := range impls {
		fromRel, _ := c.rel(t.pkg.Fset.Position(t.obj.Pos()).Filename)
		for _, i := range ifaces {
			if i.id == t.id || c.impls.has(t.id, i.id) {
				continue
			}
			it := i.obj.Type().Underlying().(*types.Interface)
			if !types.Implements(t.obj.Type(), it) && !types.Implements(types.NewPointer(t.obj.Type()), it) {
				continue
			}
			if id, _ := c.target(t.pkg, fromRel, i.obj); id == i.id { // the hand resolver's admission may withhold it
				c.impls.add(t.id, i.id)
			}
		}
	}
}

// apply sets every Go entity's Provider and, in checked files, replaces the
// hand edges the checker is authoritative for (D3): a hand calls, references,
// embeds or implements edge to an entity of this pass stays only when the
// checker confirms it, whether it targets this pass or an admitted peer; a
// marker (external:, builtin:) is not the checker's to judge and stays.
func (c *checker) apply(results []*ast.ParseResult) {
	for _, r := range results {
		if !isGoResult(r) {
			continue
		}
		rel := filepath.ToSlash(r.Path)
		checked := c.checked(rel)
		provider := ast.ProviderHand
		if checked {
			provider = ast.ProviderChecked
		}
		if r.FileEntity != nil {
			r.FileEntity.Provider = provider
		}
		for _, e := range r.Entities {
			e.Provider = provider
			if checked && e.Type != ast.TypeFile && e.Type != ast.TypePackage {
				c.applyEntity(e)
			}
		}
	}
}

func (c *checker) applyEntity(e *ast.CodeEntity) {
	src := e.ID
	// Every ID is the checker's to judge (a pass entity or an admitted
	// peer's); a marker (external:, builtin:) is not.
	ours := func(t string) bool { return !strings.Contains(t, ":") }
	anyUse := func(t string) bool { return c.calls.has(src, t) || c.uses.has(src, t) }

	e.Calls = mergeChecked(slices.DeleteFunc(e.Calls, func(t string) bool {
		return ours(t) && !c.calls.has(src, t)
	}), c.calls[src])
	e.FilterRef(ast.RefReferences, func(t string) bool { return !ours(t) || anyUse(t) })
	e.FilterRef(ast.RefEmbeds, func(t string) bool { return !ours(t) || anyUse(t) })
	e.Implements = mergeChecked(slices.DeleteFunc(e.Implements, func(t string) bool {
		return ours(t) && !c.impls.has(src, t)
	}), c.impls[src])

	linked := map[string]bool{}
	for _, list := range [][]string{e.Calls, e.References, e.Embeds} {
		for _, t := range list {
			linked[t] = true
		}
	}
	var uses []string
	for t := range c.uses[src] {
		if !linked[t] {
			uses = append(uses, t)
		}
	}
	slices.Sort(uses)
	e.Uses = uses
}

// mergeChecked is hand plus the checked targets it lacks, in sorted order
// after the hand entries, so a republish is byte-stable.
func mergeChecked(hand []string, checked map[string]bool) []string {
	have := make(map[string]bool, len(hand))
	for _, t := range hand {
		have[t] = true
	}
	var add []string
	for t := range checked {
		if !have[t] {
			add = append(add, t)
		}
	}
	slices.Sort(add)
	return append(hand, add...)
}
