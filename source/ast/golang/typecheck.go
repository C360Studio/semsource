package golang

import (
	"context"
	"fmt"
	goast "go/ast"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/tools/go/packages"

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
	// Peers maps a declaration in another indexed repository to its admitted
	// ID, as call resolution does (nil disables it).
	Peers PeerLookup
	// Timeout bounds each load; zero means CheckTimeout.
	Timeout time.Duration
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

// checkIndex is the pass's Go entities, by declaration and by file.
type checkIndex struct {
	byDecl map[declKey]string
	byFile map[string][]*ast.CodeEntity
	ids    map[string]bool
}

func newCheckIndex(results []*ast.ParseResult) *checkIndex {
	ix := &checkIndex{byDecl: map[declKey]string{}, byFile: map[string][]*ast.CodeEntity{}, ids: map[string]bool{}}
	for _, r := range results {
		if !isGoResult(r) {
			continue
		}
		rel := filepath.ToSlash(r.Path)
		for _, e := range r.Entities {
			if e.Type == ast.TypeFile || e.Type == ast.TypePackage || e.StartLine <= 0 {
				continue
			}
			ix.byDecl[declKey{rel, e.StartLine, e.Name}] = e.ID
			ix.byFile[rel] = append(ix.byFile[rel], e)
			ix.ids[e.ID] = true
		}
	}
	return ix
}

// enclosing is the innermost entity of file rel whose lines hold line.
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
}

// Check loads the Go packages a pass parsed with Go's package loader and,
// for every file whose packages all type-check, applies the checker's edges
// to the hand pass's entities (go-type-checked-uses-trial). Every Go entity
// gets a Provider. A load that fails, or a package with errors, leaves its
// files' hand edges untouched and is reported as a failure; Check never
// fails the pass.
func Check(ctx context.Context, cfg CheckConfig, results []*ast.ParseResult) []CheckFailure {
	c := &checker{
		cfg: cfg, ix: newCheckIndex(results),
		calls: pairs{}, uses: pairs{}, impls: pairs{},
		good: map[string]bool{}, bad: map[string]bool{},
		roots: []string{cfg.Root},
	}
	if resolved, err := filepath.EvalSymlinks(cfg.Root); err == nil && resolved != cfg.Root {
		c.roots = append(c.roots, resolved)
	}
	var failures []CheckFailure
	var loaded []*packages.Package
	for _, l := range cfg.Loads {
		pkgs, fails := c.load(ctx, l)
		failures = append(failures, fails...)
		loaded = append(loaded, pkgs...)
	}
	for _, pkg := range loaded {
		c.collect(pkg)
	}
	c.apply(results)
	return failures
}

