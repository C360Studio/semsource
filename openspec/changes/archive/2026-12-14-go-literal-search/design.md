# Design

Drafted by the developer run for #706 at `a5806ed` (`claude`, `claude-opus-5-5`, `medium`). #709 D5 A is approved
(`sha256:cf544c819b09`); this settles where the facts live, how search finds them, and what stays out of ranking.

## Context

- **Search text.** graph-lexical, graph-embedding and graph-clustering read an entity's text from the suffix list
  `entitytext.DefaultSuffixes()` plus `.signature` and `.comment` (`cmd/semsource/run.go:810-818`, wired at
  `:934`, `:949`, `:958`). SemEngine's `entitytext.Rule.Document` also puts every value of a vocabulary *label*
  predicate into the word index's name field, whatever its suffix (`semengine graph/entitytext/text.go:73-93`).
- **How `code_search` seeds.** The code lens sends a whitespace-free query to symbol mode and one with `/` or `\` to
  prefix mode (`source/fusion/lens/code/code.go:42-51`); symbol mode asks graph-index's NAME_INDEX, which keys only
  label predicates (`semengine processor/graph-index/index.go:124`, `:428-434`). `search` runs on `c.engine`; the
  exact-title filter wraps only `context`/`callers`/`callees`/`impact` (`processor/code-context/component.go:455-463`,
  `:276`). So `graph.query.entity` reaches no index that holds it.
- **What the substrate can look up by value.** `graph.index.query.predicate` with `value` lists the predicate's
  holders from PREDICATE_INDEX (a key filter) and then reads each holder's state in turn to compare values, under a
  fixed 5 s budget (`semengine processor/graph-index/query.go:24-29`, `:311-339`, `:381-408`). The ALIAS_INDEX answers
  one entity or refuses `alias_ambiguous` (`processor/graph-index/doc.go:20-24`); a literal has many holders.
  SemSource already asks the predicate verb through `indexlookup.Holders` (`graph/indexlookup/indexlookup.go:66`).
- **Size (scratch, no stack).** A go/parser count over this repository and semengine at the pin, tests included,
  applying D2's rules: 14,628 holders, 95,869 (holder, value) pairs, 52,798 distinct values. The most common value
  is `"acme"` (828 holders); `graph.query.entity` has 12, `source_inventory` 4, `json:"namespace"` 14. Busiest hash
  partition (FNV-1a) by count: 1 → 14,588 holders, 16 → 4,526, 64 → 2,205, 256 → 1,171, 1,024 → 887. A partition
  can never drop below its most common value's holders. Read time per holder is unmeasured: that needs a stack.
- **Where Go entities are minted.** `extractDeclaration` (`source/ast/golang/parser.go:282-342`) builds functions,
  methods (`extractFunction`, `:352`), types (`extractTypeSpec`, `:431`) and each `var`/`const` name
  (`extractValueSpec`, `:565`); `CodeEntity.Triples` emits facts (`source/ast/entities.go:286-290`). #705 (PR #722)
  is changing the same files; this change adds one field, one call per kind and a new file.
- **The targets.** I04 E1 (`QueryVerbs` row `"graph.query.entity"`), E12; I06 U2 (`"source_inventory"` in
  `buildWorkbenchCapabilities`), U5 `ManifestPayload` (`json:"namespace"`), U6 `ManifestSource`
  (`json:"index_interval..."`); I03 C4-C6 come from a `code_impact Enforce` inventory step, not from literals.

## Goals / Non-Goals

Goal: a Go symbol is a `code_search` hit for a literal or struct tag it holds, byte-exact, with no ranking change.
Non-goals: other languages, substring or fuzzy search, docs/config literals, #708, field entities (#705), SemEngine.

## Decisions

### D1 Where a literal is looked up
- **A (recommended).** SemEngine's existing predicate value filter on one non-label predicate,
  `code.literal.value`, outside every text suffix. Before the vocabulary is committed, task 3.0 measures on the mini,
  on the rel corpus: holder count and lookup time for the single predicate, with the target literals, a common value
  (`"acme"`) and an ordinary name miss as queries. If the slowest stays well inside the 5 s deadline, the single
  predicate ships. Otherwise a scratch build times hash partitions (`code.literal.pNN`) for the same queries in the
  busiest partition, and the fewest partitions that fit ship, with a test that two values colliding in one partition
  stay exact. The PR reports added search latency and timeouts. A query no stored value can equal (empty after
  trimming, or over 200 bytes) skips the lookup. `// shortcut:` names the SemEngine issue (D6) as the upgrade.
