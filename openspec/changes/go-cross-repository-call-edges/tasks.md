# Go calls into another indexed repository link to that repository's symbol — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and `design.md`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

The fixture is two temp repositories:

- `engine` has root `go.mod` `example.org/engine` and package `natsclient` with `type Client struct{}`,
  `func (c *Client) SubscribeForRequests()` and `func NewClient() *Client`.
- `app` has `go.mod` `example.org/app`, a `Component` with field `client *natsclient.Client`, and its own
  `type Client struct{}` with a method `SubscribeForRequests`.

- [ ] 1.1 With `engine`'s snapshot visible to `app`, `c.client.SubscribeForRequests()` in `app` emits a `calls` edge
  equal to the method ID `engine`'s pass admitted. Premise: `methodImportDir` refuses the import (`gomod.go:113`).
  Test: `TestCrossRepositoryCalls/method_through_field`.
- [ ] 1.2 `natsclient.NewClient()` targets `engine`'s admitted function ID, not `external:`. With a second
  declaration of `NewClient` in `engine` (two files, or one constrained file), it stays `external:`. Premise:
  `parser.go:597`. Test: `.../package_function_unique`.
- [ ] 1.3 `c := natsclient.NewClient(); c.SubscribeForRequests()` in `app` targets `engine`'s method, never `app`'s
  same-named `Client` (#577 path, `locals.go:96,162,203`). Test: `.../peer_constructor_same_named_type`.
- [ ] 1.4 Guard (passes on main). Each of these emits no edge (a function call stays `external:`): a symbol
  `engine` does not declare; one in an excluded dir, an over-cap file or `engine`'s fold set; a nested module
  inside `engine`; a module path two registrations claim; a prefix that is not slash-delimited; and a peer under
  another authority. Test: `.../no_edge_without_an_admitted_target`.
- [ ] 1.5 Guard: with no registration, every existing `source/ast/golang` test passes unchanged.
- [ ] 1.6 Reconciliation: `engine` renames `SubscribeForRequests` and completes a pass while `app`'s bytes stay
  unchanged. After `app`'s next full pass, `code_impact` on the old target no longer lists `app`'s caller, even
  though the old target stays queryable. The new target gains it. Test: `TestPeerReconciliationDropsOldCaller`
  in `processor/ast-source`.
- [ ] 1.7 `code_impact`: a `caller` whose repository differs from the seed's carries `linked_by`. Neither a
  same-repository caller nor a cross-system `implemented_by` or `referenced_by` entry does. Test:
  `TestImpactCallersLinkedByAcrossRepositories`.
- [ ] 1.8 Registry, under `-race` with explicit synchronization (no sleeps). Test: `TestPeerRegistry`, with these
  subtests:
  - startup: no view before the peer's first index and fold; a view once it completes;
  - concurrent refresh: a consumer pass reads while the peer swaps views;
  - stop/replacement: a late `Stop` of an old component leaves its replacement registered;
  - duplicate claims;
  - authority isolation;
  - a frozen peer whose checkout gains a function and is then deleted: the consumer links by the view, not disk.

## 2. Implementation

- [ ] 2.1 `source/ast/golang`: build a declaration view from a pass's admitted entities and package scans (types
  bound to an (import path, name) pair). Add a second package-location kind (peer view, import path) on the call
  paths only: `callNameToEntityID`, `resolveMethodCall`, `initializerFunc`, `resultType` and `uniqueTypeDir`.
  Install a peer lookup hook in the style of `SetDirAdmission` (design D1, D3).
- [ ] 2.2 `processor/ast-source`: a process-wide registry keyed by authority, component token and watch path. Add
  view publication after the fold in the seed and each sweep, withdrawal on `Stop` by token, and one registry
  read per consumer pass (design D2).
- [ ] 2.3 `processor/code-context`: `linked_by` on `caller` dependents whose system differs from the seed's
  (design D4).

## 3. Verification

- [ ] 3.1 Run `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/ast-source/...
  ./processor/code-context/... ./source/ast/...`, `task spec:check` and `ateam test-spec --base origin/main`.
- [ ] 3.2 Each of these overlay mutants is caught:
  - the peer hook is ignored;
  - the consumer's own registration is eligible;
  - two claimants are accepted;
  - prefix matching is not slash-delimited;
  - the authority filter is skipped;
  - a non-unique function is accepted;
  - the view reads disk instead of admitted IDs;
  - `Stop` withdraws by path instead of token;
  - `linked_by` is put on a non-caller role.
- [ ] 3.3 Specialist reviews: `graph-event-reviewer` (edge targets, identity, reconciliation) and
  `go-component-reviewer` (registry lifecycle) on the diff. Findings are fixed or answered.
- [ ] 3.4 Acceptance on a two-repository local stack (semengine and semsource checkouts): `code_impact
  {"query": "SubscribeForRequests"}` on `(*natsclient.Client).SubscribeForRequests` lists the semsource caller
  `(*Component).subscribeVerb` with `linked_by`, at `line` 281. The check also confirms these, read from the
  file: line 283 holds `c.client.SubscribeForRequests(`, the caller's span contains 283, and no other semsource
  dependent's span does. The mini re-check stays with #544 DoD 3.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
