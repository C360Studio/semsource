# Go calls into another indexed repository link to that repository's symbol — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and `design.md`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

Fixture: two temp repositories, `engine` (root `go.mod` `example.org/engine`, package `natsclient` with
`type Client struct{}`, `func (c *Client) SubscribeForRequests()`, `func NewClient() *Client`) and `app`
(`go.mod` `example.org/app`, a `Component` with field `client *natsclient.Client`).

- [ ] 1.1 With `engine` registered as a peer of `app`, `c.client.SubscribeForRequests()` in `app` emits a `calls`
  edge byte-equal to the method ID `engine`'s own parser mints. Premise: `methodImportDir` refuses the import
  (`gomod.go:113`). Test: `TestCrossRepositoryCalls/method_through_field`.
- [ ] 1.2 `natsclient.NewClient()` targets `engine`'s function ID, not `external:`. Premise: `parser.go:597`.
  Test: `.../package_function`.
- [ ] 1.3 Guard (passes on main): a symbol `engine` does not declare, one in an excluded dir or over-cap file, one
  in `engine`'s fold set, a nested module inside `engine`, and a module path two peers claim all emit no edge (a
  function call stays `external:`). Test: `.../no_edge_without_a_minted_target`.
- [ ] 1.4 Guard: with no peer registered, every existing `source/ast/golang` test passes unchanged.
- [ ] 1.5 Peer table: registering at `Start` and deregistering at `Stop` changes the next reindex's fingerprint
  for the calling file, so it is republished with and without the edge. Test:
  `TestPeerTableDrivesReindex` in `processor/ast-source`.
- [ ] 1.6 `code_impact` dependents: an entry whose repository differs from the seed's carries `linked_by`; a
  same-repository entry does not. Test: `TestImpactDependentsLinkedByAcrossRepositories`.
- [ ] 1.7 Race: a consumer reindex and a peer's own reindex run concurrently under `-race` with no shared parser.
  Test: `TestCrossRepositoryLookupIsRaceFree` (explicit synchronization, no sleeps).

## 2. Implementation

- [ ] 2.1 `source/ast/golang`: package location (lookup parser, dir) through `typeDir`, `resolveQualifier`,
  `packageScan`, field hops, method lookup and `callNameToEntityID`; a peer resolver hook set like
  `SetDirAdmission` (design D1, D3).
- [ ] 2.2 `processor/ast-source`: the authority-keyed peer table, registration at `Start`/`Stop`, per-consumer
  lookup parsers with the peer's admission and fold closures (design D2).
- [ ] 2.3 `processor/code-context`: `linked_by` on dependents whose system differs from the seed's (design D4).

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/ast-source/...
  ./processor/code-context/... ./source/ast/...`, `task spec:check`, `ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (peer hook ignored, own module treated as a peer, ambiguous module path accepted, peer
  admission skipped, fold set skipped, `linked_by` on same-repository entries) are each caught.
- [ ] 3.3 Specialist reviews: `graph-event-reviewer` (edge targets, identity) and `go-component-reviewer`
  (ast-source lifecycle) on the diff; findings fixed or answered.
- [ ] 3.4 Acceptance on a two-repository local stack (semengine + semsource checkouts): `code_impact
  {"query": "SubscribeForRequests"}` lists `processor/code-context/component.go:283` with `linked_by`. The mini
  re-check stays with #544 DoD 3.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
