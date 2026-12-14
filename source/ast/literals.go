package ast

import (
	"fmt"
	"hash/fnv"
	"unicode/utf8"
)

// LiteralPartitions is how many predicates literals are spread over by an FNV-1a
// hash of the value (go-literal-search D1, task 3.0): graph-index's value filter
// reads every holder of one predicate, and 256 is the fewest partitions whose
// busiest lookup (about 1,150 holders, 0.9 s) stays well inside its 5 s budget.
const LiteralPartitions = 256

// LiteralPredicate names the partition predicate holding value v. Values that
// collide share a predicate; the lookup's value filter keeps it exact.
func LiteralPredicate(v string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(v))
	return literalPartition(int(h.Sum32() % LiteralPartitions))
}

func literalPartition(p int) string { return fmt.Sprintf("%s%03d", CodeLiteralPrefix, p) }

// MaxLiteralBytes and MaxLiteralsPerSymbol bound what a symbol records
// (go-literal-search D2). A query longer than MaxLiteralBytes can equal no
// stored value, so search skips the lookup for it.
const (
	MaxLiteralBytes      = 200
	MaxLiteralsPerSymbol = 64
)

// BoundLiterals deduplicates values, keeps valid UTF-8 values of 1 to
// MaxLiteralBytes bytes and returns at most MaxLiteralsPerSymbol of them, all in
// source order, with the number of distinct values it left out for their size,
// encoding or the cap. Invalid UTF-8 (binary bytes such as "\x81") would reach
// the graph as replacement characters through JSON and match unequal text.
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
		if len(v) == 0 || len(v) > MaxLiteralBytes || !utf8.ValidString(v) || len(kept) == MaxLiteralsPerSymbol {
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
