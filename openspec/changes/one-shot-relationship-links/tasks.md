# One-shot sources get K's relationship links — tasks

## 0. Approval

- [x] 0.1 Proposal, design and spec deltas approved by the judge.

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 Separate frozen components whose walks both begin before either view installs, in either completion
  order: the consumer's call targets the peer's admitted ID and the seed's `external:` target is reconciled away.
  Test: `TestFrozenPathRelinksAfterPeerView`.
- [x] 1.2 Sibling frozen paths of one component, walked in sequence and overlapping, link to each other.
- [x] 1.3 Guard: a lone frozen path walks exactly once; a path's own first install marks nothing; a path whose last
  read already held the installing registration is not re-linked; installs during the seed coalesce into one walk.
  Test: `TestFrozenRelinkOnlyForMissedPeers` (walk counter, explicit synchronization, no sleeps).
- [x] 1.4 Guard: a re-link refuses, publishing nothing and keeping its view, after a `.go` edit, add or delete,
  after a `go.mod`-only change removing a covering `replace`, after a `replace` removed during the re-link walk and
  restored before it ends, and when it reads a key the seed never read; an edit inside an excluded nested checkout
  under `.worktrees/` does not refuse. Tests: `TestFrozenRelinkRefusesChangedInputs`, `TestInputRecordCoveredBy`.
- [x] 1.5 Guard: a watched or swept component ignores the notification.
- [x] 1.6 The spawned `add_source` config with `watch: false` reaches the same re-link (spawned config path).
  Test: `TestIntegration_ParallelOneShotSeedsLinkAcrossRepositories`.
- [x] 1.7 Supersession: a links-only request marks and clears nothing in a scope holding a missing path and a
  marked entity, and links a passage. Test: `TestLinksOnlyPassMarksNothing`.
- [x] 1.8 Supersession: a links-only request with a reason, `systems`, `root_path`, `absent`, `owner` or `deleted`
  is refused; identical waiting ones merge.
- [x] 1.9 Supersession, fake clock: an index-behind failure re-runs after 30 s without holding the gate; a success
  ends the request even when unrelated entities are written afterwards; still failing at 30 minutes logs a WARN and
  degrades health; Stop drops a waiting retry.
- [x] 1.10 A frozen ast-source and a frozen doc-source each send one links-only request only once a listing of
  their system shows every offered link-relevant statement (component path and spawned config path); a watched
  one sends none. Fake clock and a listing that withholds the passage past settlement: released before 30 minutes,
  the request follows the release and the passage links; held across 30 minutes, no request is sent, a WARN is
  logged and health stays degraded after the later release. Tests: `internal/linkvis` (`TestAQualifiedMentionWaitsForItsReceiver`,
  `TestAWriteAppliedLateIsWaitedFor`, `TestAWriteHeldAcrossTheBoundIsReported`) and the two
  `TestIntegration_Frozen*SeedAsksForLinksOnceVisible`.
- [x] 1.11 The Go function and method note ends with the D3 sentence verbatim (exact-JSON oracle in code-context
  and the MCP projection).

## 2. Implementation

- [x] 2.1 Per-path peer read set, first-install notification, frozen re-link marks and the coalesced worker (D1).
- [x] 2.2 Per-walk record of the parser's consumed inputs; seed keeps it; re-link compares before publishing (D2).
- [x] 2.3 Note sentence (D3).
- [x] 2.4 `LinksOnly` request field, validation, links-only attempt (D4).
- [x] 2.5 Index-lag retry, terminal WARN and health condition, Stop (D5).
- [x] 2.6 Seed link digests, the visibility listing and the links-only request in ast-source and doc-source (D4).

## 3. Verification

- [x] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/ast-source/...
  ./processor/doc-source/... ./processor/supersession/... ./processor/code-context/... ./processor/mcp-gateway/...`,
  `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) of the missed-peer check, the consumed-input comparison, the
  visibility check and the links-only scope are each caught.
- [ ] 3.3 Live on the mini in an isolated compose project with the #657 one-shot `rel.json` (never the `dogfood-*`
  stack): `code_impact {"query":"NewBodyResolver","limit":100}` lists `buildBodyResolver` with `linked_by`, and
  `code_context {"query":"buildPayloadRegistry"}` has `mentioned_in`; record both on the PR.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
