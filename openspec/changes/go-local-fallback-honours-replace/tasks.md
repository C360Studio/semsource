# Go local fallback honours a covering replace or workspace with no peer registered — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`. Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 #641's fixture (caller `example.org/one`, nested `api/go.mod` declaring `example.org/tools` and
  `example.org/one/api`, `replace example.org/one/api => ../peer` and `=> ./fork`): calls to `Run` and `New` carry
  no `api/decoy.go` ID with no peer ever registered, before a peer seeds, while it is registered and after it stops,
  on a full pass and a watch parse. Expected values are literal IDs. Premise: `peers.go:446` returns early with no
  peer lookup.
- [ ] 1.2 The same under a `go.work` with no replace, with no peer registered.
- [ ] 1.3 Guard (passes on main): a package directly in the caller's module, under the same replace and `go.work`,
  still resolves to its own ID at each lifecycle point.
- [ ] 1.4 `TestGoParser_NestedModuleIsNotThisModule` also asserts `sub.F()` is `external:example.org/probe/sub.F`;
  its comment names #641 in place of #562.

## 2. Implementation

- [ ] 2.1 Drop the `p.peers == nil` gate from `importUnresolved` and update its doc comment and the comments at
  its callers (`parser.go`, `gomod.go`, `locals.go`).
- [ ] 2.2 `TestFunctionParity` takes a literal exception for `NestedModuleIsNotThisModule`'s `Use`: base's
  `sub-sub-go-F` ID may be missing and `external:example.org/probe/sub.F` present; nothing else.

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./source/ast/... ./processor/ast-source/...`,
  `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 An overlay mutant restoring the gate is caught by 1.1 and 1.2.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
