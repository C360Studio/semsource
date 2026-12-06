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
- [ ] 1.3 Guard: no edge for a `p_test` type, a `//go:build` or `_linux_test.go` type, a type declared twice
  across test files or also in production, a method declared twice or only constrained, a signature naming a
  test-declared type, a test-declared interface, an interface reachable only through a test file's import, and an
  importing package that is excluded, linked, hidden or a nested module.
- [ ] 1.4 Guard: a production type's `implements` equals a literal list with and without test files declaring an
  extra method on it and a competing type of its name, in both parse orders.

## 2. Implementation

- [ ] 2.1 `testDeclEntry`: harvest type declarations and directly declared methods with ambiguity in `scanTests`.
- [ ] 2.2 `implementsOf`/`satisfies`: choose the declaration and method lookup by `internalTest(filePath)`.
- [ ] 2.2a Reverse importers of a directory (D2): module walk under the walk rules, memoized per `ParseFile`,
  computed only for a qualifying test type with a method; `// shortcut:` on the walk.
- [ ] 2.3 `goInterfaceNote` (`processor/code-context/dependents.go`) and its tests take D4's text.

## 3. Acceptance

- [ ] 3.1 semengine `4c91ebf8`: parse every `.go` file on `main` and on this branch; all eight internal test
  implementers of `graph.Graphable` carry the edge; every `implements` target is a minted entity (0 dangling); every
  production entity's `implements` is identical; count the other added test edges; report whole-parse time on both.
- [ ] 3.2 `task lint`, `go test ./...`, `go test -race ./source/ast/golang/ ./processor/code-context/`,
  `task spec:check`, `ateam test-spec`.

## 4. Close

- [ ] 4.1 Archive the change after the approving review record.
