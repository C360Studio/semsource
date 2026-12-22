package java

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/c360studio/semsource/internal/gitboundary"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/source/ast"
)

// View is a read-only snapshot of the Java types one source path's last full
// pass admitted, by canonical name, as Go's View is by import path
// (java-cross-repository-calls D1). A caller in another repository consults it
// only for a type name its own resolver proved leaves its tree. A View is never
// mutated after BuildView returns, so any goroutine may read it.
type View struct {
	Types map[string]*PeerType // by canonical name: package + "." + enclosing types + "." + name
}

// PeerType is what a call on one admitted type can bind: per method name, the
// candidates the owning repository's own resolver collected for it (declared
// and inherited in-tree, private ones left out), and the constructors. A type
// an ancestor outside the index could give a competing method has no methods
// (D4); a canonical name its path declares twice has neither, yet still counts
// as declared (D1).
type PeerType struct {
	Methods map[string][]PeerCallable
	Ctors   []PeerCallable
}

// PeerCallable is one candidate: its admitted entity ID ("" for an implicit
// member or one the pass did not admit, which still takes part in selection)
// and what arity selection reads.
type PeerCallable struct {
	ID        string
	params    int
	varargs   bool
	ambiguous bool
}

// PeerLookup returns the one admitted type of that canonical name among the
// other indexed paths of the caller's authority, or nil when none or several
// declare it.
type PeerLookup func(canonical string) *PeerType

// Lookup serves a canonical type name from the one view declaring it: two
// declaring views give none, as two module paths do for Go, and so does a
// view declaring it twice (D1). Nil when there is no view.
func Lookup(views []*View) PeerLookup {
	if len(views) == 0 {
		return nil
	}
	return func(canonical string) *PeerType {
		var found *PeerType
		for _, v := range views {
			t, ok := v.Types[canonical]
			if !ok {
				continue
			}
			if found != nil {
				return nil // two declaring paths
			}
			found = t
		}
		return found
	}
}

// SetPeers installs the lookup call resolution consults for a type name proved
// to leave the caller's tree; nil turns it off.
func (p *Parser) SetPeers(lookup PeerLookup) { p.peers = lookup }

// passDecls is one file's contribution to its pass's view, computed while the
// file was parsed, with the resolver state of that parse.
type passDecls struct {
	types map[string]*PeerType
}

// peerDeclsOf collects, for every type the file being parsed declares, the
// candidates a call on it binds by arity, as methodIDIn and
// constructorTargetID collect them in-tree.
func (p *Parser) peerDeclsOf(relPath string) *passDecls {
	pd := &passDecls{types: make(map[string]*PeerType)}
	// A type of a test source set (src/test, or any set but main) is on no
	// other repository's classpath: no caller, main or test, links to it.
	testSources := sourceSet(relPath) != "" && sourceSet(relPath) != "main"
	for _, scope := range slices.Sorted(maps.Keys(p.selfByScope)) {
		cm := p.selfByScope[scope]
		if cm == nil {
			continue
		}
		canonical := scope
		if p.pkg != "" {
			canonical = p.pkg + "." + scope
		}
		if testSources {
			// Declared, so a second owner still blanks the name, but never a
			// target (review round 3 on #837).
			pd.types[canonical] = &PeerType{Methods: map[string][]PeerCallable{}}
			continue
		}
		start := classRef{cm: cm, rel: relPath}
		// An implicit candidate's ID names no entity, so admission (BuildView)
		// blanks it: it takes part in selection and is never a target.
		t := &PeerType{Methods: make(map[string][]PeerCallable)}
		if !p.unreadMethodSupplier(start) {
			// Every class, interface, record and enum has Object's methods
			// (JLS 4.3.2, 9.2); addImplicit gives records and enums only part.
			names := p.memberMethodNames(start)
			for _, m := range objectMembers {
				if !slices.Contains(names, m.name) {
					names = append(names, m.name)
				}
			}
			for _, name := range names {
				var cands []PeerCallable
				found := p.methodCandidates(start, name)
				for _, c := range found {
					// A private method is never callable from another type; an
					// interface's static one is, on that interface only.
					own := c.sig.ifaceStatic && classKey(c.decl) == classKey(start)
					if c.sig.access == accessPrivate && !own {
						continue
					}
					cands = append(cands, PeerCallable{
						ID:     p.callableID(c.decl.cm.methodScope, name, c.decl.rel, c.sig.suffix),
						params: c.sig.params, varargs: c.sig.varargs, ambiguous: c.ambiguous,
					})
				}
				cands = append(cands, p.objectCandidates(name, found)...)
				if len(cands) > 0 {
					t.Methods[name] = cands
				}
			}
		}
		// Constructors are never inherited, so an unread ancestor adds none.
		for _, sig := range cm.ctors {
			if sig.access == accessPrivate {
				continue
			}
			t.Ctors = append(t.Ctors, PeerCallable{
				ID:     p.callableID(cm.methodScope, cm.name, relPath, sig.suffix),
				params: sig.params, varargs: sig.varargs,
			})
		}
		pd.types[canonical] = t
	}
	return pd
}

