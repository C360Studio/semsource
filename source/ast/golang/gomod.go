package golang

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/mod/modfile"

	"github.com/c360studio/semsource/internal/inroot"
)

// modOrigin records the nearest enclosing Go module for a package directory:
// the module path declared by the closest go.mod at or above the directory
// (bounded by repoRoot), and the repo-relative directory holding it. A zero
// modulePath means no module encloses the directory, and no in-repo import
// mapping is possible.
type modOrigin struct {
	sig        string
	modulePath string
	moduleDir  string
}

// moduleOrigin resolves and caches the nearest enclosing module for a
// repo-relative directory (go-callgraph-recall D2). The cache is validated by a
// size+mtime signature over go.mod at EVERY level of the walk — present or
// absent — so adding, removing, or editing any go.mod between the directory and
// the repo root invalidates the entry during watch instead of serving a stale
// module mapping.
func (p *Parser) moduleOrigin(dirRel string) modOrigin {
	if p.memo == nil {
		return p.findModuleOrigin(dirRel)
	}
	if o, ok := p.memo.origins[dirRel]; ok {
		return o
	}
	o := p.findModuleOrigin(dirRel)
	p.memo.origins[dirRel] = o
	return o
}

// findModuleOrigin is moduleOrigin without the per-parse memo.
func (p *Parser) findModuleOrigin(dirRel string) modOrigin {
	// A relPath that fell back to absolute (filepath.Rel failure) cannot be
	// mapped into the repo; refuse rather than walk the host filesystem.
	if dirRel == "" || filepath.IsAbs(dirRel) {
		return modOrigin{}
	}

	var sig strings.Builder
	nearest := ""
	for d := dirRel; ; d = filepath.Dir(d) {
		// A go.mod that resolves outside the root is absent: its module path
		// would map imports onto the repository from a file the walk never
		// reads.
		gomod := filepath.Join(p.repoRoot, d, "go.mod")
		if info, err := os.Stat(gomod); err == nil && !inroot.Escapes(p.repoRoot, gomod) {
			fmt.Fprintf(&sig, "%s:%d:%d;", d, info.Size(), info.ModTime().UnixNano())
			if nearest == "" {
				nearest = d
			}
		} else {
			fmt.Fprintf(&sig, "%s:absent;", d)
		}
		if d == "." {
			break
		}
	}

	if p.modCache == nil {
		p.modCache = make(map[string]modOrigin)
	}
	if cached, ok := p.modCache[dirRel]; ok && cached.sig == sig.String() {
		return cached
	}

	origin := modOrigin{sig: sig.String()}
	if nearest != "" {
		if mp := readModulePath(filepath.Join(p.repoRoot, nearest, "go.mod")); mp != "" {
			origin.modulePath = mp
			origin.moduleDir = nearest
		}
	}
	p.modCache[dirRel] = origin
	return origin
}

// inRepoImportDir maps an import path to a repo-relative package directory when
// the path lies inside the calling file's nearest enclosing module. Anything
// outside that module — the standard library, third-party modules, a nested
// module with its own path — reports false and stays an external reference.
// Nested modules are safe by construction: their import path either carries the
// enclosing module's prefix and maps to the true directory, or it doesn't match
// at all.
func (p *Parser) inRepoImportDir(importPath, fromRelPath string) (string, bool) {
	origin := p.moduleOrigin(filepath.Dir(fromRelPath))
	if origin.modulePath == "" {
		return "", false
	}
	if importPath == origin.modulePath {
		return origin.moduleDir, true
	}
	if rest, ok := strings.CutPrefix(importPath, origin.modulePath+"/"); ok {
		return filepath.Join(origin.moduleDir, filepath.FromSlash(rest)), true
	}
	return "", false
}

// methodImportDir is inRepoImportDir for method resolution, which also
// requires the target directory to belong to the importer's module: a
// directory under a nested go.mod is a different module, which the go tool
// resolves through requirements and replacements this mapping cannot see, so it
// is declined (go-method-call-edges review round 2). Function calls keep
// inRepoImportDir as it was (review round 9).
func (p *Parser) methodImportDir(importPath, fromRelPath string) (string, bool) {
	// An import withheld by the round-6 narrowing, peers or none (#641), gets
	// no directory its path alone suggests: constructors and methods through
	// it stay unresolved.
	if p.importUnresolved(importPath, fromRelPath) {
		return "", false
	}
	dir, ok := p.inRepoImportDir(importPath, fromRelPath)
	if !ok {
		return "", false
	}
	origin := p.moduleOrigin(filepath.Dir(fromRelPath))
	if target := p.moduleOrigin(dir); target.moduleDir != origin.moduleDir || target.modulePath != origin.modulePath {
		return "", false
	}
	return dir, true
}

// readModulePath extracts the module path from a go.mod with Go's module-file
// grammar (a parenthesised or quoted directive reads as the go command reads
// it). Empty on any malformation — an unreadable module declaration disables
// in-repo mapping rather than guessing.
func readModulePath(gomodAbs string) string {
	data, err := os.ReadFile(gomodAbs)
	if err != nil {
		return ""
	}
	return modulePathOf(data)
}

