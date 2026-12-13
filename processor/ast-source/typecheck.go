package astsource

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	semsourceast "github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
)

// typeCheck runs the Go type checker over a pass's results before anything
// fingerprints or publishes them, so the checked edges and each entity's
// provider ride the same publish as the hand edges (go-type-checked-uses-trial
// D1). Loads that fail are logged once per pass; the pass goes on with hand
// edges for their files (D5).
func (c *Component) typeCheck(ctx context.Context, pw *pathWatcher, results []*semsourceast.ParseResult, loads []golang.CheckLoad, peers golang.PeerLookup) {
	if pw.routes[".go"] != "go" {
		return
	}
	failures := golang.Check(ctx, golang.CheckConfig{Root: pw.root, Loads: loads, Peers: peers}, results)
	if len(failures) == 0 {
		return
	}
	reasons := make([]string, 0, len(failures))
	for _, f := range failures {
		reasons = append(reasons, f.Reason)
	}
	c.logger.Warn("Go type check fell back to hand-resolved edges",
		"path", pw.root, "failures", len(failures), "first", reasons[0])
}

// moduleLoads is one "./..." load per Go module holding a parsed Go file:
// the nearest directory at or above the file, within the root, with a go.mod.
func moduleLoads(root string, results []*semsourceast.ParseResult) []golang.CheckLoad {
	seen := map[string]string{} // directory → module directory ("" when none)
	mods := map[string]bool{}
	for _, r := range results {
		if r == nil || !strings.EqualFold(filepath.Ext(r.Path), ".go") {
			continue
		}
		if mod := moduleDirOf(root, filepath.Dir(filepath.Join(root, r.Path)), seen); mod != "" {
			mods[mod] = true
		}
	}
	loads := make([]golang.CheckLoad, 0, len(mods))
	for mod := range mods {
		loads = append(loads, golang.CheckLoad{Dir: mod, Pattern: "./..."})
	}
	slices.SortFunc(loads, func(a, b golang.CheckLoad) int { return strings.Compare(a.Dir, b.Dir) })
	return loads
}

func moduleDirOf(root, dir string, seen map[string]string) string {
	if mod, ok := seen[dir]; ok {
		return mod
	}
	mod := ""
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		mod = dir
	} else if parent := filepath.Dir(dir); dir != root && parent != dir && strings.HasPrefix(parent, root) {
		mod = moduleDirOf(root, parent, seen)
	}
	seen[dir] = mod
	return mod
}

// recheckPackage reparses the Go files of edited's package that this path
// indexes, type-checks the package with edited, and returns the siblings
// (D6). edited gets the package's checked edges or, when the package does
// not check, its hand edges and provider hand, as every sibling does.
//
// shortcut: importers outside the package are not re-checked, so one can
// keep a wrong live target until its own edit or the next reindex; the
// checked note discloses it. Add a reverse-dependency re-check when the
// trial report or a question needs one.
func (c *Component) recheckPackage(ctx context.Context, pw *pathWatcher, edited *semsourceast.ParseResult) []*semsourceast.ParseResult {
	if pw.routes[".go"] != "go" || !strings.EqualFold(filepath.Ext(edited.Path), ".go") {
		return nil
	}
	dir := filepath.Dir(filepath.ToSlash(edited.Path))
	pw.filesMu.Lock()
	var paths []string
	for rel := range pw.files {
		rel = filepath.ToSlash(rel)
		if rel != filepath.ToSlash(edited.Path) && filepath.Dir(rel) == dir && strings.EqualFold(filepath.Ext(rel), ".go") {
			paths = append(paths, rel)
		}
	}
	pw.filesMu.Unlock()
	slices.Sort(paths)

	peers := c.passPeers(pw)
	siblings := make([]*semsourceast.ParseResult, 0, len(paths))
	for _, rel := range paths {
		res, err := c.parseFile(ctx, pw, filepath.Join(pw.root, rel), peers)
		if err != nil || res == nil {
			continue
		}
		siblings = append(siblings, res)
	}
	all := append([]*semsourceast.ParseResult{edited}, siblings...)
	c.typeCheck(ctx, pw, all, []golang.CheckLoad{{Dir: filepath.Join(pw.root, dir), Pattern: "."}}, peers.lookup)
	return siblings
}

// publishSiblings republishes each sibling whose fingerprint differs from the
// one this process recorded, through the same path a watch edit takes, so an
// unchanged file whose checked edges or provider changed reconciles (D6).
func (c *Component) publishSiblings(ctx context.Context, pw *pathWatcher, siblings []*semsourceast.ParseResult) {
	for _, sib := range siblings {
		if c.refuseFoldedFile(pw, sib) {
			continue
		}
		fp := parseFingerprint(sib)
		old, known := c.getFileHash(pw, sib.Path)
		if known && old == fp {
			continue
		}
		if fe := sib.FileEntity; fe != nil {
			fe.ContainedBy = semsourceast.FileParentID(sib.Path, c.authority, pw.scopedSystem)
		}
		pw.dropFoldedTargets(sib)
		if err := c.publishAndRecord(ctx, pw, sib, fp, known); err != nil {
			c.logger.Warn("Failed to publish re-checked sibling",
				"path", sib.Path,
				"error", err)
			c.incrementErrors()
		}
	}
}