// objectMember is one method java.lang.Object declares, by name and erased
// parameter types (JDK 21), which every class inherits and every interface
// declares implicitly (JLS 4.3.2, 9.2).
type objectMember struct {
	name  string
	types []string
}

var objectMembers = []objectMember{
	{"equals", []string{"Object"}}, {"hashCode", nil}, {"toString", nil}, {"getClass", nil},
	{"notify", nil}, {"notifyAll", nil}, {"wait", nil}, {"wait", []string{"long"}},
	{"wait", []string{"long", "int"}}, {"clone", nil}, {"finalize", nil},
}

// objectCandidates is Object's members named name that no declaration
// overrides, as implicit candidates with no target: a covariant equals(Money)
// then competes with equals(Object), as javac sees it. A declaration
// overrides only when each parameter type, bound where it was written, is
// proved the same (javaLangObject); on doubt both stay.
func (p *Parser) objectCandidates(name string, declared []overloadCandidate) []PeerCallable {
	var out []PeerCallable
	for _, m := range objectMembers {
		if m.name != name {
			continue
		}
		overridden := slices.ContainsFunc(declared, func(c overloadCandidate) bool {
			if c.sig.varargs || len(c.sig.types) != len(m.types) {
				return false
			}
			for i, t := range c.sig.types {
				if m.types[i] == "Object" {
					if !p.javaLangType(t, "Object", c.decl.rel, c.decl.cm.scope()) {
						return false
					}
				} else if t != m.types[i] {
					return false
				}
			}
			return true
		})
		if !overridden {
			out = append(out, PeerCallable{params: len(m.types)})
		}
	}
	return out
}

// javaLangType reports that t, as written in rel inside the type at scope, is java.lang.<simple>:
// proved so by the shared binding (an import or full name), or the bare
// builtin spelling with a clean miss, which no type of the file, its package
// or an enclosing scope binds (#834). An import of another package's type of
// that name, a type of the tree, or a withheld binding is not.
func (p *Parser) javaLangType(t, simple, rel, scope string) bool {
	b := p.bindingOf(t, rel, scope)
	switch {
	case b.cm != nil || b.withheld:
		return false
	case b.proved != "":
		return b.proved == "java.lang."+simple
	}
	return t == simple && isBuiltinType(simple) && b.external == ""
}

// methodFreeJDK lists JDK supertypes that declare no method, so reading them
// adds no candidate.
//
// shortcut: only these two are listed, so any other JDK supertype (Comparable, Runnable) withholds the type's methods; upgrade when a corpus shows the lost links matter
var methodFreeJDK = map[string]bool{"java.io.Serializable": true, "java.lang.Cloneable": true}

// unreadMethodSupplier reports an ancestor of start, at any depth the walk
// reads, that the index cannot read and that could declare a method: a
// supertype outside the tree (java.lang ones included), unless the JDK
// declares no method on it, or one the binding withholds.
func (p *Parser) unreadMethodSupplier(start classRef) bool {
	visited := map[string]bool{classKey(start): true}
	level := []classRef{start}
	for depth := 0; depth < ancestorDepthCap && len(level) > 0; depth++ {
		var next []classRef
		for _, cr := range level {
			for _, super := range cr.cm.supers {
				b := p.bindingOf(super, cr.rel, outerScope(cr.cm.scope()))
				if b.cm == nil {
					// Method-free only when proved: an import or full name, or a
					// bare java.lang spelling no nearer type binds (javaLangType).
					free := methodFreeJDK[b.proved] ||
						methodFreeJDK["java.lang."+super] && p.javaLangType(super, super, cr.rel, outerScope(cr.cm.scope()))
					if b.withheld || !free {
						return true
					}
					continue
				}
				ref := classRef{cm: b.cm, rel: b.rel}
				if !visited[classKey(ref)] {
					visited[classKey(ref)] = true
					next = append(next, ref)
				}
			}
		}
		level = next
	}
	return len(level) > 0 // past the depth cap: unknown
}

