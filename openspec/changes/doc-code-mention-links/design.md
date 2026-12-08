# Design

Drafted by claude (claude-opus-5-5, high) for #608 from files opened at `6de88dc`; revised to the judge's ruling
on PR #617 (comment 7526602548: A for D1, corrections to D1-D6); D3's path lookup amended to the judge's ruling on
PR #631 (comment 7531246617: A, `byName` on the basename).

## Context

- Passages: ID is path plus ordinal (`handler/doc/entities.go:152-154`); triples are type, path, mime, title,
  index, section, body reference and `code.structure.belongs` to the parent (`:206-232`). The body is only in the
  blob store, so mentions are extracted where `p.Body` is in hand (`:186-202`). No predicate links a doc to code
  (`source/ast/predicates.go:39-64`).
- Code symbols carry their bare name as `dc.terms.title`, plus path, package and `belongs` (`source/ast/entities.go:
  226-240`); scope lives only in the ID instance (`:170-182`). A Go method belongs to its file and names its type
  by `code.relationship.receiver` (`predicates.go:54`, `golang/parser.go:349`). Folders are entities
  (`source/ast/hierarchy.go:37-60`). Parsers resolve edges per file by rebuilding the target ID
  (`golang/parser.go:604-655`); a doc source has no code knowledge to do that.
- Systems: a doc source's is its project or root slug (`handler/doc/handler.go:98-105`), an AST source's the
  branch-scoped project or path slug (`internal/sourcespawn/components.go:83-94`); one checkout can have two.
- Writes: a source publish reconciles group `source`, every registered `source.`/`code.` predicate
  (`graph/contract.go:35-64`). The pass already reconciles `entity.lifecycle.stale` as its own group on entities it
  does not produce (`contract.go:79-84`). A reconcile can fence at a read revision (semengine
  `pkg/projection/mutation_types.go:44-53`), and the pass re-runs on revision conflicts (`lifecycle.go:132-152`).
- The pass lists every entity state of the authority and refuses a truncated listing (`processor/supersession/
  lifecycle.go:159-168`), but a listing can omit a key overwritten while it runs (semengine#821). `byName`
  (graph-index `query.go:641-700`) can confirm a candidate set: every file and folder is titled with its basename
  (`source/ast/entities.go:226-233`, `hierarchy.go:111-118`). `predicate` with a value reads every entity carrying
  the predicate under a 5 s deadline (`query.go:27,351-409`), so it is not used.
- Readers: fusion expands each lens's `EdgeSpec` both ways (`pkg/fusion/engine_lens.go:438-450`), fetching the far
  entity by ID across domains and formatting it with the seed lens. The docs lens walks only `belongs`
  (`source/fusion/lens/docs/docs.go:119-128`); the code lens locator reads code path and lines only
  (`lens/code/code.go:120-126`).

## Goals / Non-Goals

Goal: from a passage, the code it names; from a symbol, package or file, the passages naming it, under the existing
staleness markers. Non-goals are in the proposal.

## Decisions

### D1 The lifecycle pass is the sole writer of doc-to-code edges (ruled: A)

Doc-source owns the mention strings (`source.doc.mention`). The lifecycle pass reconciles each passage's outgoing
`doc.link.mentions` edges (entity reference) in one disjoint group `links`, which no source publish touches. It
fences each changed passage at the revision it resolved from and reuses the pass's revision-conflict re-run and
failure reporting: a linker failure is a pass failure, never a logged success. A link converges on the next
successful pass that observes both the passage and the code; no faster bound is promised. B (doc-source resolves at
ingest) was rejected: a frozen passage can precede the code, and a code-only change can make a unique mention
ambiguous, which B leaves wrong until the doc is ingested again. C (resolve only at read) can find passages by
mention value through `predicate`, but yields no governed passage-to-code edge. #587 differs: there the caller's
parser owns the call edge and has the types to resolve it. Adopter seam: the link predicate stays outside the
`source.`/`code.` prefixes, or a passage republish would erase it.

### D2 A mention is text written as code (ruled: yes)

The first 64 distinct eligible mentions in document order: Markdown and AsciiDoc inline code spans outside fenced
and listing blocks whose text is an identifier form (`Name`, `Name()`, `a.b.Name`, `T.M`, `(*T).M`) or a path, and
relative link targets. A relative link resolves from its document's directory against the indexed root, so
`../../pkg/x.go` from `docs/adr/` is `pkg/x.go`; a target leaving the root is dropped. Prose, code blocks and
plain-text documents give none. Rejected: prose words; code-block identifiers (unbounded false links).

### D3 Exactly one live match, same system first, every qualifier matched (ruled: yes, corrected)

A candidate has no stale marker and its name equals the mention's identifier. Qualifiers, right to left, must each
match: the receiver type (`code.relationship.receiver`, for `T.M` and `(*T).M`) or enclosing type, then the package
name, then the preceding directories of its path; any unmatched qualifier leaves the mention unlinked. A file path
matches the file entity with that path; a directory path the folder entity. Exactly one match in the passage's own
entity-ID system links; two there stay ambiguous; with none there, exactly one across the authority links. Before
writing a link, the pass confirms uniqueness with a complete, ready `byName` lookup with no result limit: for a
name, the identifier; for a path, the basename of the cleaned path, keeping the live file and folder entities in the
authority whose `code.artifact.path` equals the full path, to which the same-system rule applies. A refused, partial
or unreadable-row reply writes no change for that passage and fails the pass. Rejected: link every candidate; rank
by path proximity (neither makes a link a fact); `predicate` with the path value (reads every path-bearing entity).

### D4 Unlinked mentions are listed, with no stored reason (ruled: yes, corrected)

`doc_context` applies the D3 matcher to each complete mention and reports it linked only when its uniquely resolved
target has a visible edge from the passage in the full edge set, read before relation display caps. Otherwise it is
listed in `unlinked_mentions`. A mention whose lookup is incomplete is neither, and the reply says the list is
incomplete. Rejected: a stored per-mention reason or mapping; hiding unlinked mentions.

### D5 Links follow the existing markers, both ways (ruled: yes)

On a successful pass the linker uses the marker changes that pass actually applied: it clears every link of a stale
passage, removes links to any stale target, and reconsiders passages and targets whose markers cleared. At read
time a relationship is hidden in both directions as soon as either endpoint carries a marker. No new state.
Rejected: keep links to stale targets and flag them (a removed function would still read as documented).

### D6 Relations-only roles `mentions` and `mentioned_in` (ruled: yes)

The docs lens declares `doc.link.mentions` with outgoing role `mentions`; the code lens the same predicate with
incoming role `mentioned_in`; both relations facet only, so passages stay out of impact traversal and counts.
Because the seed lens formats the far entity, each lens reuses the other's existing locator for a foreign-domain
entity: a code seed shows a passage's path and section, a passage seed a symbol's code path and lines, a folder
seed its passages. No second traversal. Rejected: docs in `code_impact` (changes a graded contract; follow-up).

## Risks / Trade-offs

- Freshness is the pass's: a link is right after the next successful pass that sees its inputs, not before.
- A bare name such as `Start` stays unlinked when it is ambiguous; recall is traded for precision. A lookup per mention per pass
  costs index reads; the 64 cap bounds it.
- The cross-domain reply and the competing-candidate case need implementation evidence (tasks 3.3, 4.1).

## Migration Plan

New predicates and one contract group; no ID change, no reseed. Passages gain mention strings on their next
publish. Rollback is a revert: written edges stay (retention-first) but no lens walks them.

## Open Questions

- None open: D1-D6 carry the judge's rulings. Approval of this revision is pending.