// modulePathOf is the module path a go.mod's contents declare, read with Go's
// module-file grammar (a parenthesised block or a quoted, escaped path reads as
// the go command reads it), or "".
func modulePathOf(data []byte) string {
	f, err := modfile.ParseLax("go.mod", data, nil)
	if err != nil || f.Module == nil {
		return ""
	}
	return f.Module.Mod.Path
}

// ReadRootModule reads the module path the root go.mod of repoRoot declares,
// once and uncached: a pass's claim of the module it serves
// (go-cross-repository-call-edges R2-A). A go.mod that is absent, a dangling
// link, or a link confirmed to resolve outside the root yields "" and no
// error: the root declares no module. Any other lookup or read failure, or a
// go.mod that declares no module (no Go tool accepts it; an editor may be
// mid-save), is an error, and the pass keeps its previous view.
func ReadRootModule(repoRoot string) (string, error) {
	mod, present, err := readManifest(repoRoot, "go.mod")
	if err != nil {
		return "", fmt.Errorf("root go.mod: %w", err)
	}
	if !present {
		return "", nil
	}
	return mod, nil
}

// readManifest reads the module path of the go.mod at rel under repoRoot,
// without the module cache. present is false, with no error, only when the
// file is confirmed absent: no file, a dangling link, or a link that resolves
// outside the root. A lookup the operating system refused, a read failure, or
// a file that does not parse or declares no module is an error. The read opens
// the resolved file through os.Root at the resolved root, so it cannot leave
// the root even if a link changes in between.
func readManifest(repoRoot, rel string) (mod string, present bool, err error) {
	data, present, err := manifestData(repoRoot, rel)
	if err != nil || !present {
		return "", false, err
	}
	f, err := modfile.ParseLax(rel, data, nil)
	if err != nil {
		return "", false, err
	}
	if f.Module == nil || f.Module.Mod.Path == "" {
		return "", false, fmt.Errorf("%s declares no module", rel)
	}
	return f.Module.Mod.Path, true, nil
}

// manifestData reads the go.mod at rel under repoRoot as readManifest does:
// absent only when confirmed absent, through os.Root at the resolved root.
func manifestData(repoRoot, rel string) (data []byte, present bool, err error) {
	resolvedRoot, target, present, err := locateManifest(repoRoot, rel)
	if err != nil || !present {
		return nil, false, err
	}
	root, err := os.OpenRoot(resolvedRoot)
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	if data, err = root.ReadFile(target); err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// replacedPaths returns the module paths the go.mod at rel replaces, whatever
// the replacement's target or version: an import they cover is resolved by the
// go command through a replacement this index does not follow, so it is never
// attributed to another checkout (round-6 ruling 7533520338). replace is a
// main-module directive, so the file is parsed strictly, as the go command
// parses the module it builds; a file that does not parse is an error.
func replacedPaths(repoRoot, rel string) ([]string, error) {
	data, present, err := manifestData(repoRoot, rel)
	if err != nil || !present {
		return nil, err
	}
	f, err := modfile.Parse(rel, data, nil)
	if err != nil {
		return nil, err
	}
	olds := make([]string, 0, len(f.Replace))
	for _, r := range f.Replace {
		olds = append(olds, r.Old.Path)
	}
	return olds, nil
}

// inRootTarget classifies abs, a path under repoRoot that may be a link:
// inside when it resolves inside the root; not inside, with no error, when it
// is confirmed absent (including a dangling link) or resolves outside the root;
// an error when a lookup the operating system refused leaves it unknown.
func inRootTarget(repoRoot, abs string) (inside bool, err error) {
	if _, err := os.Stat(abs); err != nil {
		if isAbsent(err) {
			return false, nil
		}
		return false, err
	}
	resolvedRoot, err := inroot.Resolve(repoRoot)
	if err != nil {
		return false, err
	}
	if _, err := inroot.Resolve(abs); err != nil {
		return false, err
	}
	return inroot.Inside(resolvedRoot, abs), nil
}

// manifestPresent classifies the go.mod at rel under repoRoot without the
// module cache: present, confirmed absent (no file, a dangling link, or a link
// that resolves outside the root), or an error when a lookup was refused.
func manifestPresent(repoRoot, rel string) (bool, error) {
	_, _, present, err := locateManifest(repoRoot, rel)
	return present, err
}

// locateManifest is manifestPresent that also returns the resolved root and
// the file's resolved path relative to it, for readManifest.
func locateManifest(repoRoot, rel string) (resolvedRoot, target string, present bool, err error) {
	gomod := filepath.Join(repoRoot, rel)
	if _, err := os.Stat(gomod); err != nil {
		if isAbsent(err) {
			return "", "", false, nil // no file, or a dangling link
		}
		return "", "", false, err
	}
	if resolvedRoot, err = inroot.Resolve(repoRoot); err != nil {
		return "", "", false, err
	}
	resolved, err := inroot.Resolve(gomod)
	if err != nil {
		return "", "", false, err
	}
	target, err = filepath.Rel(resolvedRoot, resolved)
	if err != nil || target == ".." || strings.HasPrefix(target, ".."+string(filepath.Separator)) {
		return "", "", false, nil // resolves outside the root: absent
	}
	return resolvedRoot, target, true, nil
}

// isAbsent reports whether a lookup error means the path is not there.
func isAbsent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}
