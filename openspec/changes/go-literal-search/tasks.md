# Go string literals and struct tags are findable by exact match — tasks

## 0. Approval


## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 `source/ast/golang` test: literals, raw strings, dedupe after normalization, 200-byte and 64-per-symbol
  bounds applied once in source order, method vs receiver, `var a, b = "x", "y"` per name, struct tag keys with
  options cut, `json:"-"` and the raw composite tag absent; expected values are hand-written literals.
- [x] 1.2 `processor/code-context` test: a search for a held literal seeds its holder after name hits; `x` seeds `a`
  alone; a prefix, case variant, raw tag or ignored tag does not; a removed or out-of-scope holder is dropped; an
  empty or 201-byte query sends no lookup; a failed lookup fails the search; context and impact unchanged (guard).
- [x] 1.3 Guard: `graphTextSuffixes()` selects no literal predicate, and none is a label or alias.

## 2. Implementation (single predicate; partitions only if task 3.0 requires them)

- [x] 2.1 `source/ast/golang/literals.go` collects literals and tags; one call per entity kind in `parser.go`;
  `CodeEntity.Literals` and its triples in `entities.go`; `code.literal.value` registered in `source/ast/vocabulary.go`
  (replaced by 256 partitions in 3.0).
- [x] 2.2 `indexlookup` value lookup; a search-engine decorator in `processor/code-context`; `code_search` tool
  text says Go literals and tags are matched exactly.
- [x] 2.3 File the SemEngine value-index issue (D6) and name it in the `// shortcut:`.
- [x] 2.4 Inventory set: I04 and I06 literal steps, I03 `code_impact Enforce`; new set number.
- [x] 2.5 Spec deltas applied; `openspec validate --all --strict`, `task lint`, `go test ./...`.

## 3. Measurement (mini, on the coordinator's message; needs the stack slot)

- [x] 3.0 On the rel corpus with this branch: holder count of `code.literal.value` and graph-index lookup time for
  `graph.query.entity`, `source_inventory`, `json:"namespace"`, `"acme"` (common value) and an ordinary name miss,
  five runs each. If the slowest is not well inside 5 s, time hash partitions in a scratch build for the same queries
  in the busiest partition, adopt the fewest that fit (recorded on the PR before committing the vocabulary), and add
  a collision-exactness test. Done: the single predicate timed out; 256 partitions (`code.literal.p000`-`p255`)
  adopted, busiest 0.92 s (`scripts/scorecard/results/SUMMARY-706-literal-lookup.md`).
- [x] 3.1 New inventory set on a fresh store: the targeted entries found, 0 wrong, no entry lost; added
  `code_search` latency and any timeouts; ENTITY_STATES bytes and seed time against set 2003's stack; result JSON
  and SUMMARY on the PR.
- [x] 3.2 rel band: no previously passing answer regresses. Done: set 2004 39/52, 0 wrong, none lost; band 4/7 as #713.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
