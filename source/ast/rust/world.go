package rust

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/source/ast"
)

// world is the source's packages and module trees as of one moment. A bulk walk
// shares one; a watch parse builds its own, re-reading only files whose size or
// time changed, so an edited neighbour is seen.
type world struct {
	p         *Parser
	checked   map[string]*fileSyntax // read or revalidated by this world; nil when unreadable
	manifests map[string]*cargoToml
	pkgs      map[string]*pkg
	crates    map[string]*crate
	published map[string]bool
	linked    map[string]bool // directories the walk reaches only through a link
}

// crate is one compiled unit: a root file and the modules it reaches.
type crate struct {
	w      *world
	pkg    *pkg
	root   *mod
	mods   []*mod
	macros map[string]bool
	// detached: no crate root reaches root's file, so `crate::` names a module
	// this model does not know.
	detached bool
	methods  map[string]map[string][]def // type ID → method name → inherent methods
}

// mod is a module of one crate. syn is nil when its items are unknown: no file,
// a file the source does not read, or a path that depends on the build.
type mod struct {
	crate    *crate
	parent   *mod
	vis      visibility
	syn      *scopeMod
	file     *fileSyntax
	childDir string // where its `mod x;` files are
	test     bool
	kids     map[string][]*mod
}

type worldKey struct{ p *Parser }

// worldFor returns the world to resolve syntax in.
func (p *Parser) worldFor(ctx context.Context, syntax *fileSyntax) *world {
	fresh := func() *world {
		return &world{p: p, checked: map[string]*fileSyntax{}, manifests: map[string]*cargoToml{},
			pkgs: map[string]*pkg{}, crates: map[string]*crate{}, published: map[string]bool{}, linked: map[string]bool{}}
	}
	scope := ast.WalkScopeFrom(ctx)
	if scope == nil {
		return fresh()
	}
	v, _ := scope.Value(worldKey{p}, func() (any, error) { return fresh(), nil })
	w := v.(*world)
	if seen := w.checked[filepath.ToSlash(syntax.rel)]; seen != nil && seen.hash != syntax.hash {
		return fresh() // the file changed during the walk
	}
	return w
}

func (w *world) abs(rel string) string { return filepath.Join(w.p.repoRoot, filepath.FromSlash(rel)) }

// readable reports whether rel is a regular file the walk could reach.
func (w *world) readable(rel string) bool {
	if rel == ".." || strings.HasPrefix(rel, "../") || path.IsAbs(rel) {
		return false
	}
	if dir := path.Dir(rel); w.p.admitDir != nil {
		if !w.p.admitDir(dir) {
			return false
		}
	} else if dir != "." && slices.ContainsFunc(strings.Split(dir, "/"), hiddenOrExcluded) {
		return false
	}
	if w.viaLink(path.Dir(rel)) {
		return false
	}
	abs := w.abs(rel)
	st, err := os.Stat(abs)
	return err == nil && st.Mode().IsRegular() && !inroot.Escapes(w.p.repoRoot, abs)
}

// viaLink reports whether dir, or a directory above it in the source, is a
// symbolic link: the walk lists one without descending it.
func (w *world) viaLink(dir string) bool {
	if dir == "." {
		return false
	}
	linked, seen := w.linked[dir]
	if !seen {
		st, err := os.Lstat(w.abs(dir))
		linked = err == nil && st.Mode()&os.ModeSymlink != 0 || w.viaLink(path.Dir(dir))
		w.linked[dir] = linked
	}
	return linked
}

func hiddenOrExcluded(seg string) bool { return strings.HasPrefix(seg, ".") || seg == "node_modules" }

// file returns rel's declarations, or nil when the source does not read it.
func (w *world) file(rel string) *fileSyntax {
	if f, ok := w.checked[rel]; ok {
		return f
	}
	f := w.load(rel)
	w.checked[rel] = f
	return f
}

func (w *world) load(rel string) *fileSyntax {
	if !strings.EqualFold(path.Ext(rel), ".rs") || !w.readable(rel) {
		return nil
	}
	st, err := os.Stat(w.abs(rel))
	if err != nil {
		return nil
	}
	cached := w.p.files[rel]
	if cached != nil && cached.size == st.Size() && cached.modTime == st.ModTime().UnixNano() {
		return cached
	}
	content, err := os.ReadFile(w.abs(rel))
	if err != nil {
		return nil
	}
	hash := ast.ComputeHash(content)
	if cached == nil || cached.hash != hash {
		tree, err := w.p.parser.ParseCtx(context.Background(), nil, content)
		if err != nil {
			return nil
		}
		defer tree.Close()
		x := &extractor{p: w.p, rel: filepath.FromSlash(rel), src: content}
		cached = x.file(tree.RootNode())
		cached.hash = hash
	}
	cached.size, cached.modTime = st.Size(), st.ModTime().UnixNano()
	w.p.files[rel] = cached
	return cached
}

