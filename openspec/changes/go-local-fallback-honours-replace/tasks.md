# Go local fallback honours a covering replace or workspace, and the impact note admits the loss — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and `design.md`. Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 #641's fixture (caller `example.org/one`, nested `api/go.mod` declaring `example.org/tools` and
  `example.org/one/api`, `replace example.org/one/api => ../peer` and `=> ./fork`): calls to `Run` and `New` carry
  no `api/decoy.go` ID with no peer ever registered, before a peer seeds, while it is registered and after it stops,
  on a full pass and a watch parse. Expected values are literal IDs. Premise: `peers.go:446` returns early with no
  peer lookup (design D1).
- [ ] 1.2 The same under a `go.work` with no replace, with no peer registered.
- [ ] 1.3 The canonical fixture (`replace example.org/one/api => ./api`, `api/go.mod` declaring
  `example.org/one/api`): with no peer and with one registered, `api.Run()` is the literal marker
  `external:example.org/one/api.Run` and no `api/api.go` ID. Premise: `parser.go:659` mints the local ID with
  no peer (design D1).
- [ ] 1.4 Guard (passes on main): a package directly in the caller's module, under the same replace and `go.work`,
  still resolves to its own ID at each lifecycle point.
- [ ] 1.5 `TestGoParser_NestedModuleIsNotThisModule` also asserts `sub.F()` is `external:example.org/probe/sub.F`;
  its comment names #641 in place of #562.
- [ ] 1.6 A Go function seed with no caller edge (the canonical fixture's `api.Run`) on a healthy read: no entries,
  `complete` true and the new note, compared to a literal copied from the requirement; the existing mixed-page and
  failed-read assertions take the same literal, `linked_by` unchanged. Premise: `dependents.go:181` holds #587's
  text (design D2).

## 2. Implementation

- [ ] 2.1 Drop the `p.peers == nil` gate from `importUnresolved`; update its doc comment and those at its callers
  (`parser.go`, `gomod.go`, `locals.go`).
- [ ] 2.2 `goCrossRepoNote` takes the D2 text; its comment names the same-repository case.
- [ ] 2.3 `TestFunctionParity` takes the literal D3 exception for `NestedModuleIsNotThisModule`'s `Use`; nothing
  else.
- [ ] 2.4 After #644 lands, merge main (no rebase) and carry the D2 sentence into every requirement and test that
  quotes #587's sentence.

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./source/ast/... ./processor/ast-source/...
  ./processor/code-context/... ./processor/mcp-gateway/...`, `task spec:check`,
  `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 An overlay mutant restoring the gate is caught by 1.1-1.3; one restoring #587's note text by 1.6.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
