# Go test-file types implement the interfaces their declared methods satisfy

Approved-by:

Track: design (adds a `code-reference-resolution` Requirement, modifies a `code-call-graph` and a `fusion-gateway`
one). Scope set by the owner's decision of 2026-12-06 recorded on #588: fix the missing implementers, not only
note them.

## Why

#588, the #575 follow-up: `code_impact` on semengine's `graph.Graphable` (`4c91ebf8`) lists 3 implementers;
`gopls implementation` lists 14. Struct types declared in `_test.go` files never qualify, because the Go package scan
skips test files (`source/ast/golang/imports.go:116`), so `implementsOf` finds no declaration for them. #575's
`dependents.note` discloses this; the owner wants them listed.

At `4c91ebf8` eight test structs implement `Graphable`. Seven sit in unconstrained internal test files of packages
whose production files import `graph` (five in `processor/graph-ingest`, two in `storage/objectstore`). The eighth,
`message.TestStoredEntity`, sits in `message`, which does not and cannot import `graph` (`graph` imports `message`):
it is #575's "outside the importing packages" class, which this change leaves as it is.

## What Changes

- A type declared in a same-package internal test file gets `implements` edges by the existing rule, with its
  declaration and its directly declared methods read from that directory's internal test files through #577's
  test-file view (unique, unconstrained declarations only). The interface is still a production interface of the
  type's own package or a package its production files import.
- Production types are untouched: their declarations, methods and candidate interfaces come from production files
  only, so no production entity's `implements` changes, and a method declared in a test file never counts.
- The Go interface `dependents.note` stops naming test files in general and names only what stays omitted:
  implementers in external `_test` packages or build-constrained files.
- Acceptance on semengine `4c91ebf8`: the seven reachable test implementers of `graph.Graphable` are listed with
  `test: true`, 0 dangling edges, and every production entity's `implements` is identical before and after.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Test doubles in a package's own tests are listed.** `code_impact` on a Go interface names the fakes and mocks a
  package's internal tests declare, under `implemented_by` with `test: true`, on the next reindex.
- **The interface must be one the package's production code can reach.** A test type is matched against its own
  package's and its production imports' interfaces, exactly as a production type is; an interface only a test file
  imports is not searched, so a few test doubles stay unlisted and the note still covers them.
- **Seven, not eight, on `graph.Graphable`.** `message.TestStoredEntity` stays unlisted until a separate decision
  widens the candidate packages for every type; the note keeps naming that class.
- **Build-tagged and external-package tests stay unlisted.** `//go:build integration` test doubles and `package
  p_test` types give no edge, matching how the index treats every constrained or foreign declaration; the note says so.

## Non-goals

- Interfaces declared in test files as targets; methods declared in test files counting for production types.
- Widening the candidate packages (the #533 ruling); interface-to-interface matches; references in function bodies.
- `go/types`; other languages; the `code_impact` description text (it already says Go `implemented_by` is partial).

## Consumers

SemTeams and SemDragon agents through `code_impact`; #544 DoD 3 re-checks this call.
