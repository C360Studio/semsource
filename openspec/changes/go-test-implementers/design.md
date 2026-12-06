# Design

## Binding scope

Owner decision 2026-12-06, recorded on #588 and in milestone J: the missing dependents are fixed, not only noted.
#575's `dependents.note` (`51f250b`) must stop claiming test-file implementers are omitted once they are listed.
#577 (`036823a`) supplies the internal test-file view this change reuses; the #533 candidate-package ruling stands.

## Context

- `implementsOf` (`source/ast/golang/implements.go:107`) needs the type's unique unconstrained declaration in
  `packageScan` (`:120`) and at least one directly declared method; `satisfies` (`:175`) reads the type's methods
  through `pkgTypesEntry.uniqueMethod` and compares `signatureKey`s. `candidateDirs` (`:153`) is the own directory
  plus the in-repo directories the package's production imports reach.
- `scanPackage` (`imports.go:116`) skips `_test.go`, so a test type has no declaration and `implementsOf` returns nil.
- #577's `scanTests` (`locals.go:278`) parses the directory's `_test.go` files whose package clause is the
  directory's package (internal tests), behind a name+size+mtime signature, recording package functions and struct
  fields with ambiguity (a second or build-constrained declaration, `_test` suffix dropped before the GOOS/GOARCH
  check). `internalTest` (`locals.go:255`) says whether the file being parsed is one of them.
- `typeKey`'s identifier case (`implements.go:263`) resolves own-package names against the production scan only.
- `parseFingerprint` (`processor/ast-source/resolution.go:57`) already digests `Implements`, so the periodic sweep
  reconciles a test type's edges when a sibling test file or the interface moves, as it does for production types.
- At semengine `4c91ebf8`, `graph.Graphable` is `EntityID() string; Triples() []message.Triple`. Unconstrained
  internal test implementers: `graphingest` `mergeTestGraphable`, `testGraphablePayload`,
  `mockGraphableWithEmptyID`, `fenceTestPayload`, `testStorablePayload`; `objectstore` `testGraphable`, `content`.
  Both packages' production files import `graph`. `message.TestStoredEntity` is in `message` (no `graph` import);
  five more candidates sit in `//go:build integration` files (`internal/smoke`, `storage/objectstore`).

## Goals / Non-Goals

Goal: internal test types get the `implements` edges the production rule would give them; production unchanged;
no wrong edge. Non-goals: see the proposal.

## Decisions

### D1 Which test types qualify

A type declared in the file being parsed, when that file is a same-package internal test, qualifies when the
directory's internal test files declare it exactly once, in an unconstrained file, and the production scan does not
declare the name. The existing guards apply: non-generic, non-alias, non-interface. Its methods are those declared
directly on it in internal test files, each exactly once and unconstrained (D3's rule from
go-interface-implementers, read from the test tables). A method on a production type declared in a test file never
counts, and a production type's `implementsOf` never reads the test tables.

- A (recommended): as above.
- B: also accept types in external `p_test` packages. Rejected: a second package's scan and identity rules for
  little gain, and #577 excluded them for the same reason.

### D2 Candidate interfaces

- A (recommended): unchanged — production interfaces of the type's own package and of the in-repo packages its
  production files import (`candidateDirs`). A test type is matched exactly as a production type would be.
- B: also the declaring test file's own imports. Lists the rare test double for an interface only tests import,
  but makes the candidate rule differ by file kind.

Interfaces declared in test files are never targets under either option.

### D3 Signatures

Method signatures key through the existing `typeKey`, bound against the declaring test file's imports. A signature
naming a test-declared type is unsupported (the identifier case reads the production scan) and gives no edge.

### D4 The note

`goInterfaceNote` becomes: "This index can omit implementers declared in external test packages or
build-constrained files, implementers outside the interface's own package and its importing packages, other
interfaces with the same or a larger method set, and references inside function bodies." Seeds, `complete` and
placement are unchanged.

### D5 Implementation shape

`testDeclEntry` gains `decls` (type name -> `goTypeDecl`), `methods` (type -> method -> `goMethodDecl`) and their
ambiguity, harvested in `scanTests`' existing pass. `implementsOf` picks the declaration and method lookup by
`internalTest(filePath)`; `satisfies` takes the method lookup instead of a `pkgTypesEntry`. No new cache.

## Risks / Trade-offs

- A test type sharing a name with a production type does not compile; D1 still refuses it rather than trusting the
  parse order.
- Test types add edges to production interfaces, so `implemented_by` totals grow on reindex; entries carry
  `test: true` and sort after production ones (existing dependents ordering).
- Watch freshness for test types is the existing sweep shortcut (`resolution.go:52`), no worse than production.

## Migration Plan

None: the next index or sweep republishes test files whose `Implements` changed.

## Open Questions

- O1 (D2): production-reachable candidates only (A, recommended) or also the test file's imports (B)?
- O2 (acceptance): the issue says eight on `graph.Graphable`; seven are reachable under the #533 rule. Accept seven
  and leave `message.TestStoredEntity` to the note (A, recommended), or widen candidates for test types only (B)?
