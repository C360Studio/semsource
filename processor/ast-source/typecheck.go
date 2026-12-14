package astsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/c360studio/semsource/internal/gitboundary"
	"github.com/c360studio/semsource/internal/inroot"
	semsourceast "github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
)

// typeCheck runs the Go type checker over a pass's results before anything
// fingerprints or publishes them, so the checked edges and each entity's
// provider ride the same publish as the hand edges (go-type-checked-uses-trial
// D1). Every checked target passes the Go parser's own import admission with
// the pass's peers, under parseMu, which serializes the parser. decls are the
// root's declarations outside results that a target may name. Loads that fail
// are logged once per pass; the pass goes on with hand edges for their files
// (D5).
func (c *Component) typeCheck(ctx context.Context, pw *pathWatcher, results []*semsourceast.ParseResult, loads []golang.CheckLoad, peers passPeers, decls golang.DeclIndex) *golang.Resolution {
	if pw.routes[".go"] != "go" {
		return nil
	}
	cfg := golang.CheckConfig{Root: pw.root, Loads: loads, Decls: decls}
	var res *golang.Resolution
	var failures []golang.CheckFailure
	c.withAdmission(pw, peers, func(adm golang.Admission) {
		cfg.Admission = adm
		res, failures = golang.Resolve(ctx, cfg, results)
		res.Apply(results, adm)
	})
	if len(failures) == 0 {
		return res
	}
	reasons := make([]string, 0, len(failures))
	for _, f := range failures {
		reasons = append(reasons, f.Reason)
	}
	c.logger.Warn("Go type check fell back to hand-resolved edges",
		"path", pw.root, "failures", len(failures), "first", reasons[0])
	return res
}

// withAdmission runs fn with the Go parser's import admission for peers,
// under parseMu, which serializes the parser (the zero Admission when the
// path has no Go parser).
func (c *Component) withAdmission(pw *pathWatcher, peers passPeers, fn func(golang.Admission)) {
	pw.parseMu.Lock()
	defer pw.parseMu.Unlock()
	gp, ok := pw.parsers["go"].(*golang.Parser)
	if !ok {
		fn(golang.Admission{})
		return
	}
	gp.SetPeers(peers.lookup, peers.root)
	defer gp.SetPeers(nil, "")
	fn(gp.Admission())
}

// reapplySeedCheck gives a frozen re-link's results the seed's type check,
// with outside uses mapped through this pass's peers, without running the go
// command: the re-link's guard established the same parse and module files,
// and every package input the go command read stays as the seed read it
// (one-shot-relationship-links D2; #716 review 3, finding 6).
func (c *Component) reapplySeedCheck(pw *pathWatcher, results []*semsourceast.ParseResult, peers passPeers) {
	c.withAdmission(pw, peers, func(adm golang.Admission) {
		pw.seedResolution.Apply(results, adm)
	})
}

// setGoDecls replaces pw's Go declaration table after a full pass.
func (pw *pathWatcher) setGoDecls(results []*semsourceast.ParseResult) {
	d := golang.DeclsOf(results)
	pw.goDeclsMu.Lock()
	pw.goDecls = d
	pw.goDeclsMu.Unlock()
}

// updateGoDecls records the files of results in pw's declaration table and
// drops removed, after a watch parse or a re-check.
func (pw *pathWatcher) updateGoDecls(results []*semsourceast.ParseResult, removed ...string) {
	d := golang.DeclsOf(results)
	pw.goDeclsMu.Lock()
	if pw.goDecls == nil {
		pw.goDecls = golang.DeclIndex{}
	}
	maps.Copy(pw.goDecls, d)
	for _, rel := range removed {
		delete(pw.goDecls, filepath.ToSlash(rel))
	}
	pw.goDeclsMu.Unlock()
}

// goDeclsSnapshot is a copy of pw's declaration table.
func (pw *pathWatcher) goDeclsSnapshot() golang.DeclIndex {
	pw.goDeclsMu.Lock()
	defer pw.goDeclsMu.Unlock()
	return maps.Clone(pw.goDecls)
}

