package golang

import (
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
// a watch or standalone parse discovers it for itself (D5).
func (p *Parser) importersOf(dir string) []string {
	origin := p.moduleOrigin(dir)
	if origin.modulePath == "" || p.memo == nil {
		return nil
	}
	if p.memo.walk != nil {
		m := p.memo.walk.Value(importersKey{p: p, moduleDir: origin.moduleDir}, func() any {
			return p.discoverImporters(origin.moduleDir)
		}).(map[string][]string)
		return m[dir]
	}
	m, ok := p.memo.importers[origin.moduleDir]
	if !ok {
		m = p.discoverImporters(origin.moduleDir)
		p.memo.importers[origin.moduleDir] = m
	}
	return m[dir]
}

// discoverImporters maps each directory of the module rooted at moduleDir to
// the admitted directories whose production files import it, through the
// existing module mapping and admission (methodImportDir, admitsDir). The
// walk follows the source walk's rules: no link, hidden or `_` directory, no
// testdata, no nested module, nothing the directory admission refuses.
// Importer lists are in walk (lexical) order.
func (p *Parser) discoverImporters(moduleDir string) map[string][]string {
	out := make(map[string][]string)
	root := filepath.Join(p.repoRoot, moduleDir)
	_, _ = inroot.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || !info.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(p.repoRoot, path)
		if rerr != nil {
			return filepath.SkipDir
		}
		if path != root {
			base := info.Name()
			if strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") || base == "testdata" {
				return filepath.SkipDir
			}
			if _, serr := os.Stat(filepath.Join(path, "go.mod")); serr == nil {
				// Another module: methodImportDir would refuse its imports
				// anyway; skipping saves walking it.
				return filepath.SkipDir
			}
		}
		if !p.admitsDir(rel) {
			return filepath.SkipDir
		}
		from := filepath.Join(rel, "x.go") // methodImportDir reads only the directory
		for imp := range p.packageScan(rel).importPaths {
			target, ok := p.methodImportDir(imp, from)
			if !ok || filepath.Clean(target) == filepath.Clean(rel) {
				continue
			}
			target = filepath.Clean(target)
			out[target] = append(out[target], filepath.Clean(rel))
		}
		return nil
	})
	return out
}
