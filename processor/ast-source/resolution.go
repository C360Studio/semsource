package astsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"sync"

	"github.com/c360studio/semsource/internal/buildoutput"
	"github.com/c360studio/semsource/internal/gitboundary"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// dirAdmitter is implemented by parsers whose resolution reads declarations in
// other directories (Go's package scan). The source hands it the walk's own
// directory rules, so a resolved edge never targets an entity the walk never
// publishes (go-method-call-edges review round 1).
type dirAdmitter interface {
	SetDirAdmission(admit func(dir string) bool)
}

// admitsDir reports whether this path's walk (parseDirectory) indexes the
// root-relative directory dir: no segment excluded or hidden, and no nested git
// root on the way down.
func (pw *pathWatcher) admitsDir(dir string) bool {
	dir = filepath.ToSlash(filepath.Clean(dir))
	if dir == "." {
		return true
	}
	cur := pw.root
	for _, seg := range strings.Split(dir, "/") {
		if pw.excludes[seg] || strings.HasPrefix(seg, ".") {
			return false
		}
		cur = filepath.Join(cur, seg)
		if gitboundary.IsBoundary(cur) || buildoutput.IsCargoTarget(cur) {
			return false
		}
	}
	return true
}

// parseFingerprint is what a sweep compares to decide a file is unchanged: its
// content hash plus a digest of every entity's cross-file-resolved targets
// (calls, implements, references, embeds, parameters, returns). A file whose
// own bytes are unchanged but whose targets moved (a dependency's field type
// or method edited, a method moved between files, an interface that gained a
// method) reads as changed, so the sweep republishes and reconciles it and the
// old edge leaves the graph. "" when the parser reported no content hash.
//
// shortcut: only the periodic sweep reconciles such a file. A watch edit to
// another file that moves its targets (an interface's or a sibling's methods,
// a competing or constrained declaration, the package's imports) leaves the
// old edge until the next sweep, and a watch-only source (no index_interval)
// keeps it until the file itself changes. Upgrade when watch events can name
// dependent files.
func parseFingerprint(r *semsourceast.ParseResult) string {
	if r.Hash == "" {
		return ""
	}
	h := sha256.New()
	for _, e := range r.Entities {
		h.Write([]byte(e.ID))
		h.Write([]byte{0})
		// Every edge list a parser resolves against other files, so a
		// sweep republishes a file whose targets moved without its bytes
		// changing (go-interface-implementers D6).
		for _, list := range [][]string{e.Calls, e.Implements, e.References, e.Embeds, e.Parameters, e.Returns, e.Uses, {e.Provider}} {
			for _, target := range list {
				h.Write([]byte(target))
				h.Write([]byte{0})
			}
			h.Write([]byte{2})
		}
		// Another file can decide this too: `#[cfg(test)] mod x;` marks x.rs.
		if e.Test {
			h.Write([]byte{3})
		}
		h.Write([]byte{1})
	}
	return r.Hash + ":" + hex.EncodeToString(h.Sum(nil))
}

// fingerprints computes parseFingerprint for each result before anything
// (the fold) drops entities, so the seed and every sweep compare like with like.
func fingerprints(results []*semsourceast.ParseResult) map[*semsourceast.ParseResult]string {
	fps := make(map[*semsourceast.ParseResult]string, len(results))
	for _, r := range results {
		fps[r] = parseFingerprint(r)
	}
	return fps
}

// fileAdmitter is implemented by parsers that can ask whether the source
// publishes the symbols of a file their lookups would target.
type fileAdmitter interface {
	SetFileAdmission(admit func(rel string, symbols int) bool)
}

// fileAdmission is the rule handed to a parser: this path publishes the
// symbols of the root-relative file rel, which declares symbols of them, unless
// the per-file cap (enforceSymbolCap) or the asset guard (minifiedFileResult)
// would publish its file entity only.
func (c *Component) fileAdmission(pw *pathWatcher) func(rel string, symbols int) bool {
	return func(rel string, symbols int) bool {
		if limit := c.config.MaxSymbolsPerFile; limit > 0 && symbols > limit {
			return false
		}
		_, _, minified := detectMinified(pw, filepath.Join(pw.root, rel))
		return !minified
	}
}

