# A Go function call's qualifier binds by the declared package name — tasks

## 0. Approval

- [x] 0.1 Owner (or judge) approves `proposal.md` and the `code-call-graph` delta, revised to judge ruling
  7538632125 (No at `sha256:6e2219552cbf`).

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 Parser: #642's fixture (caller `example.org/app` importing `example.org/driver/v2` and its own
  `example.org/app/sdk`, whose `decoy.go` declares `package localname`), with no replace, a replace covering the
  driver, and a `go.work`: `F`'s calls hold no `sdk/decoy.go` ID and no `external:example.org/app/sdk` marker.
  Expected values are literal IDs. Premise: `parser.go:655` keys `importMap` by last path segment.
  Test: `TestGoParser_FunctionQualifierBindsTheDeclaredName` (`source/ast/golang/qualifier_binding_test.go`);
  the refused calls keep the spelled `sdk.Run`/`sdk.New`. Fails on main in all three layouts.
- [x] 1.2 Component (`processor/ast-source`): the same fixture before a checkout of `example.org/driver/v2` (declaring
  `package sdk`) registers, while it is registered and withheld, and after it stops, on a full pass and a watch
  parse; beside `TestPeerConfirmedOwnership`'s eligible-peer collision guard, which stays green.
  Test: `TestFunctionQualifierBindsTheDeclaredNameAcrossPeers` (`processor/ast-source/qualifier_binding_test.go`):
  under a covering replace or `go.work` the registered driver is withheld and the calls stay spelled; with no
  replace it is eligible and the driver's IDs are the answer (positive control). 32 decoy hits on main.
  `TestPeerConfirmedOwnership` stays green.
- [x] 1.3 Standalone handler: the fixture through `ASTHandler.Ingest` and a `Watch` event (no peer snapshot), in the
  style of `TestASTHandler_OwnModuleUnderReplaceOrWorkspace`.
  Test: `TestASTHandler_FunctionQualifierBindsTheDeclaredName` (`handler/ast/qualifier_binding_test.go`), with a
  same-package helper call proving the caller was parsed. Fails on main (full ingest and watch event).
- [x] 1.4 Parser: a blank import, a dot import, and an alias binding the qualifier elsewhere each supply no target
  through the last-segment key; a package whose declared name is unknown (a build-ignored `package main` file
  beside it) and matches by last segment keeps base's answer (guard).
  Test: `TestGoParser_FunctionQualifierRefusals`. Correction found while isolating the refusals: a build-ignored
  `package main` file alone leaves the clause known (it is not a candidate); an unknown name needs a GOOS-constrained
  only file beside it, or an external path. The blank and dot packages declare the qualifier itself and the import
  Go binds is external, so each refusal stands alone. Fails on main for Blank, Dot and Alias; the guards pass.
- [x] 1.6 Parser, beside the two generator cases (`FallbackSkipsADirectoryNotDeclaringTheQualifier`'s `dot1` and
  `dot2`, which stay removed): the judge's compiling control, `import "example.org/probe/q"` then `import .
  "example.org/probe/q"` with `q/q.go` declaring `package q`, `F` and `G`, keeps `q.F()` at `q/q.go`'s `F`, and so
  does a blank import of the same path in place of the dot (guards: pass on main, fail under task 2.1 at `391f29d`);
  with a `//go:build ignore` file of `q` also declaring `package q` and `F`, `q.F()` gets no target (base picks the
  ignored file).
  Test: `TestGoParser_SamePathImportKeepsItsFunctionEdge`; the dot and blank controls pass on main, the ignored
  generator case fails there (`gq-q-gen-go-F`).
- [x] 1.5 Guard (passes on main): an unaliased import whose declared name is the qualifier, and an alias, still
  resolve to their own IDs.
  Guards `Plain`, `Aliased` and `Unknown` in `TestGoParser_FunctionQualifierRefusals`.

## 2. Implementation

