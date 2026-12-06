# Design

## Binding scope

Owner decision 2026-12-06, recorded on #588 and in milestone J: the missing dependents are fixed, not only noted.
#575's `dependents.note` (`51f250b`) must stop claiming test-file implementers are omitted once they are listed.
#577 (`036823a`) supplies the internal test-file view this change reuses; the #533 candidate-package ruling stands
for production types. Owner ruling on PR #589, 2026-12-06 (comment 7460771751), on O2 and O1 as it bears on it:
"All 8: widen for tests": all eight test implementers of `graph.Graphable`, including `message.TestStoredEntity`,
with the candidate search widened for test types only; production candidates and edges stay identical. Judge
ruling No at `sha256:9626ceef3bf6` (comment 7460834855) replaced D3, D5's discovery and task 2.2a, and aligned the
spec and acceptance oracle; its wording is used verbatim, as is D5's walk scope (No at `07d536028d51`, 7460893781).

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
counts, and a production type's `implementsOf` never reads the test tables. Competing declarations are counted
before any filtering, including two declarations in one file and a constrained competitor beside an unconstrained
one (in either file order). Types in external `p_test` packages are rejected, as #577 rejected them.

### D2 Candidate interfaces (owner's ruling)

Go implementation is structural, so candidate packages bound where the parser looks; an edge's correctness still
rests on `satisfies` and the declaration guards. For a production type, candidates are unchanged (`candidateDirs`).
For a qualifying test type in directory `D`, they are `candidateDirs` plus every reverse importer of `D`: an
admitted directory of `D`'s module whose production files import a path that `methodImportDir` maps to `D` (same
module, admitted), discovered per D5 under the walk's rules (no link, hidden, `vendor`, nested git root or nested
module directory, the owning source's `admitDir`). This is the narrowest rule reaching
`message.TestStoredEntity`: `message`'s test file cannot import `graph` (cycle), but `graph` imports `message`.

Interfaces declared in test files are never targets. Rejected: the test file's own imports (the owner's question
described this, but it cannot reach the eighth and widens further); all packages of the module.

### D3 Signatures

For a test implementer match, bind each signature in the file that declares it. On both sides a qualifier must
have exactly one binding under #577's `uniqueBinding` rule. Count explicit aliases and matching unaliased package
names together. Blank and dot imports do not bind a qualifier. For an unqualified name in a test method, consult the
same-package test declarations before accepting a production or predeclared type. A test-declared type, competing
declaration, or unsupported binding gives no edge. Production interface signatures use their production
declarations. Apply these checks only on the new test-implementer path.

(`resolveQualifier` stops at the first alias, `methods.go:96-117`; `typeKey` reads production then predeclared.)

### D4 The note

`goInterfaceNote` becomes: "This index can omit implementers declared in external test packages or
build-constrained files, implementers outside the interface's own package and its importing packages, other
interfaces with the same or a larger method set, and references inside function bodies." Seeds, `complete` and
placement are unchanged.

### D5 Implementation shape

`testDeclEntry` gains `decls` (type name -> `goTypeDecl`), `methods` (type -> method -> `goMethodDecl`) and their
ambiguity, harvested in `scanTests`' existing pass. `implementsOf` picks the declaration and method lookup by
`internalTest(filePath)`; `satisfies` takes the method lookup and a signature-key function instead of a
`pkgTypesEntry`, so the production path is unchanged.

Discover direct importers once per admitted module for a seed or sweep that needs them. Share a pass-local map from
imported package to importing directories, using the existing directory admission, module mapping and production
import sets. Every qualifying file in that pass sees the complete map regardless of parse order. An isolated
test-file parse can build it on demand. Rebuild on the next pass so an added or removed importer is reflected.

Each bulk directory walk owns its lazy per-module importer map and passes it only to the file parses it starts. Use
this in both the AST component's seed/sweep walk and the Go parser's directory walk. An ordinary watch or
standalone file parse uses its own per-file memo, including while a sweep is in progress. Keep the existing
per-file lock scope. The map expires with its owning walk. (Carried in the walk's parse context.)

## Risks / Trade-offs

- Test types add edges to production interfaces, so `implemented_by` totals grow on reindex; entries carry
  `test: true` and sort after production ones (existing dependents ordering).
- Watch freshness for test types is the existing sweep shortcut (`resolution.go:52`), no worse than production; a
  new importer is picked up by the next sweep the same way.
- Discovery costs one listing per admitted directory of a module per pass that needs it (the per-file walk is
  gone); an isolated watch parse of a qualifying test file pays it once. 3.1 measures whole-parse time on semengine
  before and after.
- A sweep's map may go stale mid-walk (fixed next sweep); a watch parse never reads it and sees current importers.
- Widely imported packages (`message`) gain many test edges; 3.1 lists them. Each is a true structural match.

## Migration Plan

None: the next index or sweep republishes test files whose `Implements` changed.

## Open Questions

- O1 (D2): closed by the owner's ruling (comment 7460771751): candidates widen for test types only, by D2's reverse
  importers; production candidates are unchanged.
- O2 (acceptance): closed by the same ruling: all eight test implementers of `graph.Graphable`.
