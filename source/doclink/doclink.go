// Package doclink is the D3 matcher of doc-code-links: it reads a recorded doc
// mention and judges which code entities it names. The lifecycle pass links a
// mention through it (processor/supersession), and doc_context reports, through
// the same judgement, which mentions did not link (processor/code-context), so
// the writer and the reader apply one rule to what they have read.
//
// The matcher reads no graph itself: each caller supplies the entities it has
// read as a Graph and decides when its reads are complete.
package doclink

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// IdentifierPrefix starts a recorded identifier mention; the doc source writes
// the same spelling (handler/doc).
const IdentifierPrefix = "id//"

// IsLinkPredicate reports whether a statement with predicate p decides a
// doc-to-code link: what Match and scopesOf read from a code entity and its
// enclosing entities (type, path, title, language, receiver, parent, package),
// and a passage's recorded mentions. A frozen source waits for these to be
// visible in the graph before it asks for the links-only pass
// (one-shot-relationship-links D4). A new read in Match belongs here too.
func IsLinkPredicate(p string) bool {
	switch p {
	case ast.CodeType, ast.CodePath, ast.DcTitle, ast.CodeLanguage, ast.CodeReceiver, ast.CodeBelongsTo,
		ast.CodePackage, source.DocMention:
		return true
	}
	return false
}

// goLanguage is code.artifact.language for Go code.
const goLanguage = "golang"