// pendingReconcile is recorded for a file this process owes a reconcile: part of
// a publication reached the queue before a refusal, a changed publication was
// refused, or a body fault deferred a requested reconcile. It equals no
// fingerprint, so the next sweep republishes the file and, the file being
// known, reconciles it, even when its bytes and targets have not changed since.
const pendingReconcile = "\x00pending-reconcile"

// publishAndRecord publishes one file's parse result and records the
// fingerprint it was published under as one step per path, so seed, watch and
// sweep, even overlapping, leave the recorded fingerprint naming what was
// enqueued last. An owed reconcile (see pendingReconcile) is recorded instead
// of the fingerprint; a first publication refused before anything reached the
// queue is forgotten, so the next sweep publishes it again as a first pass.
func (c *Component) publishAndRecord(ctx context.Context, pw *pathWatcher, result *semsourceast.ParseResult, fp string, reconcile bool) error {
	mu, _ := c.publishLocks.LoadOrStore(fileHashKey(pw, result.Path), &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()

	published, deferred, err := c.publishParseResult(ctx, result, pw, reconcile)
	switch {
	case err != nil && !reconcile && published == 0:
		c.deleteFileHash(pw, result.Path)
	case err != nil || deferred:
		c.setFileHash(pw, result.Path, pendingReconcile)
	case fp != "":
		c.setFileHash(pw, result.Path, fp)
	}
	return err
}

// deleteFileHash forgets a file's recorded fingerprint.
func (c *Component) deleteFileHash(pw *pathWatcher, path string) {
	c.fileHashesMu.Lock()
	delete(c.fileHashes, fileHashKey(pw, path))
	c.fileHashesMu.Unlock()
}

// admitLookups hands parser this path's walk and publication rules, when its
// resolution reads declarations in other files.
func (c *Component) admitLookups(pw *pathWatcher, parser semsourceast.FileParser) {
	if a, ok := parser.(dirAdmitter); ok {
		a.SetDirAdmission(pw.admitsDir)
	}
	if a, ok := parser.(fileAdmitter); ok {
		a.SetFileAdmission(c.fileAdmission(pw))
	}
}

// withholdFoldedTargets computes, in the collision fold's own order
// (dropDuplicateIDs: the first file with a file ID keeps it and a later one
// publishes nothing), which IDs the results mint but the fold will not
// publish, removes them as call targets, and keeps them for watch events. It
// runs before fingerprints, so a release of a folded file changes its callers'
// fingerprints and the next sweep republishes them with the restored target.
func (pw *pathWatcher) withholdFoldedTargets(results []*semsourceast.ParseResult) {
	published := make(map[string]bool)
	minted := make(map[string]bool)
	for _, r := range results {
		if r == nil {
			continue
		}
		folded := r.FileEntity != nil && published[r.FileEntity.ID]
		for _, e := range r.Entities {
			if e == nil {
				continue
			}
			minted[e.ID] = true
			if !folded {
				published[e.ID] = true
			}
		}
	}
	withheld := make(map[string]bool)
	for id := range minted {
		if !published[id] {
			withheld[id] = true
		}
	}
	pw.foldMu.Lock()
	pw.foldedIDs = withheld
	pw.foldMu.Unlock()
	for _, r := range results {
		pw.dropFoldedTargets(r)
	}
}

// dropFoldedTargets removes from r's call, implements and uses targets every ID
// the last seed or sweep's fold withheld, and puts back the parser's
// pre-upgrade value for every upgraded type reference whose definition is
// withheld, so those entries are exactly what base published
// (go-interface-implementers D5, D6). Other reference entries are untouched,
// as before.
func (pw *pathWatcher) dropFoldedTargets(r *semsourceast.ParseResult) {
	pw.foldMu.Lock()
	withheld := pw.foldedIDs
	pw.foldMu.Unlock()
	if r == nil || len(withheld) == 0 {
		return
	}
	for _, e := range r.Entities {
		if e == nil {
			continue
		}
		e.Calls = withoutWithheld(e.Calls, withheld)
		e.Implements = withoutWithheld(e.Implements, withheld)
		e.Uses = withoutWithheld(e.Uses, withheld)
		e.RestoreWithheld(withheld)
	}
}

// withoutWithheld filters targets in place, dropping every withheld ID.
func withoutWithheld(targets []string, withheld map[string]bool) []string {
	if len(targets) == 0 {
		return targets
	}
	kept := targets[:0]
	for _, target := range targets {
		if !withheld[target] {
			kept = append(kept, target)
		}
	}
	return kept
}