// load runs one package load and sorts its files into good and bad.
func (c *checker) load(ctx context.Context, l CheckLoad) ([]*packages.Package, []CheckFailure) {
	timeout := c.cfg.Timeout
	if timeout <= 0 {
		timeout = CheckTimeout
	}
	lctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	pkgs, err := packages.Load(&packages.Config{
		Context: lctx, Mode: checkMode, Dir: l.Dir, Tests: true, Env: os.Environ(),
	}, l.Pattern)
	if err != nil {
		return nil, []CheckFailure{{Dir: l.Dir, Reason: err.Error()}}
	}
	var failures []CheckFailure
	var clean []*packages.Package
	for _, pkg := range pkgs {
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
	info := pkg.TypesInfo
	for i, file := range pkg.Syntax {
		if i >= len(pkg.CompiledGoFiles) {
			break
		}
		rel, in := c.rel(pkg.CompiledGoFiles[i])
		if !in {
			continue
		}
		callees := calleeIdents(file)
		goast.Inspect(file, func(n goast.Node) bool {
			id, ok := n.(*goast.Ident)
			if !ok {
				return true
			}
			obj := info.Uses[id]
			if obj == nil {
				return true
			}
			tgt := c.target(pkg, obj)
			if tgt == "" {
				return true
			}
			src := c.ix.enclosing(rel, pkg.Fset.Position(id.Pos()).Line)
			if src == nil {
				return true
			}
			if callees[id] {
				c.calls.add(src.ID, tgt)
			} else if src.ID != tgt {
				c.uses.add(src.ID, tgt)
			}
			return true
		})
	}
	c.collectImplements(pkg)
}

// calleeIdents is every identifier that names the function a call calls.
func calleeIdents(file *goast.File) map[*goast.Ident]bool {
	out := map[*goast.Ident]bool{}
	goast.Inspect(file, func(n goast.Node) bool {
		call, ok := n.(*goast.CallExpr)
		if !ok {
			return true
		}
		fun := goast.Unparen(call.Fun)
		for {
			switch f := fun.(type) {
			case *goast.IndexExpr:
				fun = goast.Unparen(f.X)
				continue
			case *goast.IndexListExpr:
				fun = goast.Unparen(f.X)
				continue
			case *goast.Ident:
				out[f] = true
			case *goast.SelectorExpr:
				out[f.Sel] = true
			}
			break
		}
		return true
	})
	return out
}

// target is the entity ID of the declaration obj names, or "" when it is not
// a package-level declaration or method the index or a peer holds.
func (c *checker) target(pkg *packages.Package, obj types.Object) string {
	switch o := obj.(type) {
	case *types.Func:
		obj = o.Origin()
	case *types.Var:
		if o.IsField() || o.Pkg() == nil || o.Parent() != o.Pkg().Scope() {
			return ""
		}
	case *types.Const, *types.TypeName:
		if o.Pkg() == nil || o.Parent() != o.Pkg().Scope() {
			return ""
		}
	default:
		return ""
	}
	pos := pkg.Fset.Position(obj.Pos())
	if !pos.IsValid() {
		return ""
	}
	if rel, in := c.rel(pos.Filename); in {
		return c.ix.byDecl[declKey{rel, pos.Line, obj.Name()}]
	}
	return c.peerTarget(obj)
}

// peerTarget maps a function or method of another indexed repository through
// its admitted declaration, by import path and name, as call resolution does.
func (c *checker) peerTarget(obj types.Object) string {
	fn, ok := obj.(*types.Func)
	if !ok || c.cfg.Peers == nil || fn.Pkg() == nil {
		return ""
	}
	pp := c.cfg.Peers(fn.Pkg().Path())
	if pp == nil {
		return ""
	}
	sig, _ := fn.Type().(*types.Signature)
	if sig == nil || sig.Recv() == nil {
		return pp.Funcs[fn.Name()].ID
	}
	recv := sig.Recv().Type()
	if p, ok := recv.(*types.Pointer); ok {
		recv = p.Elem()
	}
	named, ok := recv.(*types.Named)
	if !ok {
		return ""
	}
	if t := pp.Types[named.Obj().Name()]; t != nil {
		return t.Methods[fn.Name()]
	}
	return ""
}

// collectImplements records, for every non-interface named type of pkg or
// one it imports, each interface it implements (value or pointer method set)
// among pkg's own and imported interfaces, when one side is pkg's own. Generic
// types and interfaces, empty interfaces and constraint interfaces are left
// out; interfaces are never implementers.
func (c *checker) collectImplements(pkg *packages.Package) {
	type named struct {
		obj *types.TypeName
		own bool
	}
	var impls, ifaces []named
	scan := func(p *types.Package, own bool) {
		if p == nil {
			return
		}
		scope := p.Scope()
		for _, name := range scope.Names() {
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok || tn.IsAlias() {
				continue
			}
			t, ok := tn.Type().(*types.Named)
			if !ok || t.TypeParams().Len() > 0 {
				continue
			}
			if it, ok := t.Underlying().(*types.Interface); ok {
				if it.NumMethods() > 0 && it.IsMethodSet() {
					ifaces = append(ifaces, named{tn, own})
				}
				continue
			}
			impls = append(impls, named{tn, own})
		}
	}
	scan(pkg.Types, true)
	for _, imp := range pkg.Imports {
		scan(imp.Types, false)
	}
	for _, t := range impls {
		tid := c.target(pkg, t.obj)
		if tid == "" {
			continue
		}
		for _, i := range ifaces {
			if !t.own && !i.own {
				continue
			}
			iid := c.target(pkg, i.obj)
			if iid == "" || iid == tid {
				continue
			}
			it := i.obj.Type().Underlying().(*types.Interface)
			if types.Implements(t.obj.Type(), it) || types.Implements(types.NewPointer(t.obj.Type()), it) {
				c.impls.add(tid, iid)
			}
		}
	}
}

// apply sets every Go entity's Provider and, in checked files, replaces the
// hand edges the checker is authoritative for (D3): a hand calls, references,
// embeds or implements edge to an entity of this pass stays only when the
// checker confirms it; an edge to anything else (a marker, a peer, an ID this
// pass did not mint) is not the checker's to judge and stays.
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
	ours := func(t string) bool { return c.ix.ids[t] }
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