// memberMethodNames lists every method name start declares or inherits from
// an in-tree ancestor, sorted.
func (p *Parser) memberMethodNames(start classRef) []string {
	names := make(map[string]bool)
	chain := p.superclassChain(withOwnArgs(start))
	ifaces, _ := p.interfaceAncestors(chain)
	for _, cr := range append(chain, ifaces...) {
		for name := range cr.cm.methods {
			names[name] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// BuildView snapshots the Java types one full pass indexed, from that pass's
// results alone: each walk parse's passDecls. It reads nothing from disk. A
// candidate whose ID the pass did not publish keeps its place in selection
// with no ID, so it can still make a call ambiguous but never be a target. A
// canonical name two files declare stays, marked duplicate, so the path still
// counts as declaring it and no lookup of it succeeds. Nil when the pass
// parsed no Java file.
func (p *Parser) BuildView(results []*ast.ParseResult) *View {
	admitted := make(map[string]bool)
	var files []*passDecls
	var rels []string
	for _, r := range results {
		if r == nil {
			continue
		}
		for _, e := range r.Entities {
			if e != nil {
				admitted[e.ID] = true
			}
		}
		if pd, ok := r.JavaDecls.(*passDecls); ok && pd != nil {
			files = append(files, pd)
			rels = append(rels, r.Path)
		}
	}
	if len(files) == 0 {
		return nil
	}
	order := make([]int, len(files))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool { return rels[order[a]] < rels[order[b]] })

	view := &View{Types: make(map[string]*PeerType)}
	onlyAdmitted := func(cs []PeerCallable) []PeerCallable {
		out := make([]PeerCallable, len(cs))
		for i, c := range cs {
			if !admitted[c.ID] {
				c.ID = ""
			}
			out[i] = c
		}
		return out
	}
	for _, i := range order {
		for canonical, t := range files[i].types {
			if _, seen := view.Types[canonical]; seen {
				view.Types[canonical] = &PeerType{} // declared, never served
				continue
			}
			kept := &PeerType{Methods: make(map[string][]PeerCallable), Ctors: onlyAdmitted(t.Ctors)}
			for name, cs := range t.Methods {
				kept.Methods[name] = onlyAdmitted(cs)
			}
			view.Types[canonical] = kept
		}
	}
	return view
}

// selectPeer is selectByArity over a peer's candidates: the unique one whose
// parameter count accepts argc, never an ambiguous one.
func selectPeer(cands []PeerCallable, argc int) (string, bool) {
	var match []PeerCallable
	for _, c := range cands {
		if (callableSig{params: c.params, varargs: c.varargs}).accepts(argc) {
			match = append(match, c)
		}
	}
	if len(match) != 1 || match[0].ambiguous || match[0].ID == "" {
		return "", false
	}
	return match[0].ID, true
}

// peerType is the admitted type of another indexed repository that a binding
// names: only a name proved to leave the tree, never a withheld one, a marker
// echoing a spelling, or a name the tree may declare. A local lookup can miss
// the tree's own declaration (a layout it does not probe, a name two roots
// declare), and that miss must never grant peer proof (review round 1 on #837).
func (p *Parser) peerType(b typeBinding) *PeerType {
	if p.peers == nil || b.cm != nil || b.withheld || b.proved == "" || p.treeMayDeclare(b.proved) {
		return nil
	}
	return p.peers(b.proved)
}

// treeMayDeclare reports a file of the caller's own tree that could declare
// canonical or an enclosing type of it: any .java file whose path ends with
// the package path and a type name of the canonical name, at any depth, so
// any source root or module of the tree counts, provided the caller's own
// compilation can see it (visibleFrom).
func (p *Parser) treeMayDeclare(canonical string) bool {
	files := p.treeJavaFiles()
	segs := strings.Split(canonical, ".")
	for i := len(segs); i >= 2; i-- {
		want := strings.Join(segs[:i], "/") + ".java"
		for _, rel := range files[segs[i-1]+".java"] {
			if (rel == want || strings.HasSuffix(rel, "/"+want)) && visibleFrom(p.selfRel, rel) {
				return true
			}
		}
	}
	return false
}

// treeJavaFiles indexes the tree's .java files by base name, once per walk
// (the walk's scope) or once per standalone parse: a watch parse sees the tree
// as it is now. Hidden directories and nested repositories are left out, as
// the walk leaves them out.
func (p *Parser) treeJavaFiles() map[string][]string {
	if p.treeFiles != nil {
		return p.treeFiles
	}
	build := func() (any, error) {
		files := make(map[string][]string)
		_, err := inroot.Walk(p.repoRoot, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if info.IsDir() {
				if path != p.repoRoot && (strings.HasPrefix(info.Name(), ".") || gitboundary.IsBoundary(path)) {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(path, ".java") {
				if rel, rerr := filepath.Rel(p.repoRoot, path); rerr == nil {
					files[info.Name()] = append(files[info.Name()], filepath.ToSlash(rel))
				}
			}
			return nil
		})
		return files, err
	}
	var v any
	if scope := p.walkScope; scope != nil {
		v, _ = scope.Value(treeFilesKey{p.repoRoot}, build)
	} else {
		v, _ = build()
	}
	p.treeFiles, _ = v.(map[string][]string)
	if p.treeFiles == nil {
		p.treeFiles = map[string][]string{}
	}
	return p.treeFiles
}

// treeFilesKey keys a walk's tree index by root.
type treeFilesKey struct{ root string }
