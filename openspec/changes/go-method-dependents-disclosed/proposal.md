# Go method dependents disclose calls through local-variable receivers

Approved-by:

Track: design (adds a `fusion-gateway` Requirement). Revised to the judge's ruling of 2026-12-06 on PR #586 (No at
`sha256:6b63995a26f9`: D1-B, D2 dropped, D3 production-only scan kept, D4-B with the judge's sentence); renamed from
`go-local-receiver-call-edges`.

## Why

#577, found in the beta.13 dogfood trial on the mini (2026-12-05): `code_impact` on semengine's
`(*natsclient.Client).SubscribeForRequests` returns 9 dependents with `complete: true`; `gopls references` lists 13
more in six unit-test files of `natsclient`. Each of the 13 calls the method on a local variable: 9 on
`c, err := NewClient(url)`, 3 on `c := connectedRequestClient(t)` (a helper in a `_test.go` file), 1 on
`c := tc.c` (a field of a struct declared in a test file). The Go call rule types only a method's own receiver and
its parameters (the go-method-call-edges ruling), so the index never records these calls.

The `code_impact` description already says Go has "no callers via … locals", but the reply carries nothing beside
`total` and `complete`, so 9 dependents with `complete: true` read as the full list. `complete` means a graph read
left entries out (#575), and none did.

## What Changes

- Each paged Go method seed's dependents carry, in `dependents.note`, on healthy and failed reads alike: "The Go
  index omits calls through local-variable receivers, including test locals initialized by helpers."
- `complete` keeps its graph-read meaning. Go interface seeds keep #575's sentence. No other seed gets this one.
- The note is built where #575's is (`seedNote`), so #576's cross-repository sentence (PR #587) can follow it.
- Which edges the index produces does not change: all 13 reported calls stay absent after reindexing.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Calls on local variables stay unlisted and are disclosed.** On a Go method an agent sees the same callers as
  today, plus one sentence saying calls through locals (including test setup through helpers) are missing, so it
  knows to look elsewhere before treating the list as complete.
- **The sentence sits beside the list, on every Go method, whether or not a read failed.** `complete` false still
  means only that a read lost entries, so an agent can tell "retry" from "look elsewhere".

## Non-goals

- New edges of any kind: typing locals, function-result tables, test-file scans (the judge's D1-B, D2, D3).
- A count of dropped calls; notes for Go functions or other languages.
- The `code_impact` description text, which already names locals.

## Consumers

SemTeams and SemDragon agents through `code_impact`; #544 DoD 3 re-checks this call.
