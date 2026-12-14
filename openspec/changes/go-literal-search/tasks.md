# Go string literals and struct tags are findable by exact match — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 `source/ast/golang` test: literals, raw strings, dedupe, 200-byte and 64-per-symbol bounds, method vs
  receiver, per-name `var`/`const`, struct tag keys with options cut and `json:"-"` skipped; expected values are
  hand-written literals.
- [ ] 1.2 Bucket function test: FNV-1a low byte against hand-computed values for three strings; predicates are
  `code.literal.b00`..`bff`.
- [ ] 1.3 `processor/code-context` test: a search for a held literal seeds its holder after name hits; a prefix or
  case variant does not; a removed or out-of-scope holder is dropped; a failed lookup fails the search; context
  and impact are unchanged (guard).
- [ ] 1.4 Guard: `graphTextSuffixes()` selects no literal predicate, and none is a label or alias.

## 2. Implementation

- [ ] 2.1 `source/ast/golang/literals.go` collects literals and tags; one call per entity kind in `parser.go`;
  `CodeEntity.Literals` and its triples in `entities.go`; predicates registered in `source/ast/vocabulary.go`.
- [ ] 2.2 `indexlookup` value lookup; a search-engine decorator in `processor/code-context`; `code_search` tool
  text says Go literals and tags are matched exactly.
- [ ] 2.3 File the SemEngine value-index issue (D6) and name it in the `// shortcut:`.
- [ ] 2.4 Inventory set: I04 and I06 literal steps, I03 `code_impact Enforce`; new set number.
- [ ] 2.5 Spec deltas applied; `openspec validate --all --strict`, `task lint`, `go test ./...`.

## 3. Measurement (mini, on the coordinator's message; needs the stack slot)

- [ ] 3.1 New inventory set on a fresh store: the targeted entries found, 0 wrong, no entry lost; ENTITY_STATES
  bytes and seed time against set 2003's stack; result JSON and SUMMARY on the PR.
- [ ] 3.2 rel band: no previously passing answer regresses.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
