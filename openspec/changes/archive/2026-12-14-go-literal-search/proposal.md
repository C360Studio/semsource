# Go string literals and struct tags are findable by exact match

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:084f57f64681

Track: design (adds a Requirement to `fusion-gateway` and one to `code-reference-resolution`; adds Go predicates and
a search seed route). The direction is #709 D5 A, approved by the owner at `sha256:cf544c819b09` (PR #710, archived
`relationship-model-design-read/design.md`): "make a symbol's string literals and struct tags findable by exact
match … kept out of ranking text". `design.md` settles how.

## Why

#706: `code_search graph.query.entity` returns `{nodes: []}` though the literal sits in semengine's verb table and two
semteams constants. Search text is a symbol's name, signature and doc comment (`cmd/semsource/run.go:810-818`), and a
whitespace-free query resolves only by symbol name (`source/fusion/lens/code/code.go:42-51`). Wire subjects, routes
and JSON keys are strings, so every cross-repository contract question starts where search sees nothing. On the
#709 ladder this step is I04 E1 E12 and I06 U2 U5 U6 (with I03 C4-C6 from one more inventory step): 35 → 43 of 52.

## What Changes

- The Go parser records, on each declaration it mints (function, method, type, `var`, `const`), the distinct string
  literals in that declaration, field tags excluded; a struct type also records each field tag key as `key:"name"`
  (options cut, `-` skipped). Values sit under one non-label predicate outside every text suffix, so word search,
  embeddings and clustering never read them.
- `code_search` also seeds every live Go symbol holding a literal or tag byte-equal to the trimmed query, after the
  name hits and in the same reply shape; a query no stored value can equal (empty, or over 200 bytes) skips the
  lookup. Other verbs and the docs lens are unchanged.
- The lookup is SemEngine's existing predicate value filter. Before the vocabulary is committed, a measurement on the
  mini times it for one predicate and, only if that misses the 5 s deadline, for hash partitions; the simplest
  layout that fits ships, and the PR reports added search latency and timeouts. A SemEngine issue asks for an indexed
  value lookup.
- `inventory-rel.json` gains the I04/I06 literal steps and I03's `code_impact Enforce` step (a new set number). No
  entity ID changes; facts appear on each file's next publish, everywhere after a reseed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **One literal predicate unless measurement says otherwise (recommended).** A scratch count finds 14,628 holders in
  this repository and semengine, read one by one in graph-index's fixed 5 s budget; partitions follow only if that
  misses, and a common value (`"acme"`, 828 holders) keeps the busiest near 900 reads. Rejected: waiting for SemEngine,
  and the name index, which puts literals into word-search names (D5 rules that out).
- **Only Go, in this change;** other parsers are a Backlog follow-up, and the tool text says so.
- **Exact and whole:** `graph.query.entity` finds; `graph.query` and `Graph.Query.Entity` do not (grep's job).
- **Struct tags are stored per key as `json:"index_interval"`, options cut, on the struct.** The query an agent
  copies from source finds the struct; the whole raw tag, an ignored `json:"-"` and the bare key do not. Tags stay on
  the struct after #705's field entities land.
- **A symbol keeps at most 64 values of 1-200 bytes, deduplicated after tag normalization, in source order.** The
  rest is dropped and logged. In `var a, b = "x", "y"` each name keeps only its own initializer's literals.
- **A failed or timed-out literal lookup fails the search,** never the name hits alone as if whole.
- **Measuring needs the stack slot.** Lookup timing, the inventory rerun and the rel band run on the mini only on
  your message.

## Non-goals

Other languages; substring, prefix or case-folded matching; docs or config literals; ranking or `complete`; #708; #705.

## Consumers

SemTeams and SemDragon agents through `code_search` (MCP) and GraphQL find Go symbols by the literals and tags they
hold. Entity states grow by the literal facts; every `code_search` pays the measured lookup time.
