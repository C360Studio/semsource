# Go test-file types implement the interfaces their declared methods satisfy — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge, within the owner's decision on #588) approves `proposal.md` and `design.md`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 An internal test type declaring an imported in-repo interface's methods (methods split across two
  internal test files) gets the `implements` edge; the entity carries it with the literal interface ID. Premise:
  `imports.go:116` skips `_test.go`, so `implementsOf` finds no declaration.
- [ ] 1.2 Same-package interface: an internal test type implementing an interface of its own package.
- [ ] 1.2a Reverse importer: an internal test type of `message` implementing an interface of `graph`, which imports
  `message`, gets the edge; a production type of `message` with the same methods gets none.
- [ ] 1.3 Guard: no edge for a `p_test` type, a `//go:build` or `_linux_test.go` type, a type declared twice in one
  file or across test files or beside a constrained competitor (either order) or also in production, a method
  declared twice or only constrained, a signature naming a test-declared type, a test-declared interface, an
  interface reachable only through a test file's import, and an importing package that is excluded, linked, hidden
  or a nested module.
- [ ] 1.3a Guard (D3, literal no-edge cases): duplicate aliases binding `q` in `[]q.Triple`; an alias colliding
  with an unaliased package named `q`, in either import order; a method returning `string` beside a sibling
  internal test's `type string int`. The production path's edges for the same shapes are unchanged.
- [ ] 1.4 Guard: a production type's `implements` equals a literal list with and without test files declaring an
  extra method on it and a competing type of its name, in both parse orders.

## 2. Implementation

- [ ] 2.1 `testDeclEntry`: harvest type declarations and directly declared methods with ambiguity in `scanTests`.
- [ ] 2.2 `implementsOf`/`satisfies`: choose the declaration and method lookup by `internalTest(filePath)`.
- [ ] 2.2a Discover direct importers once per admitted module for a seed or sweep that needs them. Share a
  pass-local map from imported package to importing directories, using the existing directory admission, module
  mapping and production import sets. Every qualifying file in that pass sees the complete map regardless of parse
  order. An isolated test-file parse can build it on demand. Rebuild on the next pass so an added or removed
  importer is reflected. Each bulk directory walk owns its lazy per-module importer map and passes it only to the
  file parses it starts (the AST component's seed/sweep walk and the Go parser's `ParseDirectory`); a watch or
  standalone parse uses its own per-file memo, even mid-sweep; the per-file lock scope is unchanged. Tests: through
  both bulk entry points, two qualifying files share one discovery; a cold single-file parse finds the
  reverse-importer edge; removing the import drops the edge on the next sweep; interleaving, with explicit
  synchronization (no sleeps, `-race`): pause the sweep after discovery, remove the import, assert a watch parse of
  the qualifying test file omits the edge, then resume the sweep.
- [ ] 2.2b D3 signature binding on the test-implementer path only: `uniqueBinding` for qualifiers on both sides,
  test declarations before production or predeclared names, competitors counted before filtering.
- [ ] 2.3 `goInterfaceNote` (`processor/code-context/dependents.go`) and its tests take D4's text.

## 3. Acceptance

- [ ] 3.1 semengine `4c91ebf8`: parse every `.go` file on `main` and on this branch; the eight named internal
  test handles carry the edge and appear under `graph.Graphable`'s `implemented_by` role across pages (not
  `dependents.total`, which counts every role); every `implements` target is a minted entity (0 dangling); every
  production entity's `implements` is identical; count the other added test edges; report whole-parse time on both.
- [ ] 3.2 `task lint`, `go test ./...`, `go test -race ./source/ast/golang/ ./processor/code-context/`,
  `task spec:check`, `ateam test-spec`.

## 4. Close

- [ ] 4.1 Archive the change after the approving review record.
