# Go test-file types implement the interfaces their declared methods satisfy — tasks

## 0. Approval

- [x] 0.1 Owner (or judge, within the owner's decision on #588) approves `proposal.md` and `design.md`.

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 An internal test type declaring an imported in-repo interface's methods (methods split across two internal
  test files) gets the `implements` edge; the entity carries it with the literal interface ID. Premise:
  `imports.go:116` skips `_test.go`, so `implementsOf` finds no declaration. Test:
  `TestGoParser_TestTypesImplementInterfaces` (fake, methods in a_test.go and b_test.go).
- [x] 1.2 Same-package interface: an internal test type implementing an interface of its own package. Test:
  `TestGoParser_TestTypesImplementInterfaces` (TestStoredEntity -> Storable).
- [x] 1.2a Reverse importer: an internal test type of `message` implementing an interface of `graph`, which imports
  `message`, gets the edge; a production type of `message` with the same methods gets none. Test:
  `TestGoParser_TestTypesImplementInterfaces` (TestStoredEntity -> Graphable; Prod gets none).
- [x] 1.3 Guard: no edge for a `p_test` type, a `//go:build` or `_linux_test.go` type, a type declared twice in one
  file or across test files or beside a constrained competitor (either order) or also in production, a method
  declared twice or only constrained, a signature naming a test-declared type, a test-declared interface, an
  interface reachable only through a test file's import, and an importing package that is excluded, linked, hidden
  or a nested module. Tests: `TestGoParser_TestTypeImplementersInert`, `TestGoParser_TestTypesImplementInterfaces`
  (p_test, test-only import), `TestGoParser_ImportersFollowWalkRules` (hidden, `_`, testdata, nested module).
- [x] 1.3a Guard (D3, literal no-edge cases): duplicate aliases binding `q` in `[]q.Triple`; an alias colliding with
  an unaliased package named `q`, in either import order; a method returning `string` beside a sibling internal
  test's `type string int`. The production path's edges for the same shapes are unchanged. Test:
  `TestGoParser_TestTypeSignaturesBindUniquely`; the shadowed `string` in `TestGoParser_TestTypeImplementersInert`.
- [x] 1.4 Guard: a production type's `implements` equals a literal list with and without test files declaring an
  extra method on it and a competing type of its name, in both parse orders. Test:
  `TestGoParser_TestFilesNeverChangeProductionImplements`.

## 2. Implementation

- [x] 2.1 `testDeclEntry`: harvest type declarations and directly declared methods with ambiguity in `scanTests`.
  (`locals.go`: `testDeclEntry.decls/methods/badMethods`.)
- [x] 2.2 `implementsOf`/`satisfies`: choose the declaration and method lookup by `internalTest(filePath)`.
  (`implements.go`: `testImplementsOf`, `matchInterfaces`, `keyRules`.)
- [x] 2.2a Discover direct importers once per admitted module for a seed or sweep that needs them. Share a
  pass-local map from imported package to importing directories, using the existing directory admission, module
  mapping and production import sets. Every qualifying file in that pass sees the complete map regardless of parse
  order. An isolated test-file parse can build it on demand. Rebuild on the next pass so an added or removed
  importer is reflected. Each bulk directory walk owns its lazy per-module importer map and passes it only to the
  file parses it starts (the AST component's seed/sweep walk and the Go parser's `ParseDirectory`); a watch or
  standalone parse uses its own per-file memo, even mid-sweep; the per-file lock scope is unchanged. Tests: through
  both bulk entry points, two qualifying files share one discovery; a cold single-file parse finds the
  reverse-importer edge; removing the import drops the edge on the next sweep; interleaving, with explicit
  synchronization (no sleeps, `-race`): pause the sweep after discovery, remove the import, assert a watch parse of
  the qualifying test file omits the edge, then resume the sweep. (`source/ast/walkscope.go`,
  `golang/importers.go`.) Tests: `TestGoParser_ImportersDiscoveredOncePerWalk`,
  `TestGoParser_WatchParseMidWalkSeesCurrentImporters`, `TestParseDirectory_SharesImporterDiscovery`,
  `TestParseDirectory_WatchParseMidSweepSeesCurrentImporters`.
- [x] 2.2b D3 signature binding on the test-implementer path only: `uniqueBinding` for qualifiers on both sides,
  test declarations before production or predeclared names, competitors counted before filtering.
