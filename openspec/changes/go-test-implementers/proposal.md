# Go test-file types implement the interfaces their declared methods satisfy

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:c3dd91fb8284

Track: design (adds a `code-reference-resolution` Requirement, modifies a `code-call-graph` and a `fusion-gateway`
one). Scope set by the owner's decision of 2026-12-06 recorded on #588 (fix the missing implementers, not only note
them) and the owner's ruling on PR #589 (comment 7460771751): "All 8: widen for tests".

## Why

#588, the #575 follow-up: `code_impact` on semengine's `graph.Graphable` (`4c91ebf8`) lists 3 implementers;
`gopls implementation` lists 14. Struct types declared in `_test.go` files never qualify, because the Go package scan
skips test files (`source/ast/golang/imports.go:116`), so `implementsOf` finds no declaration for them. #575's
`dependents.note` discloses this; the owner wants them listed.

At `4c91ebf8` eight test structs implement `Graphable`. Seven sit in unconstrained internal test files of packages
whose production files import `graph` (five in `processor/graph-ingest`, two in `storage/objectstore`). The eighth,
`message.TestStoredEntity`, sits in `message`, which cannot import `graph` (`graph` imports `message`), so the
production candidate rule never searches `graph`; the owner ruled it in by widening the search for test types only.

## What Changes

- A type declared in a same-package internal test file gets `implements` edges by the existing rule, with its
  declaration and its directly declared methods read from that directory's internal test files through #577's
  test-file view (unique, unconstrained declarations only). The interface is a production interface of the type's
  own package, a package its production files import, or (test types only) a package whose production files import
  the type's package.
- Production types are untouched: their declarations, methods and candidate interfaces come from production files
  only, so no production entity's `implements` changes, and a method declared in a test file never counts.
- The Go interface `dependents.note` stops naming test files in general and names only what stays omitted:
  implementers in external `_test` packages or build-constrained files.
- Acceptance on semengine `4c91ebf8`: the eight named test handles appear under `implemented_by` of
  `graph.Graphable` across pages with `test: true`, 0 dangling edges, and every production entity's `implements`
  is identical before and after.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Test doubles in a package's own tests are listed.** `code_impact` on a Go interface names the fakes and mocks a
  package's internal tests declare, under `implemented_by` with `test: true`, on the next reindex.
- **Test types are also matched against packages that import theirs (owner's ruling).** A fake in `message`'s tests
  is checked against interfaces in `graph` because `graph` imports `message`, so all eight `graph.Graphable` test
  implementers are listed. Production types keep today's candidates; interfaces only a test file imports are not.
- **Finding importers costs one module listing per index pass**, shared by every file in it (a lone watch parse
  lists for itself); the cost is measured on semengine before and after.
- **Doubtful signatures give no edge.** A test double with an import name bound twice, or beside a test type
  shadowing a built-in (`type string int`), is left out rather than matched by lookalike.
- **Build-tagged and external-package tests stay unlisted.** `//go:build integration` test doubles and `package
  p_test` types give no edge, matching how the index treats every constrained or foreign declaration; the note says so.

## Non-goals

- Interfaces declared in test files as targets; methods declared in test files counting for production types.
- Widening production candidates (#533); interface-to-interface matches; body references; `go/types`; other
  languages; the `code_impact` description text (it already says Go `implemented_by` is partial).

## Consumers

SemTeams and SemDragon agents through `code_impact`; #544 DoD 3 re-checks this call.
