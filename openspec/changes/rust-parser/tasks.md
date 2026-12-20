# Rust parser with call edges — tasks

## 0. Approval

- [x] 0.1 The owner approved `proposal.md`, `design.md` and the spec deltas (2026-12-19) at sha256:624f2bc1f155.
- [x] 0.2 The review of the code added D9; the owner approved it (2026-12-20) at sha256:1916d5f692e6.
- [ ] 0.3 Hold: OPEN-Q proposal awaits owner approval. D10 writes the owner's 2026-12-20 decision into the text, so the
  owner approves a new digest. A judge's ruling on PR #811 also comes before any code change.

## 1. Entities (D1, D6)

- [x] 1.1 Parser package, kinds, ontology classes and the language tables.
  - Premise: `handler/ast/languages.go:27`; `source/ontology/ontology.go:63`; `source/fusion/lens/code/code.go:59`.
  - Check: `TestCodeScopeCoversEveryRegisteredLanguage` and the `handler/ast` registry test fail with the parser
    registered and a table missing, and pass with all of them; a component config with `rust` validates.
- [x] 1.2 Fixtures for every construct in `rust-symbol-extraction`, with literal expected IDs; a Rust class in
  `source/ast/testdata/idcollisions`.
  - Premise: `source/ast/idcollision_guard_test.go:28`.
  - Check: two traits' `fmt`, two `From` impls, `#[cfg]` twins and split impl blocks give the stated IDs.
- [x] 1.3 The test marker.
  - Premise: `source/ast/entities.go:285`.
  - Check: an inline test module, a file behind `#[cfg(test)] mod`, and `tests/` are marked; their neighbours are not.
- [x] 1.4 Type arguments in an impl's ID (D9).
  - Premise: `source/ast/rust/syntax.go:548`.
  - Check: the two new scenarios fail before and pass after; `ripgrep`'s entity and link counts are posted again.

## 2. Calls (D2, D3, D4)

- [x] 2.1 Failing fixtures first: one per scenario in the `code-call-graph` delta, plus shadowing by a parameter, a
  `let`, a closure parameter, a match arm and a block `use`; a private function behind a glob; a missing module file.
  - Check: each positive fixture fails before 2.2; each expected target is the definition's own emitted ID.
- [x] 2.2 The crate model, the name lookup, `Cargo.toml`, macro arguments, and the impl block links.
  - Premise: `source/ast/c/calls.go:155` (cache check); `processor/ast-source/resolution.go:150` (admission).
  - Check: 2.1 passes; parse order does not change a result; an edited callee file is seen on the next parse;
    `scripts/ateam mutate` on the lookup leaves no unexplained survivor; a fuzz target feeds arbitrary bytes to the
    parser and asserts no panic and valid IDs.

- [ ] 2.3 Methods of generic types (D10): drop the two exemptions for generic types, and add #822 to the function note.
  - Premise: `source/ast/rust/resolve.go:350`; `processor/code-context/dependents.go:342`.
  - Check: Check each caller separately against its scenario’s expected result. Assert no edge for the ruling’s
    ambiguous cases, including defaulted type and const parameters, implicit Sized on a ?Sized type, and the alias,
    macro, Self and self variants. Assert exact target IDs for Plain, the unique generic method without a competing
    trait and all four Key spellings. Repost both corpus counts with zero dangling edges.

## 3. Build output (D7)

- [x] 3.1 One helper used by the walk, the lookup rule and the watcher.
  - Premise: `processor/ast-source/component.go:1191`; `resolution.go:27`; `source/ast/watcher.go:347`.
  - Check: a tagged `target` is skipped by all three; an untagged `target` module is indexed.

## 4. Answers (D5)

- [x] 4.1 A coverage row for each Rust kind.
  - Premise: `processor/code-context/dependents.go:343`.
  - Check: one test per row through `code_impact`, on a healthy and a failed read. No row says the list is whole.
- [x] 4.2 `README.md`'s coverage table, `docs/design/code-edges-by-language.md`, the AGENTS.md handler row, and
  `ROADMAP.md`'s language row.

## 5. Evidence and land

- [x] 5.1 Post on the PR, for `semembed` at `ac52a6276ad5` and (D8 A) the pinned `ripgrep`: resolved and unresolved
  calls by form, entities by kind, parse errors and parse time, with zero links to an ID nothing emitted. For
  `ripgrep`, 30 links drawn by a fixed seed and checked by hand.
- [x] 5.2 An integration test: a symbol deleted from a live `.rs` file is marked stale and leaves code answers.
  - Premise: the existing path in `processor/supersession` names no language.
- [x] 5.3 `task lint` (exit code), `task verify`, and `go test -race -tags=integration` on the touched packages.
- [ ] 5.4 Archive this change after the approving review record.

No task changes a gate file.