- [x] 2.3 `goInterfaceNote` (`processor/code-context/dependents.go`) and its tests take D4's text.

## 3. Acceptance

- [x] 3.1 semengine `4c91ebf8`: parse every `.go` file on `main` and on this branch; the eight named internal test
  handles carry the edge and appear under `graph.Graphable`'s `implemented_by` role across pages (not
  `dependents.total`, which counts every role); every `implements` target is a minted entity (0 dangling); every
  production entity's `implements` is identical; count the other added test edges; report whole-parse time on both.
  Results: PR #589 acceptance comment.
- [x] 3.2 `task lint`, `go test ./...`, `go test -race ./source/ast/golang/ ./processor/code-context/`, `task
  spec:check`, `ateam test-spec`.

## 5. Review round 1

- [x] R1.1 Finding 1 (review 7461386934): a needed method counts only when no own-package production file declares
  it in any build (`methodSeen`), and test and production receivers are read with parentheses removed
  (`recvTypeName`). Test: `TestGoParser_TestTypeMethodCompetitors` (sole and duplicate, value and pointer, plain,
  Linux-only and parenthesized); production parity stays `TestGoParser_TestFilesNeverChangeProductionImplements`.
- [x] R1.2 Finding 2: the test-type collision check and strict bare-name lookup read own-package evidence
  (`ownDeclares`), so ignored (`_`, `.`) and `package documentation` files neither compete nor shadow. Test:
  `TestGoParser_IgnoredFilesNeverHideTestImplementers`; real collisions stay in
  `TestGoParser_TestTypeImplementersInert`.
- [x] R1.3 Finding 3: discovery skips hidden and vendor directories always, leaves testdata and `_` to the owning
  source's admission, and prunes only directories `moduleOrigin` assigns to another module (a go.mod link out of the
  root does not split). Tests: `TestGoParser_ImporterDiscoveryFollowsD2`,
  `TestParseDirectory_ImporterDiscoveryFollowsD2` (genuine nested module as the negative control).
- [x] R1.4 Finding 4: discovery polls the parse context per directory, the parse fails with the cancellation, both
  bulk walks return it, and `WalkScope.Value` stores nothing on error. Tests:
  `TestGoParser_ImporterDiscoveryHonorsCancellation` (cold, bulk, no partial map),
  `TestParseDirectory_ImporterDiscoveryHonorsCancellation`.
- [x] R1.5 Non-blocking: `TestRepositoryTreeIDsAreUnique` shares one walk scope across its parses.
- [x] R1.6 Re-run task 3.1 on semengine `4c91ebf8` at the round-1 head.

## 6. Review round 2

- [x] R2.1 Finding 1 (review 7461666694): `recvTypeName` accepts only one receiver field with at most one name,
  `ast.Unparen` around at most one optional star, then an identifier, for test methods and production competitor
  evidence. Test: `TestGoParser_MalformedReceiversGiveNoEdge` (the reviewer's `**T`, `*(*T)`, two names, two fields;
  my `T[int]`, `*r.T`, `[2]T`; nested parentheses as positives).
- [x] R2.2 Finding 3: the starting module's path from the source root has no hidden or vendor segment, and the walk
  checks admission (its starting directory included) before module lookup. Tests:
  `TestGoParser_DiscoveryStartsOnlyInAdmittedModules` (nested and testdata positives; vendor, hidden,
  refused-ancestor and, with no owning source, nested-git-root negatives; an importer in the refused module's root),
  `TestGoParser_DiscoveryNeverReadsExcludedModules`, `TestParseDirectory_DiscoveryStartsOnlyInAdmittedModules`.
- [x] R2.3 Finding 4: discovery checks the context after the walk, so a cancellation in the last callback fails the
  parse and the walk scope keeps nothing. Tests: `TestGoParser_CancellationInFinalCallback` (cold; walk-scoped retry
  after an import removal); `TestParseDirectory_CancellationInFinalCallback` as a guard.
- [x] R2.4 Re-run task 3.1 on semengine `4c91ebf8` at the round-2 head.

## 7. Review round 3

- [x] R3.1 Judge ruling on round 3 (comment 7462014588): discovery maps each import target, checks its admission,
  then its module ownership, so an admitted importer of a refused module never causes that module's go.mod to be
  read. Test: `TestGoParser_DiscoveryNeverReadsExcludedModules` (bridge importing the excluded module through a
  local replace).

## 4. Close

- [x] 4.1 Archive the change after the approving review record.
