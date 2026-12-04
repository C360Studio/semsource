# Go interfaces carry implemented_by — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and `design.md`. Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 A struct with value and pointer methods matching a same-package interface, in a sibling file, carries an
  `implements` edge byte-matching the interface's ID. Test: `TestGoParser_ImplementsSamePackage`.
- [ ] 1.2 A type in package `a` implementing an interface of in-repo package `b` that `a` imports (in another file
  of `a`) carries the edge; signatures name in-repo types through aliased and unaliased in-repo imports, and an
  embedded in-repo interface is expanded. Test: `TestGoParser_ImplementsImportedInterface`.
- [ ] 1.3 No edge (guard, passes on main): a missing method, a differing signature (types, arity, variadic,
  result), a promoted method, an unexported method across packages, an embedded external interface, an
  unaliased external qualifier, a generic type or interface, a type-set interface, a build-variant method, an
  interface outside candidacy, an empty interface. Test: `TestGoParser_ImplementsInert`.
- [ ] 1.4 `pkg.T` in a field, `var`, alias and embed resolves to the in-repo definition's ID; an external,
  unbound, excluded or undeclared qualifier keeps base's `external:` string. Test:
  `TestGoParser_QualifiedTypeReferenceResolvesInRepo`.

## 2. Resolution (D1-D5)

- [ ] 2.1 `packageScan` records each method's declaration with its file's imports, and the package's import paths;
  selection rules and cache signature unchanged. Test: extend `TestPackageScan_FuncsHarvested`.
- [ ] 2.2 Signature normalization (D4) with an independent oracle: literal expected strings per form. Test:
  `TestGoSignatureNormalization`.
- [ ] 2.3 Interface method sets (D3) and the match fill `Implements` in `extractTypeSpec`. Tests: 1.1-1.3.
- [ ] 2.4 `typeNameToEntityID` resolves bound in-repo qualified types (D5). Test: 1.4.

## 3. Convergence (D6)

- [ ] 3.1 `parseFingerprint` hashes `Implements`, `References`, `Embeds`, `Parameters`, `Returns`. Test: a sweep
  republishes an implementer after its interface gains a method (`processor/ast-source`).
- [ ] 3.2 `dropFoldedTargets` filters `Implements`, `References`, `Embeds`. Test: extend
  `TestFold_CallerTargetsOnlySurvivingDefinitions`.

## 4. Disclosure (D7)

- [ ] 4.1 `code_impact` description names Go `implemented_by` as partial; extend
  `TestCodeImpactDescriptionNamesDependents`.
- [ ] 4.2 `docs/design/code-edges-by-language.md`: Go Implements cell and a section on matched and dropped forms.

## 5. Acceptance

- [ ] 5.1 Parse `C360Studio/semengine@779f1c1a` and compare every Go `implements` edge with the go/types oracle:
  zero edges outside the oracle's pairs; `ContainerEntity`, `HarnessEntity` and `StoredMessage` implement
  `Graphable`; record recall against the 60 predicted pairs and the oracle source on the PR.
- [ ] 5.2 `task lint`, `go test ./...`, `go test -tags=integration ./source/... ./processor/ast-source/...`,
  `task spec:check`, `ateam test-spec`.

## 6. Archive

- [ ] 6.1 Archive this change after the approving review record.
