package astsource

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"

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
