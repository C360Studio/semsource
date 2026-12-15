# An oversized batch read is split, and a dependents answer says what it could not read — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 Integration, over a real NATS server at its default limit with a stubbed batch responder: a seed with 60
  callers of about 30 KB each lists all 60, `total` 60 and no read sentence.
- [ ] 1.2 Unit: a refused batch splits until each part fits; entities and unhydrated IDs come back in request order, a
  repeated ID once. Guards: another error is returned after one read, as is a lone ID refused as too large.
- [ ] 1.3 Unit: each of the three read sentences opens the note, for a Go seed and for a Python seed; N counts
  distinct dependents. Guards: a healthy read carries none, and a seed that itself fails to hydrate carries none.
- [ ] 1.4 Through `Component`: a literal search and an exact-name lookup whose batch is refused as too large answer.

## 2. Implementation

- [ ] 2.1 The splitting client in `processor/code-context`, wrapped once around the component's graph client; reuse
  `prefixlist.IsResponseTooLarge`. Correct the `hydrateBatchSize` comment (mean 9.6 KB, p95 19.7 KB, largest 110 KB).
- [ ] 2.2 The read sentences in `listDependents`; `setProvider` keeps them first.
- [ ] 2.3 The `code_impact` description, under the existing 11,264-byte tools/list budget (10,559 today).

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/code-context/...
  ./processor/mcp-gateway/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of the split and the sentences are each caught.
- [ ] 3.3 Run the changed read path against the mini's live graph, read-only, without restarting its stack: all 123
  semteams callers of `NewBaseMessage` are listed. Record the count in the PR, or why it could not run.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.
