package ast

// MaxLiteralBytes and MaxLiteralsPerSymbol bound what a symbol records
// (go-literal-search D2). A query longer than MaxLiteralBytes can equal no
// stored value, so search skips the lookup for it.
const (
	MaxLiteralBytes      = 200
	MaxLiteralsPerSymbol = 64
)

// BoundLiterals deduplicates values, keeps those of 1 to MaxLiteralBytes bytes
// and returns at most MaxLiteralsPerSymbol of them, all in source order, with
// the number of distinct values it left out for their size or the cap.
//
// shortcut: values past the bounds are only counted in a debug log (a huge
// table or embedded SQL is partly searchable); upgrade if a missed literal shows
// up in a scorecard or consumer report.
func BoundLiterals(values []string) (kept []string, dropped int) {
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		if seen[v] {
			continue
		}
		seen[v] = true
		if len(v) == 0 || len(v) > MaxLiteralBytes || len(kept) == MaxLiteralsPerSymbol {
			dropped++
			continue
		}
		kept = append(kept, v)
	}
	return kept, dropped
}

// SetLiterals bounds values onto the entity, recording what was left out.
func (e *CodeEntity) SetLiterals(values []string) {
	e.Literals, e.LiteralsDropped = BoundLiterals(values)
}

// LiteralsDropped sums the literal values a parse result's entities left out.
func (r *ParseResult) LiteralsDropped() int {
	n := 0
	for _, e := range r.Entities {
		n += e.LiteralsDropped
	}
	return n
}
