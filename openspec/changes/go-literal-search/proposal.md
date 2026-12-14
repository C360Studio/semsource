# Go string literals and struct tags are findable by exact match

Approved-by:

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
  literals in that declaration, and on a struct type each field tag as `key:"name"` (options cut), as facts outside
  every text suffix, so word search, embeddings and clustering never read them.
- `code_search` also seeds every live Go symbol holding a literal or tag byte-equal to the trimmed query, after the
  name hits and in the same reply shape; other verbs and the docs lens are unchanged.
- The lookup runs on SemEngine's predicate index with a value filter, spread over 256 hash-bucket predicates so one
  query reads only its bucket's holders. A SemEngine issue asks for an indexed value lookup that would retire the
  buckets.
- `inventory-rel.json` gains the I04/I06 literal steps and I03's `code_impact Enforce` step (a new set number).
- No entity ID changes. Facts appear on each file's next publish; a reseed applies them everywhere.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The lookup uses hash-bucket predicates on the existing index (recommended), not one predicate scanned whole.**
  One predicate makes every query read every Go symbol with a literal (about 16,000 here and in semengine) inside
  graph-index's fixed 5 s budget; buckets read about 1/256 of them. The cost is 256 registered predicates that
  `predicateList` shows. The other options: wait for a SemEngine value index, or the name index, which would put
  literals into word-search names and shift ranking, which D5 rules out.
- **Only Go, in this change.** TypeScript, Java, Python and the other parsers are a Backlog follow-up named on the PR;
  `code_search`'s tool text says literals are searched in Go code only.
- **Exact and whole: the query must equal the literal byte for byte.** `graph.query.entity` finds; `graph.query` and
  `Graph.Query.Entity` do not. Substring search stays grep's.
- **Struct tags are stored per key as `json:"index_interval"`, options cut.** The query an agent copies from source
  finds the struct; the bare key `index_interval` finds only literals.
- **A symbol keeps at most 64 literals of at most 200 bytes each; the rest is dropped and counted in the log.**
  Bounds entity size; a huge table or embedded SQL is only partly searchable.
- **Measuring needs the stack slot.** The inventory rerun and the rel band run on the mini only on your message.

## Non-goals

- Other languages; substring, prefix or case-insensitive literal search; literals in docs or config entities; any
  change to ranking or `complete`; #708's wire-contract idea; struct fields as entities (#705); SemEngine changes.

## Consumers

SemTeams and SemDragon agents through `code_search` (MCP) and GraphQL find Go symbols by the literals and tags they
hold; no field, ID or existing answer changes otherwise. Entity states grow by the literal facts.
