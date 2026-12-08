# Design

Drafted by claude (claude-opus-5-5, high) for #608, from files opened at `6de88dc`.

## Context

- Passages: ID is path plus ordinal (`handler/doc/entities.go:152-154`); triples are type, path, mime, title,
  index, section, body reference and `code.structure.belongs` to the parent (`:206-232`). The body is only in the
  blob store, so a mention extractor must run where `p.Body` is in hand (`:186-202`). No predicate links a doc to
  code: the relational predicates are code-only (`source/ast/predicates.go:39-64`).
- Code symbols carry their bare name as `dc.terms.title`, plus path, package, language, test and `belongs`
  (`source/ast/entities.go:226-240`); scope lives only in the ID instance (`:170-182`). Parsers resolve edges per
  file by rebuilding the target ID, never by a graph lookup (`source/ast/golang/parser.go:604-655`); a doc source
  has no code knowledge to do the same. Main has no cross-repository resolution (#576/#581 are on PR #587).
- Systems: a doc source's system is its project or root slug (`handler/doc/handler.go:98-105`), an AST source's the
  branch-scoped project or path slug (`internal/sourcespawn/components.go:83-94`); equal slugs are not guaranteed.
- Writes: a source publish merges per predicate, then reconciles group `source`, which covers every registered
  `source.`/`code.` predicate (`graph/contract.go:35-64`, `internal/entitypub/reconcile.go:96-99`). The staleness
  pass writes `entity.lifecycle.stale` on entities it does not produce, as its own reconcile group
  (`graph/contract.go:79-84`, `source/vocabulary/lifecycle.go:18`).
- The pass lists every entity state of the authority each run and refuses a truncated listing
  (`processor/supersession/lifecycle.go:159-168`, `prefixquery.go:50`); it marks `symbol_removed`, path reasons and
  `passage_removed` (`lifecycle.go:583-666`). Sources trigger it on writes (doc-source `component.go:603`,
  ast-source `component.go:1001`), with a 30-minute ast-source resync (`ast-source/component.go:56`).
- Readers: exact seeds and dependents drop `symbol_removed` only (`processor/code-context/exact_seed.go:84`,
  `dependents.go:296`). Fusion walks each lens's `EdgeSpec` both ways (semengine `pkg/fusion/lens.go:125-130`); the
  docs lens walks only `belongs` (`source/fusion/lens/docs/docs.go:119-128`), the code lens code edges
  (`lens/code/code.go:98-110`). The graph index answers `incoming` for any entity-reference edge.

## Goals / Non-Goals

Goal: from a passage, the code it names; from a symbol, package or file, the passages naming it, both under the
existing staleness rules. Non-goals are in the proposal.

## Decisions

### D1 The pass links; the passage owns only its mention strings (recommended)

The doc source adds `source.doc.mention` (string, multi-valued, deduplicated, at most 64 per passage) at ingest. The
lifecycle pass, after deciding markers, resolves every passage's mentions against the code entities of its own
listing and reconciles the passage's `doc.link.mentions` edges (entity reference, passage → code) in a new contract
group `links` that only the pass writes, writing only where the set differs. The prefix keeps it out of group
`source`, so a passage republish never erases a link. Every pass relinks every passage of the authority, whatever
triggered it. A linker failure is logged and counted after the markers are written and never fails the pass.
Cost: one contract group, one in-memory name table per pass. Forecloses: links are as fresh as the last pass.

- B: doc-source resolves at ingest through `graph.query.byName` and writes the edge in group `source`. Order
  dependent (doc before code never links until the doc is re-resolved), so every sweep must re-query every mention
  and fingerprint the results, as ast-source does for calls (`ast-source/resolution.go:44-79`); a frozen doc
  source never relinks.
- C: store only the strings and resolve at read. The forward direction works through `byName`; the reverse ("which
  docs name this symbol") needs a value index the graph lacks (`graph-index/query.go:36-47` has name, alias and
  predicate-membership verbs only); making mentions a label predicate would put passages into every `byName`
  answer. A semengine gap.

PR #587 rejected a post-ingest linker for calls because the caller can resolve itself; a passage cannot, and the
pass already owns one group on entities it does not produce. Adopter seam: the link predicate must stay outside
the `source.`/`code.` prefixes, or every passage republish would erase it; doing nothing leaves docs unlinked.

### D2 A mention is text written as code (recommended)

Markdown and AsciiDoc inline code spans outside fenced and listing blocks, whose text is an identifier form
(`Name`, `Name()`, `a.b.Name`, `T.M`, `(*T).M`), or a repository-relative path of a file or directory; and relative
link targets naming a file. Plain-text documents yield none. B: any prose word equal to a symbol name (links
"Start", "Config"). C: also identifiers in code blocks (locals and keywords, large fan-out). Both raise false links
without bound.

### D3 Exactly one live candidate, own repository first (recommended)

Candidates are code entities without a stale marker whose name equals the mention's last identifier byte for byte.
Each qualifier present must match: the segment before the name is the candidate's package or its `belongs`
parent's name. A path mention matches the file or package entity with that exact path. If exactly one candidate
shares the passage's system, link it; else if exactly one exists in the authority, link it; else no link. Versioned
copies of a project are separate candidates, so a cross-repository name present in two versions does not link.
B: link every candidate (fans out on common names, and readers cannot tell). C: rank by path proximity (a hidden
heuristic nobody can predict). Both foreclose "a link is a fact".

### D4 Unlinked mentions are listed, with no stored reason (recommended)

`doc_context` returns `unlinked_mentions`: the passage's mention strings whose last identifier names no linked
target, computed at read. B: store a reason per mention (not found, ambiguous): new stored state and a write per
mention change. C: hide them: the reader cannot tell "not read" from "not linked".

### D5 Links follow the existing staleness rules (recommended)

A passage marked stale gets an empty `links` group on the pass that marks it. A symbol marked by any reason stops
being a candidate on the pass that marks it, so its edges go in the same run. Readers also hide a link whose
passage or target carries a stale marker, which covers the time before that pass. A symbol that comes back is
relinked when its marker clears. B: keep links to stale targets and flag them: a removed function would still read
as governed by a doc.

### D6 Read surface (recommended)

One `EdgeSpec` for `doc.link.mentions` in the docs lens (outgoing role `mentions`, relations facet) and one in the
code lens (incoming role `mentioned_in`, relations facet). `code_impact`, its dependents count and #598's grader
are unchanged. B: also list mentioning docs in `code_impact` (useful to find docs to update, but changes a graded
contract; a follow-up). Premise to verify first: the engine walks an edge whose far end is outside the lens's
domains (`code.go:58`, `docs.go:84`); if it does not, the reader adds the walk itself or a semengine issue is filed.

## Risks / Trade-offs

- A link is only as fresh as the last pass; an edit seen half way is corrected by the next pass.
- Pass cost grows with passages times mentions; the 64-mention cap and in-memory matching bound it.
- Ambiguous common names (`Start`, `Config`) never link; qualified mentions do. Recall is traded for precision.

## Migration Plan

New predicates and one new contract group; no ID change, no reseed. Existing passages gain mention strings on
their next publish. Rollback is a revert: written edges stay (retention-first) but no lens walks them.

## Open Questions

- D1-D6 above, each with its recommended option. Approving accepts all six.
- Owner ruling needed on D1 only if the owner wants the #587 "no post-ingest linker" precedent to hold here too;
  then B is the fallback.
