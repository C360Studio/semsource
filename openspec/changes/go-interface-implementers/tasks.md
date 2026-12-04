# Go interfaces carry implemented_by — tasks

## 0. Approval

- [x] 0.1 Owner (or judge) approves `proposal.md` and `design.md`.

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 A struct with value and pointer methods matching a same-package interface, in a sibling file, carries an
  `implements` edge byte-matching the interface's ID. Test: `TestGoParser_ImplementsSamePackage`.
- [x] 1.2 A type in package `a` implementing an interface of in-repo package `b` that another file of `a` imports
  carries the edge; signatures use `string`, `[]b.Triple` and a type bound through an aliased in-repo import.
  Test: `TestGoParser_ImplementsImportedInterface`.
- [x] 1.3 No edge: a missing method; a differing signature (type, arity, result); a
  promoted method; an unexported method across packages; an interface embedding `b.Sealed` while `T` declares
  `seal()`; a type-set interface; an unaliased external qualifier; a pointer, map, func or variadic signature; a
  generic type or interface; a build-variant method; `T` or `I` declared in `t_linux.go` and `t_windows.go`; an
  interface outside candidacy; an empty interface. The fixture's one supported pair (`Base` → `Runner`) is a
  positive control and the test asserts the exact edge set, so it fails on main. Test: `TestGoParser_ImplementsInert`.
- [x] 1.4 `pkg.T` in a field, `var`, alias and embed resolves to the in-repo definition's ID when `T` has one
  unconstrained own-package declaration; with `t_linux.go`/`t_windows.go` competing, or an external, unbound,
  excluded or undeclared qualifier, the reference equals base's output byte for byte. Test:
  `TestGoParser_QualifiedTypeReferenceResolvesInRepo`.

## 2. Resolution (D1-D5)

- [x] 2.1 `packageScan` records each method's declaration with its file's imports, each own-package type's unique
  unconstrained declaration (file, kind), and the package's import paths; selection rules and cache signature
  unchanged. Test: extend `TestPackageScan_FuncsHarvested`.
- [x] 2.2 Signature normalization (D4), expected values as literal strings per supported and unsupported form.
  Test: `TestGoSignatureNormalization`.
- [x] 2.3 Candidate interfaces (D2, D3) and the match fill `Implements` in `extractTypeSpec`. Tests: 1.1-1.3.
- [x] 2.4 `typeNameToEntityID` upgrades certain qualified types, else runs base verbatim (D5). Test: 1.4.

## 3. Convergence (D6)

- [x] 3.1 `parseFingerprint` hashes `Implements`, `References`, `Embeds`, `Parameters`, `Returns`. Test: a sweep
  republishes an implementer after its interface gains a method (`processor/ast-source`).
- [x] 3.2 `dropFoldedTargets` filters `Implements`, `References`, `Embeds`. Test: extend
  `TestFold_CallerTargetsOnlySurvivingDefinitions`.

## 4. Disclosure (D7)

- [x] 4.1 `code_impact` description names Go `implemented_by` as partial; extend
  `TestCodeImpactDescriptionNamesDependents`.
- [x] 4.2 `docs/design/code-edges-by-language.md`: Go Implements cell and the supported and dropped forms.

## 5. Acceptance

- [x] 5.1 Pair-by-pair check on `C360Studio/semengine@779f1c1a` (design § Acceptance): the go/types program fails on
  any load error or package/type diagnostic, records the Go version, GOOS, GOARCH, CGO_ENABLED, tags and the
  revision, and lists every true pair keyed by full package paths and type names before classification; every
  emitted `implements` edge is mapped to its source and target declarations (an unmappable or ambiguous endpoint
  fails); emitted-minus-oracle is empty; `ContainerEntity`, `HarnessEntity`, `StoredMessage` → `graph.Graphable`
  are emitted. Record the program, its output and the measured recall on the PR.
  Result (2026-12-04, darwin/amd64, go1.26, CGO_ENABLED=1, no tags; recorded on PR #564): 1,404 files, 50
  implements edges, emitted-minus-oracle 0, all three controls present, recall 50/158 (31.6%).
- [x] 5.2 `task lint`, `go test ./...`, `go test -tags=integration ./source/... ./processor/ast-source/...`,
  `task spec:check`, `ateam test-spec`.

## 7. Review round 1 (https://github.com/C360Studio/semsource/pull/564#issuecomment-7425841019)

- [x] 7.1 A qualified type reference whose upgraded definition the collision fold withholds carries base's exact
  value per occurrence (field, embed, parameter, result; external marker or raw spelling): the parser keeps each
  upgraded entry's pre-upgrade value index-aligned (`CodeEntity.AppendRef`/`RestoreWithheld`), the fold restores
  it at seed, sweep and watch, and no longer drops non-upgraded references. Tests:
  `TestFold_WithheldQualifiedReferenceKeepsBaseValue`, `TestFold_CallerTargetsOnlySurvivingDefinitions`,
  `TestCodeEntity_RestoreWithheldKeepsIndexAlignment`.
- [x] 7.2 A blank `type _ interface{...}` is no candidate (no declaration evidence for `_`). Test:
  `TestGoParser_ImplementsBlankInterfaceSkipped`.
- [x] 7.3 File admission runs only for a satisfied interface, once per defining file per parse. Test:
  `TestGoParser_ImplementsFileProbeCount`.

## 6. Archive

- [ ] 6.1 Archive this change after the approving review record.