- [x] 2.1 `funcCallImport` replaces `importMap` in `callNameToEntityID`'s legacy branch: base's last keyed import,
  refused for a known declared name other than the qualifier (`declaredName`: the peer's name, else the admitted
  in-repo directory's agreed clause) or a binding (`bindings`, split from `uniqueBinding`) at another path. A blank
  or dot pick stands only when `bindings` finds exactly one separate import at its path, and then only base's ID
  of that package's one admitted, unconstrained declaration (`uniqueFunc`, `admitsFile`); a marker or any other
  target is withheld, never redirected. `importMap` stays for `typeNameToEntityID`.
  Also: `declaredName` treats an import of unknown ownership (with peers) as unknown, as `uniqueBinding` does;
  the `importMap` and `fileImports` comments now name type references as their only reader.
- [x] 2.2 `TestFunctionParity`: `parityFixes` takes a list per entity and a removal form (no replacement), with the
  11 literal removals and the reason for each; nothing else changes. `TestCallNameToEntityID_ExternalFunc` seeds
  `importSpecs`. The `#562` comment in `TestGoParser_QualifierBindsLikeTheCompiler` names #642.
  Also: `TestFunctionParity` fails when a ruled removal reappears (`which a ruled change removed`), so the 11
  removals are pinned, not merely permitted.

## 3. Verification

- [x] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./source/ast/... ./processor/ast-source/...
  ./handler/ast/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
  All pass. `test-spec` needs `ui/node_modules` for its Vitest scan, which this checkout lacks (4.2 GiB free, so no
  `npm ci`); it ran Go-only in a throwaway detached worktree with `ui/` and the
  `source/ast/testdata/idcollisions/ts/scoped.test.ts` fixture removed, and passed once
  `TestCallNameToEntityID_ExternalFunc` cited the requirement whose "External stays external" scenario it asserts.
- [x] 3.2 Overlay mutants (`go test -overlay`): dropping each of the three refusals, the same-path exception, or
  its admitted-declaration check is caught by a named test; sources' sha256 unchanged before and after.
  Result: detection 5/5. Dropping the declared-name refusal: the three #642 tests and `TestFunctionParity`;
  the binding refusal: `TestGoParser_FunctionQualifierRefusals` and `TestFunctionParity`; treating blank/dot as
  plain: those two and `TestGoParser_SamePathImportKeepsItsFunctionEdge`; dropping the same-path exception or its
  admitted-declaration check: `TestGoParser_SamePathImportKeepsItsFunctionEdge`. `parser.go` and `locals.go`
  sha256 unchanged before and after.

## 4. Review round 1 (REQUEST CHANGES at b9904f1, record 7539210941)

- [x] 4.1 Finding 1: base's candidate is chosen and pathed by base's key and trimmed literal again
  (`legacyImports`, `funcCallImport`); the decoded path is only evidence to withhold. Premise: `parser.go:716` keyed
  by `importSpecs`, so backquoted and escaped imports, plain or aliased, reached `q/gen.go`'s build-ignored `F`.
  Test: parity tree `ImportLiteralSpellings` (the four combinations), its lines recorded from base `8bb2e46` with the
  header's procedure: every prior line reproduced, two alias markers added. Fails at `b9904f1` (4 new targets).
- [x] 4.2 Finding 2: a declared name is evidence only from an admitted directory of the caller's own module
  (`methodImportDir`) or a peer eligible for the import (`peerPackageFor`); an alias is binding evidence
  (`bindingEvidence`, `evidenceName`; `bindings` is gone, `locals.go` is main's). Premise: `parser.go:728` counted
  withheld peers' names and `parser.go:736` read any in-repo directory, nested modules included. Tests:
  `TestFunctionQualifierEvidenceFollowsOwnership` (local q plain and aliased beside a driver a replace or go.work
  selects while an unselected checkout declaring `package q` registers; a nested decoy module under a replace or
  go.work; three lifecycle phases, full and watch) and `TestASTHandler_NestedDecoyKeepsTheMarker` (standalone
  path). Six component subtests and both handler subtests fail at `b9904f1`.
- [x] 4.3 Finding 3: `admittedFunc` requires one declaration, no build constraint, the same file and source
  admission, and admits a generic function. Test: `TestGoParser_SamePathImportKeepsItsFunctionEdge` calls
  `q.Generic(1)` through the dot and blank controls; fails at `b9904f1`.
- [x] 4.4 Overlay mutants: detection 9/9 (the five of 3.2, regenerated, plus reverting each of 4.1, 4.2's peer and
  directory evidence, and 4.3); `parser.go` and `locals.go` sha256 unchanged before and after.

## 5. Review round 2 (REQUEST CHANGES at c134dfa, record 7539571911)

- [x] 5.1 The blank/dot exception keeps base's candidate from the literal and resolves the decoded bound path on its
  own (`boundDefinition`): an admitted directory of the caller's own module (`methodImportDir`) holding exactly one
  unconstrained declaration in an admitted file, generic allowed; base's ID stands only when it names that file,
  else the call is withheld. `admittedFunc` is gone; `funcCallImport` returns the whole candidate. Premise:
  `parser.go:765` returned only the literal and lines 656-665 checked the definition against the literal's own
  directory, so an unrelated nested module at `q/` or a literally named `\x61` directory certified its decoy.
- [x] 5.2 Tests: `TestGoParser_SamePathExceptionNeedsTheBoundPackage`, `TestSamePathExceptionNeedsTheBoundPackage`
  (component, full and watch) and `TestASTHandler_SamePathExceptionNeedsTheBoundPackage` (standalone): both layouts
  with blank and dot imports; the reviewer's literal wrong IDs at `c134dfa` (8 component hits, 8 handler hits),
  none now. `TestGoParser_SamePathImportKeepsItsFunctionEdge` keeps the same-package and generic positive controls.
- [x] 5.3 Overlay mutants: detection 11/11 (4.4's nine regenerated, plus resolving the bound definition by the
  literal path or by an unowned directory); `parser.go` and `locals.go` sha256 unchanged before and after.

## 6. Archive

- [ ] 6.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
