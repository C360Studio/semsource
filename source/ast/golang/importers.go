package golang

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/c360studio/semsource/internal/inroot"
)

// importersKey names one parser's importer map for one module in a WalkScope.
type importersKey struct {
	p         *Parser
	moduleDir string
}

// importersOf returns the admitted directories of dir's module whose
// production files import dir (go-test-implementers D2). The module's map is
// discovered once per bulk walk and shared with every parse that walk starts;
// a watch or standalone parse discovers it for itself (D5). A cancellation
// during discovery is recorded on the parse, which then fails, and no partial
// map is kept.
func (p *Parser) importersOf(dir string) []string {
	origin := p.moduleOrigin(dir)
	if origin.modulePath == "" || p.memo == nil || p.memo.err != nil {
		return nil
	}
	ctx := p.memo.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if p.memo.walk != nil {
		v, err := p.memo.walk.Value(importersKey{p: p, moduleDir: origin.moduleDir}, func() (any, error) {
			return p.discoverImporters(ctx, origin.moduleDir)
		})
		if err != nil {
			p.memo.err = err
			return nil
		}
		return v.(map[string][]string)[dir]
	}
	m, ok := p.memo.importers[origin.moduleDir]
	if !ok {
		var err error
		if m, err = p.discoverImporters(ctx, origin.moduleDir); err != nil {
			p.memo.err = err
			return nil
		}
		p.memo.importers[origin.moduleDir] = m
	}
	return m[dir]
}

// discoverImporters maps each directory of the module rooted at moduleDir to
// the admitted directories whose production files import it, through the
// existing module mapping and admission (methodImportDir, admitsDir). The
// walk follows D2: no link (the walk lists one without descending), no
// hidden or vendor directory, no directory of another module by the module
// resolver's own reading (moduleOrigin), and nothing the owning source's
// admission refuses. Importer lists are in walk (lexical) order. It polls ctx
// at every directory and returns its error.
func (p *Parser) discoverImporters(ctx context.Context, moduleDir string) (map[string][]string, error) {
	out := make(map[string][]string)
	// The starting module must itself satisfy D2: no hidden or vendor segment
	// anywhere on its path from the source root (review round 2 finding 3).
	// Its admission is the walk's first check below. A module below an
	// excluded directory has no importers.
	if moduleDir != "." {
		for _, seg := range strings.Split(filepath.ToSlash(moduleDir), "/") {
			if excludedDirName(seg) {
				return out, nil
			}
		}
	}
	root := filepath.Join(p.repoRoot, moduleDir)
	_, err := inroot.Walk(root, func(path string, info os.FileInfo, werr error) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if werr != nil || !info.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(p.repoRoot, path)
		if rerr != nil {
			return filepath.SkipDir
		}
		if path != root && excludedDirName(info.Name()) {
			return filepath.SkipDir
		}
		// Admission before module lookup: an excluded directory's go.mod is
		// never read (review round 2 finding 3).
		if !p.admitsDir(rel) {
			return filepath.SkipDir
		}
		if path != root && p.moduleOrigin(rel).moduleDir != moduleDir {
			return filepath.SkipDir // another module, as methodImportDir reads it
		}
		from := filepath.Join(rel, "x.go") // inRepoImportDir reads only the directory
		origin := p.moduleOrigin(rel)
		for imp := range p.packageScan(rel).importPaths {
			// methodImportDir's mapping, reordered: the target's admission
			// before its module lookup, so a refused target's go.mod is never
			// read (judge ruling, comment 7462014588).
			target, ok := p.inRepoImportDir(imp, from)
			if !ok {
				continue
			}
			target = filepath.Clean(target)
			if target == filepath.Clean(rel) || !p.admitsDir(target) {
				continue
			}
			if t := p.moduleOrigin(target); t.moduleDir != origin.moduleDir || t.modulePath != origin.modulePath {
				continue
			}
			out[target] = append(out[target], filepath.Clean(rel))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// A cancellation during the last directory's callback has no later entry
	// to stop at: check once more so the caller caches nothing (review round 2
	// finding 4).
	if cerr := ctx.Err(); cerr != nil {
		return nil, cerr
	}
	return out, nil
}

// excludedDirName reports a directory name D2 never searches: hidden or vendor.
func excludedDirName(name string) bool {
	return strings.HasPrefix(name, ".") || name == "vendor"
}