- **B.** Commit a fixed partition count now. The scratch count shows a common value floors the busiest partition
  near 900 holders at any count, so a number chosen without timing can still miss.
- **C.** Register the literal predicate as a label: NAME_INDEX answers in one lookup, but `entitytext` then puts
  every literal into the word index's name field, which D5 rules out ("kept out of ranking text").
- **D.** File the SemEngine value index and wait. Leaves #706 open on another repository's schedule.

### D2 What a symbol records
- **A (recommended).** Literal collection skips every field tag node (`ast.Field.Tag`, itself a `STRING` literal),
  then takes each remaining `STRING` `BasicLit` in the declaration, unquoted (raw strings included). A struct type
  also adds, per field tag key, `key:"name"` with options after the first comma cut; a name of `-` or empty adds
  nothing. Values are deduplicated after normalization and then bounded once, in source order: 1-200 bytes, at most 64
  per symbol, the rest counted in one debug log per file. In `var a, b = "x", "y"` (as many values as names) each
  name takes only its own initializer; with one multi-value initializer every name takes it. A method's literals
  belong to the method, never its receiver. Tags stay on the struct after #722 adds field entities.
- **B.** Whole tags verbatim (`json:"index_interval,omitempty" schema:"…"`). An agent cannot guess the bytes.
- **C.** Only the JSON key name (`index_interval`). Collides with ordinary literals and loses the tag's key.

### D3 Which verbs and modes see literal seeds
- **A (recommended).** `code_search` only, every resolve mode: a decorator on the search engine's client runs the
  literal lookup on the trimmed query after the normal resolve and appends holders not already seeded, without a
  similarity score, inside the request's scope and repository, and drops `symbol_removed` holders (#458). The
  docs lens and the exact engine are untouched, so `code_context graph.query.entity` stays a miss.
- **B.** Also `code_context`/`code_impact`. A literal query there would silently turn into the closure of every
  holder; the exactness those verbs promise (fusion-gateway "Impact seeds resolve exactly") would break.

### D4 Keeping literals out of ranking text
- **A (recommended).** The predicate ends in `.value` (partitions in `.pNN`), matching none of the text suffixes
  (`.title`, `.content`, `.description`, `.summary`, `.text`, `.name`, `.body`, `.abstract`, `.subject`,
  `.signature`, `.comment`), and is no label or alias. A test asserts that `graphTextSuffixes()` selects none.

### D5 Failures
- **A (recommended).** A literal lookup that fails or times out fails the search the way a failed resolve does
  today (a classified dependency error); it never answers the name hits alone as if complete.

### D6 Upstream
- **A (recommended).** File one SemEngine issue: an indexed exact-value lookup for registered predicates
  (mechanism `query.go:381-408`, the reproduction above, this workaround). Filing is the developer's, per AGENTS.md
  rule 2.

## Risks / Trade-offs

- Entity state grows: about 6.6 literal facts per holder on average here; publish bytes and KV size grow with them. The
  inventory rerun records ENTITY_STATES bytes before and after.
- A literal held by 828 symbols (`"acme"`) returns 828 seeds; search's normal limit caps the reply.
- Every `code_search` pays the lookup; task 3.0 measures it and the PR reports it. If partitioned, collisions only
  widen the read; the value filter keeps the answer exact.
- Facts appear on each file's next publish; until a reseed, untouched files have none, so a literal search can miss.

## Migration Plan

No ID change. Literal facts land on the next publish of each file; the measurement uses a fresh store.

## Open Questions

None beyond the decisions above; each names its recommended option.
