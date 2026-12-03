package astsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"sync"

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
		if gitboundary.IsBoundary(cur) {
			return false
		}
	}
	return true
}

// parseFingerprint is what a sweep compares to decide a file is unchanged: its
// content hash plus a digest of every entity's resolved call targets. A caller
// whose own bytes are unchanged but whose targets moved (a dependency's field
// type or method edited, or a method moved between files) reads as changed, so
// the sweep republishes and reconciles it and the old edge leaves the graph.
// "" when the parser reported no content hash.
//
// shortcut: only the periodic sweep reconciles such a caller; a watch-only
// source (no index_interval) keeps the old edge until the caller's own file
// changes. Upgrade when watch events can name dependent files.
func parseFingerprint(r *semsourceast.ParseResult) string {
	if r.Hash == "" {
		return ""
	}
	h := sha256.New()
	for _, e := range r.Entities {
		h.Write([]byte(e.ID))
		h.Write([]byte{0})
		for _, c := range e.Calls {
			h.Write([]byte(c))
			h.Write([]byte{0})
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

// pendingReconcile is recorded for a file whose changed publication failed to
// enqueue. It equals no fingerprint, so the next sweep republishes the file and,
// the file being known, reconciles it.
const pendingReconcile = "\x00pending-reconcile"

// publishAndRecord publishes one file's parse result and records the
// fingerprint it was published under as one step per path, so seed, watch and
// sweep, even overlapping, leave the recorded fingerprint naming what was
// enqueued last. A failed enqueue records a retry: a known change stays pending
// with reconcile, a first publication is forgotten so the next sweep publishes
// it again.
func (c *Component) publishAndRecord(ctx context.Context, pw *pathWatcher, result *semsourceast.ParseResult, fp string, reconcile bool) error {
	mu, _ := c.publishLocks.LoadOrStore(fileHashKey(pw, result.Path), &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()

	err := c.publishParseResult(ctx, result, pw, reconcile)
	switch {
	case err == nil && fp != "":
		c.setFileHash(pw, result.Path, fp)
	case err == nil:
	case reconcile:
		c.setFileHash(pw, result.Path, pendingReconcile)
	default:
		c.deleteFileHash(pw, result.Path)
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
