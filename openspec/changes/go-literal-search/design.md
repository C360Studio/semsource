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
- **Size.** A scratch count (go/parser, every declaration, tests included): this repository has 9,026 declarations,
  6,392 holding a string literal, 47,816 distinct (declaration, literal) pairs; semengine at the pin has 14,813,
  9,673 and 68,834.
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
- **A (recommended).** One predicate per hash bucket, `code.literal.b00` … `code.literal.bff` (FNV-1a of the
  literal's bytes, low 8 bits). Search asks `graph.index.query.predicate` with the query's bucket and `value`; the
  verb reads only that bucket's holders (about 16,000/256 ≈ 60-120 here, where a symbol with many literals sits in
  many buckets). Cost: 256 registered predicates, listed by `predicateList` and the vocabulary doc.
  `// shortcut:` marks it, naming the SemEngine issue (D6) as the upgrade.
- **B.** One predicate `code.literal.value`, the whole holder set read per query: ~16,000 KV reads against a 5 s
  budget, which fails or times out as the corpus grows.
- **C.** Register the literal predicate as a label: NAME_INDEX answers it in one lookup, but `entitytext` then puts
  every literal into the word index's name field, so a symbol with many literals outranks on unrelated words. D5
  says "kept out of ranking text"; this breaks it.
- **D.** File the SemEngine value index and wait. Leaves #706 open on another repository's schedule.

### D2 What a symbol records
- **A (recommended).** Every distinct `STRING` `BasicLit` inside the declaration's node, unquoted with
  `strconv.Unquote` (raw strings included), kept when 1-200 bytes; at most 64 per symbol, in source order, the rest
  counted in one debug log per file. A `var`/`const` with several names gives each name its own spec's literals. A
  struct type adds, per field tag key, `key:"name"` with options after the first comma cut (`json:"index_interval"`);
  `json:"-"` is skipped. A method literal belongs to the method, never to its receiver type.
- **B.** Whole tags verbatim (`json:"index_interval,omitempty" schema:"…"`). An agent cannot guess the bytes.
- **C.** Only the JSON key name (`index_interval`). Collides with ordinary literals and loses the tag's key.

### D3 Which verbs and modes see literal seeds
- **A (recommended).** `code_search` only, every resolve mode: a decorator on the search engine's client runs the
  bucket lookup on the trimmed query after the normal resolve and appends holders not already seeded, without a
  similarity score, inside the request's scope and repository, and drops `symbol_removed` holders (#458). The
  docs lens and the exact engine are untouched, so `code_context graph.query.entity` stays a miss.
- **B.** Also `code_context`/`code_impact`. A literal query there would silently turn into the closure of every
  holder; the exactness those verbs promise (fusion-gateway "Impact seeds resolve exactly") would break.

### D4 Keeping literals out of ranking text
- **A (recommended).** The predicates end in `.bXX`, matching none of the text suffixes (`.title`, `.content`,
  `.description`, `.summary`, `.text`, `.name`, `.body`, `.abstract`, `.subject`, `.signature`, `.comment`), and are
  not labels or aliases. A test asserts that `graphTextSuffixes()` selects none of them.

### D5 Failures
- **A (recommended).** A bucket lookup that fails or times out fails the search the way a failed resolve does
  today (a classified dependency error); it never answers the name hits alone as if complete.

### D6 Upstream
- **A (recommended).** File one SemEngine issue: an indexed exact-value lookup for registered predicates
  (mechanism `query.go:381-408`, the reproduction above, this workaround). Filing is the developer's, per AGENTS.md
  rule 2.

## Risks / Trade-offs

- Entity state grows: ~5 literal facts per symbol on average here; publish bytes and KV size grow with them. The
  inventory rerun records ENTITY_STATES bytes before and after.
- A literal used in 500 symbols (`"id"`) returns 500 seeds; search's normal limit caps the reply.
- Hash collisions only widen the read; the value filter keeps the answer exact.
- Facts appear on each file's next publish; until a reseed, untouched files have none, so a literal search can miss.

## Migration Plan

No ID change. Literal facts land on the next publish of each file; the measurement uses a fresh store.

## Open Questions

None beyond the decisions above; each names its recommended option.