var identPart = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_]*$`)

// Ref is what a mention can name: a symbol by its Name and the qualifiers
// written before it, right to left, or a file or folder by Path. Recv is set
// for `(*T).M`, whose qualifier must be a Go receiver.
type Ref struct {
	Name  string
	Quals []string
	Recv  bool
	Path  string
}

// Empty reports that the mention names nothing.
func (r Ref) Empty() bool { return r.Name == "" && r.Path == "" }

// LookupKeys are the names byName is asked for to confirm r: the identifier,
// or the basename of the path (D3 as amended on PR #631).
func (r Ref) LookupKeys() []string {
	switch {
	case r.Name != "":
		return []string{r.Name}
	case r.Path != "":
		return []string{path.Base(r.Path)}
	}
	return nil
}

// ParseMention reads one recorded mention (D2, D3 as amended on PR #631). A
// mention spelled IdentifierPrefix and an identifier form names a symbol:
// `Name`, `Name()`, `a.b.Name`, `T.M` or `(*T).M`. Any other mention of no
// identifier form (./Start, pkg/x.go, a file named `Start`) is an explicit
// path. A bare identifier form was recorded before that spelling, from a code
// span or a link alike: its origin is unknown, so it names nothing until the
// passage is republished.
func ParseMention(m string) Ref {
	if inner, ok := strings.CutPrefix(m, IdentifierPrefix); ok {
		ref, _ := parseIdentifier(inner)
		return ref
	}
	if IsIdentifier(m) {
		return Ref{}
	}
	return parsePath(m)
}

// IsIdentifier reports whether m is an identifier form.
func IsIdentifier(m string) bool {
	_, ok := parseIdentifier(m)
	return ok
}

// parseIdentifier reads an identifier form, or reports that m is none.
func parseIdentifier(m string) (Ref, bool) {
	ident, _ := strings.CutSuffix(m, "()")
	if rest, ok := strings.CutPrefix(ident, "(*"); ok {
		if typ, name, ok := strings.Cut(rest, ")."); ok && identPart.MatchString(typ) && identPart.MatchString(name) {
			return Ref{Name: name, Quals: []string{typ}, Recv: true}, true
		}
	}
	parts := strings.Split(ident, ".")
	if strings.Contains(m, "/") || slices.ContainsFunc(parts, func(p string) bool { return !identPart.MatchString(p) }) {
		return Ref{}, false
	}
	quals := slices.Clone(parts[:len(parts)-1])
	slices.Reverse(quals)
	return Ref{Name: parts[len(parts)-1], Quals: quals}, true
}

// parsePath reads a mention naming a file or folder under the root.
func parsePath(m string) Ref {
	p := path.Clean(strings.TrimSuffix(m, "/"))
	if p == "." || p == ".." || strings.HasPrefix(p, "../") || strings.HasPrefix(p, "/") {
		return Ref{}
	}
	return Ref{Path: p}
}

// Verdict is how one candidate stands against a mention.
type Verdict int

const (
	// NoMatch is a candidate that is not what the mention names.
	NoMatch Verdict = iota
	// IsMatch is a live candidate that fits the name or path and every
	// written qualifier.
	IsMatch
	// MayMatch is a candidate whose written qualifier could not be checked,
	// because the entity naming it is not known. It counts against uniqueness
	// and never links.
	MayMatch
)

// Graph is the code a caller has read.
type Graph interface {
	// Entity returns an entity's triples, or false when the caller does not
	// know it or knows it is gone.
	Entity(id string) ([]message.Triple, bool)
	// Stale reports whether the entity carries a stale marker, as the caller
	// knows it.
	Stale(id string, triples []message.Triple) bool
}

// Match judges one candidate (D3). A file or folder matches a path equal to
// its own. Any other code entity matches a name equal to its title when every
// written qualifier, right to left, equals the candidate's next scope (see
// scopes); `(*T).M`, Go syntax, needs a Go method whose first scope is its
// receiver.
func Match(g Graph, id string, ref Ref) Verdict {
	triples, ok := g.Entity(id)
	if !ok || g.Stale(id, triples) {
		return NoMatch
	}
	switch ast.CodeEntityType(first(triples, ast.CodeType)) {
	case "", ast.TypeRepo:
		return NoMatch
	case ast.TypeFile, ast.TypeFolder:
		return boolVerdict(ref.Path != "" && first(triples, ast.CodePath) == ref.Path)
	}
	if ref.Name == "" || first(triples, ast.DcTitle) != ref.Name ||
		(ref.Recv && first(triples, ast.CodeLanguage) != goLanguage) {
		return NoMatch
	}
	scopes, unknownAt, viaReceiver, _ := scopesOf(g, id, triples)
	for i, q := range ref.Quals {
		if i == unknownAt {
			return MayMatch
		}
		if i >= len(scopes) || scopes[i] != q || (i == 0 && ref.Recv && !viaReceiver) {
			return NoMatch
		}
	}
	return IsMatch
}

// ScopeEntities are the entities a candidate's qualifiers are judged on: the
// candidate's file, receiver and enclosing types, as far as g knows them.
func ScopeEntities(g Graph, id string) []string {
	triples, ok := g.Entity(id)
	if !ok {
		return nil
	}
	_, _, _, walked := scopesOf(g, id, triples)
	return walked
}

// scopesOf returns a symbol's scope names, innermost first: its enclosing
// types (a Go method's receiver, otherwise a type it belongs to), then its
// package, one scope per dotted segment, read from the symbol or else from the
// file it belongs to, then the directories of its path from the innermost out,
// less those the package already named. unknownAt is the index at which an
// enclosing entity was not known, or -1; viaReceiver reports that the first
// scope is a receiver; walked are the entities the scopes were read from.
func scopesOf(g Graph, id string, triples []message.Triple) (scopes []string, unknownAt int, viaReceiver bool, walked []string) {
	seen := map[string]bool{id: true}
	var file []message.Triple
	for cur, isSelf := triples, true; ; isSelf = false {
		parent := first(cur, ast.CodeReceiver)
		fromReceiver := parent != "" && isSelf
		if parent == "" {
			parent = first(cur, ast.CodeBelongsTo)
		}
		if parent == "" || seen[parent] {
			break
		}
		seen[parent] = true
		walked = append(walked, parent)
		p, ok := g.Entity(parent)
		if !ok {
			return scopes, len(scopes), viaReceiver, walked
		}
		kind := ast.CodeEntityType(first(p, ast.CodeType))
		if kind == ast.TypeFile {
			file = p
		}
		if kind == "" || kind == ast.TypeFile || kind == ast.TypeFolder ||
			kind == ast.TypeRepo || kind == ast.TypePackage {
			break
		}
		if len(scopes) == 0 {
			viaReceiver = fromReceiver
		}
		scopes = append(scopes, first(p, ast.DcTitle))
		cur = p
	}
	pkgName := first(triples, ast.CodePackage)
	if pkgName == "" && file != nil {
		pkgName = first(file, ast.CodePackage)
	}
	var pkg []string
	if pkgName != "" {
		pkg = strings.Split(pkgName, ".")
		slices.Reverse(pkg)
		scopes = append(scopes, pkg...)
	}
	filePath := first(triples, ast.CodePath)
	dirs := strings.Split(path.Dir(filePath), "/")
	slices.Reverse(dirs)
	// A Python module path names the file itself first (pkg.sub.mod for
	// pkg/sub/mod.py); the directories line up with the segments after it.
	off := 0
	if stem := strings.TrimSuffix(path.Base(filePath), path.Ext(filePath)); len(pkg) > 1 && pkg[0] == stem && len(dirs) > 0 && dirs[0] == pkg[1] {
		off = 1
	}
	skip := 0 // the package's own directories were matched as the package
	for skip < len(dirs) && skip+off < len(pkg) && dirs[skip] == pkg[skip+off] {
		skip++
	}
	for _, d := range dirs[skip:] {
		if d != "." && d != "" {
			scopes = append(scopes, d)
		}
	}
	return scopes, -1, viaReceiver, walked
}

// Resolve returns the one candidate ref links to (D3): the only match in the
// passage's own entity-ID system, or, with no candidate there, the only match
// in the authority. A MayMatch counts as a candidate but never links. local is
// how many candidates the passage's system holds: two or more decide the
// mention as ambiguous whatever else a lookup finds. A long scan stops on
// cancellation.
func Resolve(ctx context.Context, g Graph, candidates []string, ref Ref, system string) (target string, local int, err error) {
	var localMatch, allMatch []string
	localMay, allMay := 0, 0
	for i, id := range candidates {
		if i&1023 == 0 {
			if err := ctx.Err(); err != nil {
				return "", 0, err
			}
		}
		v := Match(g, id, ref)
		if v == NoMatch {
			continue
		}
		own := System(id) == system
		if v == MayMatch {
			allMay++
			if own {
				localMay++
			}
			continue
		}
		allMatch = append(allMatch, id)
		if own {
			localMatch = append(localMatch, id)
		}
	}
	local = len(localMatch) + localMay
	switch {
	case local > 0 && len(localMatch) == 1 && localMay == 0:
		return localMatch[0], local, nil
	case local == 0 && len(allMatch) == 1 && allMay == 0:
		return allMatch[0], local, nil
	}
	return "", local, nil
}

// System is the system segment of a 6-part entity ID, or "".
func System(id string) string {
	parts := strings.SplitN(id, ".", 6)
	if len(parts) < 6 {
		return ""
	}
	return parts[2]
}

func boolVerdict(b bool) Verdict {
	if b {
		return IsMatch
	}
	return NoMatch
}

// first returns the first string object of predicate, or "".
func first(triples []message.Triple, predicate string) string {
	for i := range triples {
		if triples[i].Predicate == predicate {
			s, _ := triples[i].Object.(string)
			return s
		}
	}
	return ""
}
