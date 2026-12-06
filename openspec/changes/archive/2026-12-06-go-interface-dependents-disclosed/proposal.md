# Go interface dependents disclose what the index omits

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:9f19dde1e2d8

Track: design (adds a `fusion-gateway` Requirement and a `note` field to the dependents reply). Revised to the
judge's ruling of 2026-12-06 on PR #584 (No at `sha256:541fc6c279c7`: D1 B, D2 narrowed to Go interface seeds, D3 A).

## Why

#575, found in the beta.13 dogfood trial on the mini (2026-12-05): `code_impact` on semengine's `graph.Graphable`
returns three implementers with `complete: true`; `gopls implementation` lists 14. The 11 missing fall in classes
the index never records, none of which the reply admits:

1. Structs declared in `_test.go` files: the Go package scan excludes test files, so no test type qualifies.
2. Types and interfaces that satisfy it from a package that neither declares nor imports `graph`
   (`message.Storable`, `ContentStorable`, `BinaryStorable`, the `message` test struct); the #533 ruling checks only
   the type's own and imported packages, and never interfaces.
3. Uses inside function bodies (`payload.(graph.Graphable)` in `graph-ingest/ingest.go`): Go references come from
   fields, `var` types and aliases only.

`complete` means "a read left some out", so it is true, and `total: 3` reads as "three things depend on this".

## What Changes

- Each paged Go interface seed's dependents carry a fixed `note`, on healthy and incomplete reads alike:
  "This index can omit implementers declared in test files, implementers outside the interface's own package and
  its importing packages, other interfaces with the same or a larger method set, and references inside function
  bodies."
- `complete` keeps its meaning. No other seed gets a note. Which edges the index produces does not change.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Test-only implementers stay unlisted and are disclosed.** On a Go interface an agent still sees only
  production implementers from the existing rule, and the note tells it test doubles may exist.
- **The caveat sits beside the list, not in `complete`.** Every Go interface's dependents carry the one sentence;
  `complete` false still means only that a read lost entries, so an agent can tell "retry" from "look elsewhere".
- **Implementers outside the importing packages, interface-to-interface matches and uses inside function bodies
  stay unlisted.** The #533 ruling on candidate packages stands; the note names them.

## Non-goals

- New edges of any kind; repository-wide implementer search; body references.
- Notes for other seed kinds: #576 and #577 make their own decisions.
- The `code_impact` description text (it already says Go `implemented_by` is partial and sits near its budget).
- An exhaustive dependent list: callers still need another source for that.

## Consumers

SemTeams and SemDragon agents through `code_impact`; #544 DoD 3 re-checks this call.