// publishes reports whether the source emits f's symbols.
func (w *world) publishes(f *fileSyntax) bool {
	if w.p.admitFile == nil {
		return true
	}
	ok, seen := w.published[f.rel]
	if !seen {
		ok = w.p.admitFile(f.rel, f.symbols)
		w.published[f.rel] = ok
	}
	return ok
}

// crateAt returns the crate whose root file is rel.
func (w *world) crateAt(rel string, p *pkg) *crate {
	if c, ok := w.crates[rel]; ok {
		return c
	}
	c := &crate{w: w, pkg: p, macros: map[string]bool{}}
	w.crates[rel] = c
	c.root = &mod{crate: c, vis: visPublic}
	w.attach(c.root, rel, path.Dir(rel))
	return c
}

// attach gives m the items of the file rel and builds the modules below it.
func (w *world) attach(m *mod, rel, childDir string) {
	for up := m.parent; up != nil; up = up.parent {
		if up.file != nil && filepath.ToSlash(up.file.rel) == rel {
			return // a file that declares itself
		}
	}
	f := w.file(rel)
	if f == nil {
		return
	}
	for name := range f.macros {
		m.crate.macros[name] = true
	}
	w.fill(m, f, f.root, childDir, path.Dir(rel))
}

// fill builds m from syn. pathBase is where a #[path] in it starts.
func (w *world) fill(m *mod, f *fileSyntax, syn *scopeMod, childDir, pathBase string) {
	m.file, m.syn, m.childDir = f, syn, childDir
	m.test = m.test || syn.test
	m.kids = map[string][]*mod{}
	m.crate.mods = append(m.crate.mods, m)
	for _, s := range syn.subs {
		k := &mod{crate: m.crate, parent: m, vis: s.vis, test: m.test}
		m.kids[s.name] = append(m.kids[s.name], k)
		dir := path.Join(childDir, s.name)
		w.fill(k, f, s, dir, dir)
	}
	for _, d := range syn.decls {
		k := &mod{crate: m.crate, parent: m, vis: d.vis, test: m.test || d.test}
		m.kids[d.name] = append(m.kids[d.name], k)
		flat, nested := path.Join(childDir, d.name+".rs"), path.Join(childDir, d.name, "mod.rs")
		switch {
		case d.doubtful:
		case d.path != "":
			rel := path.Join(pathBase, d.path)
			w.attach(k, rel, path.Dir(rel))
		case w.file(flat) != nil:
			w.attach(k, flat, path.Join(childDir, d.name))
		default:
			w.attach(k, nested, path.Join(childDir, d.name))
		}
	}
}

// nodesFor returns the modules, over every crate of its package that reaches
// the file, whose items are written in syntax. A file no crate reaches, as when
// a macro declares its module, is resolved alone: its crate root is unknown.
func (w *world) nodesFor(syntax *fileSyntax) []*mod {
	rel := filepath.ToSlash(syntax.rel)
	var out []*mod
	p := w.packageOf(rel)
	if p != nil {
		for _, t := range p.targets {
			c := w.crateAt(t.root, p)
			if t.test {
				c.root.test = true
			}
			for _, m := range c.modsIn(rel) {
				m.test = m.test || t.test
				out = append(out, m)
			}
		}
	}
	if len(out) == 0 {
		if p == nil {
			p = &pkg{dir: path.Dir(rel)}
		}
		c := w.crateAt(rel, p)
		c.detached = true
		out = c.modsIn(rel)
	}
	return out
}

// modsIn returns the crate's modules whose items are written in rel.
func (c *crate) modsIn(rel string) []*mod {
	var out []*mod
	for _, m := range c.mods {
		if filepath.ToSlash(m.file.rel) == rel {
			out = append(out, m)
		}
	}
	return out
}

// at returns the nodes that are the module syn.
func at(nodes []*mod, syn *scopeMod) []*mod {
	var out []*mod
	for _, m := range nodes {
		if m.syn.start == syn.start && len(m.syn.scope) == len(syn.scope) {
			out = append(out, m)
		}
	}
	return out
}

// fileIsTest reports a file only test code reaches, or one in a package's
// tests directory.
func fileIsTest(nodes []*mod, rel string) bool {
	top := false
	for _, m := range nodes {
		if len(m.syn.scope) > 0 {
			continue // an inline module; its own items are marked already
		}
		if !m.test {
			in := path.Join(m.crate.pkg.dir, "tests") + "/"
			return strings.HasPrefix(filepath.ToSlash(rel), in)
		}
		top = true
	}
	return top
}
