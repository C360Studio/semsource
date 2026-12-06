# Go interface dependents: test implementers listed, the rest disclosed

Approved-by:

Track: design (modifies a `code-reference-resolution` Requirement and adds a `fusion-gateway` Requirement; adds a
field to the dependents reply).

## Why

#575, found in the beta.13 dogfood trial on the mini (2026-12-05): `code_impact` on semengine's `graph.Graphable`
returns three implementers with `complete: true`; `gopls implementation` lists 14. The 11 missing fall in three
classes, each a deliberate limit of the #533 change or an older one, none of which the reply admits:

1. Structs declared in `_test.go` files: the package scan excludes test files, so no test type ever qualifies.
   Most of semengine's are in packages that import `graph` (`graph-ingest`, `objectstore`).
2. Types and interfaces that satisfy it from a package that does not import `graph` (`message.Storable`,
   `ContentStorable`, `BinaryStorable`, the `message` test struct). `message` cannot import `graph` (`graph`
   imports `message`); the #533 ruling checks only the type's own and imported packages, and never interfaces.
3. Uses inside function bodies (`payload.(graph.Graphable)` in `graph-ingest/ingest.go`): Go references come from
   fields, `var` types and aliases only.

`complete` today means "a read left some out" (fusion-gateway), so it is true, and reads as "three things depend".

## What Changes

- A Go type declared in a `_test.go` file of its own package (not an external `_test` package) gets `implements`
  edges by the existing rule, checked against interfaces of its package and of what its package, test files
  included, imports. Production lookups keep their test-free scan.
- The dependents of a seed whose dependents the index records only partly carry a `note` naming the classes left
  out. For a Go interface it names implementers from packages that neither declare nor import the interface's
  package, interfaces whose methods include it, external test packages, and uses inside function bodies.
  `complete` keeps its meaning.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Test-only types that implement an interface are listed, marked as tests.** On a Go interface, an agent sees
  test doubles in the packages that already qualify; the dogfood case gains most of its missing test structs.
- **What the index cannot list is said beside the list, not by turning `complete` false.** Every Go interface's
  dependents carry one sentence naming the left-out classes; `complete` false still means only that a read failed,
  so an agent can tell "retry" from "look elsewhere".
- **Implementers outside the importing packages, interface-to-interface matches and uses inside function bodies
  stay unlisted.** The #533 ruling on candidate packages stands; the note covers them. Listing them waits for a
  named consumer.

## Non-goals

- Repository-wide implementer search; interfaces satisfied by interfaces; body references; external `_test`
  packages; build-tagged test files (a constrained declaration already gives no edge).
- Notes for other seed kinds: #576 (other repositories) and #577 (unresolved method receivers) may add theirs.
- The `code_impact` description text (it already says Go `implemented_by` is partial and sits near its budget).

## Consumers

SemTeams and SemDragon agents through `code_impact`; the scorecard's Go questions; #544 DoD 3 re-checks this call.
