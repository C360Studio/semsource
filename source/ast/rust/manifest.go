package rust

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// cargoToml is the part of a Cargo.toml that says which files are crate roots
// and which names reach another package of this source.
type cargoToml struct {
	Package *struct {
		Name      string
		Edition   any // a string, or {workspace = true}
		Workspace string
	}
	Lib               cargoTarget
	Bin               []cargoTarget
	Test              []cargoTarget
	Example           []cargoTarget
	Bench             []cargoTarget
	Dependencies      map[string]any
	DevDependencies   map[string]any `toml:"dev-dependencies"`
	BuildDependencies map[string]any `toml:"build-dependencies"`
	Target            map[string]struct {
		Dependencies      map[string]any
		DevDependencies   map[string]any `toml:"dev-dependencies"`
		BuildDependencies map[string]any `toml:"build-dependencies"`
	}
	Workspace *struct {
		Dependencies map[string]any
	}
}

type cargoTarget struct {
	Name string
	Path string
}

// pkg is one Cargo package of the source.
type pkg struct {
	dir     string // root-relative, "." at the root
	libName string
	libRoot string // "" when the package has no library
	targets []target
	deps    map[string]string // extern name → library root file
	// rootPaths marks edition 2015, where a `use` path starts at the crate root.
	rootPaths bool
}

type target struct {
	root string
	test bool
}

// manifest reads dir's Cargo.toml, or nil.
func (w *world) manifest(dir string) *cargoToml {
	if m, ok := w.manifests[dir]; ok {
		return m
	}
	var m *cargoToml
	rel := path.Join(dir, "Cargo.toml")
	if w.readable(rel) {
		if b, err := os.ReadFile(w.abs(rel)); err == nil {
			parsed := &cargoToml{}
			if toml.Unmarshal(b, parsed) == nil {
				m = parsed
			}
		}
	}
	w.manifests[dir] = m
	return m
}

// packageOf returns the package holding the file rel: the nearest directory
// above it with a [package], or with a lib.rs or main.rs when the source starts
// below its Cargo.toml. nil when there is neither.
func (w *world) packageOf(rel string) *pkg {
	for dir := path.Dir(rel); ; dir = path.Dir(dir) {
		if p := w.pkg(dir); p != nil {
			return p
		}
		if dir == "." {
			break
		}
	}
	for dir := path.Dir(rel); ; dir = path.Dir(dir) {
		bare := &pkg{dir: dir}
		for _, name := range []string{"lib.rs", "main.rs"} {
			if f := path.Join(dir, name); w.readable(f) {
				bare.targets = append(bare.targets, target{root: f})
			}
		}
		if len(bare.targets) > 0 {
			return bare
		}
		if dir == "." {
			return nil
		}
	}
}

// pkg builds dir's package, or nil when dir has no [package].
func (w *world) pkg(dir string) *pkg {
	if p, ok := w.pkgs[dir]; ok {
		return p
	}
	m := w.manifest(dir)
	if m == nil || m.Package == nil {
		w.pkgs[dir] = nil
		return nil
	}
	p := &pkg{dir: dir, rootPaths: m.Package.Edition == nil || m.Package.Edition == "2015", deps: map[string]string{}}
	w.pkgs[dir] = p // before the dependencies: they can point back
	p.libName, p.libRoot = w.library(dir, m)
	p.addTargets(w, m)

	for _, deps := range []map[string]any{m.Dependencies, m.DevDependencies, m.BuildDependencies} {
		w.addDeps(p, m, deps)
	}
	for _, t := range m.Target {
		for _, deps := range []map[string]any{t.Dependencies, t.DevDependencies, t.BuildDependencies} {
			w.addDeps(p, m, deps)
		}
	}
	return p
}

func (w *world) library(dir string, m *cargoToml) (name, root string) {
	name = strings.ReplaceAll(m.Package.Name, "-", "_")
	if m.Lib.Name != "" {
		name = m.Lib.Name
	}
	root = path.Join(dir, "src/lib.rs")
	if m.Lib.Path != "" {
		root = path.Join(dir, m.Lib.Path)
	}
	if !w.readable(root) {
		return name, ""
	}
	return name, root
}

func (p *pkg) addTargets(w *world, m *cargoToml) {
	seen := map[string]bool{}
	add := func(rel string, test bool) {
		if rel != "" && !seen[rel] && w.readable(rel) {
			seen[rel] = true
			p.targets = append(p.targets, target{root: rel, test: test})
		}
	}
	add(p.libRoot, false)
	add(path.Join(p.dir, "src/main.rs"), false)
	add(path.Join(p.dir, "build.rs"), false)
	for _, group := range []struct {
		dir      string
		declared []cargoTarget
		test     bool
	}{{"src/bin", m.Bin, false}, {"examples", m.Example, false}, {"benches", m.Bench, false}, {"tests", m.Test, true}} {
		for _, t := range group.declared {
			if t.Path != "" {
				add(path.Join(p.dir, t.Path), group.test)
			}
		}
		dir := path.Join(p.dir, group.dir)
		entries, _ := os.ReadDir(w.abs(dir)) // absent: no such targets
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".rs") {
				add(path.Join(dir, e.Name()), group.test)
			} else {
				add(path.Join(dir, e.Name(), "main.rs"), group.test)
			}
		}
	}
}

// addDeps records the dependencies that carry a path inside the source. One
// name that reaches two libraries (by platform) reaches neither.
func (w *world) addDeps(p *pkg, m *cargoToml, deps map[string]any) {
	for key, v := range deps {
		spec, _ := v.(map[string]any) // a bare version string is a registry crate
		base, renamed := p.dir, spec["package"] != nil
		if spec["workspace"] == true {
			wsDir, ws := w.workspaceOf(p.dir, m)
			if ws == nil {
				continue
			}
			spec, _ = ws.Workspace.Dependencies[key].(map[string]any)
			base, renamed = wsDir, spec["package"] != nil
		}
		rel, _ := spec["path"].(string)
		if rel == "" {
			continue
		}
		dir := path.Join(base, filepath.ToSlash(rel))
		dm := w.manifest(dir)
		if dm == nil || dm.Package == nil {
			continue
		}
		name, root := w.library(dir, dm)
		if renamed {
			name = strings.ReplaceAll(key, "-", "_")
		}
		if old, ok := p.deps[name]; ok && old != root {
			root = ""
		}
		p.deps[name] = root
	}
}

// workspaceOf finds the manifest whose [workspace.dependencies] a package
// inherits.
func (w *world) workspaceOf(dir string, m *cargoToml) (string, *cargoToml) {
	if m.Package.Workspace != "" {
		dir = path.Join(dir, m.Package.Workspace)
	}
	for ; ; dir = path.Dir(dir) {
		if ws := w.manifest(dir); ws != nil && ws.Workspace != nil {
			return dir, ws
		}
		if dir == "." || strings.HasPrefix(dir, "..") {
			return "", nil
		}
	}
}