// checkInputFiles are the files beside a module's go.mod that decide how the
// type checker loads it: the go version and requirements, sums, a workspace
// and a vendor manifest.
var checkInputFiles = []string{"go.mod", "go.sum", "go.work", "go.work.sum", filepath.Join("vendor", "modules.txt")}

// checkInputs hashes, for every module a full pass of results loads, each
// checkInputFiles entry (absent reads as ""), and every go.work above the
// module within the root: what a frozen re-link must find unchanged besides
// the hand pass's own inputs (one-shot-relationship-links D2).
func checkInputs(root string, results []*semsourceast.ParseResult) map[string]string {
	out := map[string]string{}
	hash := func(abs string) {
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			return
		}
		if inroot.Escapes(root, abs) {
			out[filepath.ToSlash(rel)] = "escapes the root" // never read
			return
		}
		b, err := os.ReadFile(abs)
		if err != nil {
			out[filepath.ToSlash(rel)] = ""
			return
		}
		sum := sha256.Sum256(b)
		out[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
	}
	for _, l := range moduleLoads(root, results) {
		for _, f := range checkInputFiles {
			hash(filepath.Join(l.Dir, f))
		}
		for dir := filepath.Dir(l.Dir); strings.HasPrefix(dir, root) && dir != l.Dir; dir = filepath.Dir(dir) {
			hash(filepath.Join(dir, "go.work"))
			if dir == root || filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return out
}

// moduleLoads is one "./..." load per Go module holding a parsed Go file:
// the nearest directory at or above the file, within the root, with a go.mod.
// Beside "./..." each loads every package of its module that declares a field
// entity, as a watch re-check does (recheckLoad), so a seed, a re-check and a
// sweep read the same field owners from source, including a package "./..."
// skips (go-field-entities D3; #722 judge ruling on review 3).
func moduleLoads(root string, results []*semsourceast.ParseResult) []golang.CheckLoad {
	seen := map[string]string{} // directory → module directory ("" when none)
	mods := map[string]map[string]bool{}
	for _, r := range results {
		if r == nil || !strings.EqualFold(filepath.Ext(r.Path), ".go") {
			continue
		}
		dir := filepath.Dir(filepath.Join(root, r.Path))
		mod := moduleDirOf(root, dir, seen)
		if mod == "" {
			continue
		}
		if mods[mod] == nil {
			mods[mod] = map[string]bool{}
		}
		if slices.ContainsFunc(r.Entities, func(e *semsourceast.CodeEntity) bool { return e.Type == semsourceast.TypeField }) {
			mods[mod][modulePattern(mod, dir)] = true
		}
	}
	loads := make([]golang.CheckLoad, 0, len(mods))
	for mod, owners := range mods {
		loads = append(loads, golang.CheckLoad{Dir: mod, Pattern: "./...", Also: slices.Sorted(maps.Keys(owners))})
	}
	slices.SortFunc(loads, func(a, b golang.CheckLoad) int { return strings.Compare(a.Dir, b.Dir) })
	return loads
}

// modulePattern is the go command pattern naming directory d from its
// module directory mod ("." or "./rel").
func modulePattern(mod, d string) string {
	rel, err := filepath.Rel(mod, d)
	if err != nil || rel == "." {
		return "."
	}
	return "./" + filepath.ToSlash(rel)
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
	if !strings.EqualFold(filepath.Ext(edited.Path), ".go") {
		return nil
	}
	return c.recheckDir(ctx, pw, filepath.Dir(filepath.ToSlash(edited.Path)), edited, edited.Path)
}

// recheckDir re-checks the package in the root-relative dir after one of its
// files changed: edited, when it parsed, joins the check; skip (its path) is
// never re-read as a sibling, so a file that failed to parse, or was removed,
// reaches the check only through the go command, and the package's other
// files fall back to hand edges when it no longer checks (D6). Each sibling
// is re-read only while it is still a file inside the root and outside a
// nested repository, the walk's and the watcher's boundaries. It returns the
// siblings, to republish where they changed.
func (c *Component) recheckDir(ctx context.Context, pw *pathWatcher, dir string, edited *semsourceast.ParseResult, skip string) []*semsourceast.ParseResult {
	if pw.routes[".go"] != "go" {
		return nil
	}
	skip = filepath.ToSlash(skip)
	pw.filesMu.Lock()
	var paths []string
	for rel := range pw.files {
		rel = filepath.ToSlash(rel)
		if rel != skip && filepath.Dir(rel) == dir && strings.EqualFold(filepath.Ext(rel), ".go") {
			paths = append(paths, rel)
		}
	}
	pw.filesMu.Unlock()
	slices.Sort(paths)

	peers := c.passPeers(pw)
	siblings := make([]*semsourceast.ParseResult, 0, len(paths))
	for _, rel := range paths {
		abs := filepath.Join(pw.root, rel)
		if inroot.Escapes(pw.root, abs) || gitboundary.Under(pw.root, abs) {
			continue
		}
		res, err := c.parseFile(ctx, pw, abs, peers)
		if err != nil || res == nil {
			continue
		}
		siblings = append(siblings, res)
	}
	all := siblings
	if edited != nil {
		all = append([]*semsourceast.ParseResult{edited}, siblings...)
	}
	if len(all) == 0 {
		return nil
	}
	decls := pw.goDeclsSnapshot()
	c.typeCheck(ctx, pw, all, []golang.CheckLoad{recheckLoad(pw.root, dir, decls)}, peers, decls)
	pw.updateGoDecls(all)
	return siblings
}

// mayBeInterface reports whether d can declare an interface: an interface,
// or a defined type, whose underlying type the go command decides (type J
// api.I).
func mayBeInterface(d golang.Decl) bool {
	return d.Type == semsourceast.TypeInterface || d.Type == semsourceast.TypeType
}

// loadedBeside reports whether a re-check loads d's package from source beside
// the edited one: it may declare an interface, or it declares a field entity,
// whose uses match only by a position export data may not carry
// (go-field-entities D3; #722 review 1, finding 1).
func loadedBeside(d golang.Decl) bool {
	return mayBeInterface(d) || d.Type == semsourceast.TypeField
}

// recheckLoad is the load of the package in the root-relative dir, run from
// its module's directory with every other package of that module that
// may declare an interface or declares a field entity beside it, so the
// package's types are compared with the same interfaces a full pass compares
// them with (D2) and its field uses match from source, while only the package
// itself is applied.
func recheckLoad(root, dir string, decls golang.DeclIndex) golang.CheckLoad {
	abs := filepath.Join(root, dir)
	seen := map[string]string{}
	mod := moduleDirOf(root, abs, seen)
	if mod == "" {
		return golang.CheckLoad{Dir: abs, Pattern: "."}
	}
	pattern := func(d string) string { return modulePattern(mod, d) }
	also := map[string]bool{}
	for rel, ds := range decls {
		d := filepath.Join(root, filepath.Dir(rel))
		if d == abs || !slices.ContainsFunc(ds, loadedBeside) {
			continue
		}
		if moduleDirOf(root, d, seen) == mod {
			also[pattern(d)] = true
		}
	}
	return golang.CheckLoad{Dir: mod, Pattern: pattern(abs), Also: slices.Sorted(maps.Keys(also))}
}

// publishSiblings republishes each sibling whose fingerprint differs from the
// one this process recorded, through the same path a watch edit takes, so an
// unchanged file whose checked edges or provider changed reconciles (D6).
func (c *Component) publishSiblings(ctx context.Context, pw *pathWatcher, siblings []*semsourceast.ParseResult) {
	for _, sib := range siblings {
		if c.refuseFoldedFile(pw, sib) {
			continue
		}
		pw.dropFoldedTargets(sib)
		fp := parseFingerprint(sib)
		old, known := c.getFileHash(pw, sib.Path)
		if known && old == fp {
			continue
		}
		if fe := sib.FileEntity; fe != nil {
			fe.ContainedBy = semsourceast.FileParentID(sib.Path, c.authority, pw.scopedSystem)
		}
		if err := c.publishAndRecord(ctx, pw, sib, fp, known); err != nil {
			c.logger.Warn("Failed to publish re-checked sibling",
				"path", sib.Path,
				"error", err)
			c.incrementErrors()
		}
	}
}
