# One-shot sources get K's relationship links — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval. Owner (or judge) approves `proposal.md`, `design.md` and the
  spec deltas.

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 Separate frozen components whose walks both begin before either view installs, in either completion
  order: the consumer's call targets the peer's admitted ID and the seed's `external:` target is reconciled away.
  Test: `TestFrozenPathRelinksAfterPeerView`.
- [ ] 1.2 Sibling frozen paths of one component, walked in sequence and overlapping, link to each other.
- [ ] 1.3 Guard: a lone frozen path walks exactly once; a path's own first install marks nothing; a path whose last
  read already held the installing registration is not re-linked; installs during the seed coalesce into one walk.
  Test: `TestFrozenRelinkOnlyForMissedPeers` (walk counter, explicit synchronization, no sleeps).
- [ ] 1.4 Guard: a re-link refuses, publishing nothing and keeping its view, after a `.go` edit, add or delete, and
  after a `go.mod`-only change removing a covering `replace`. Test: `TestFrozenRelinkRefusesChangedInputs`.
- [ ] 1.5 Guard: a watched or swept component ignores the notification.
- [ ] 1.6 The spawned `add_source` config with `watch: false` reaches the same re-link (spawned config path).
- [ ] 1.7 Supersession: a links-only request marks and clears nothing in a scope holding a missing path and a
  marked entity, and links a passage. Test: `TestLinksOnlyPassMarksNothing`.
- [ ] 1.8 Supersession: a links-only request with a reason, `systems`, `root_path`, `absent`, `owner` or `deleted`
  is refused; identical waiting ones merge.
- [ ] 1.9 Supersession, fake clock and head: an index-behind failure re-runs after 30 s without holding the gate; a
  success followed by a head advance re-runs and links the late passage (graph application held past settlement,
  then released); expiry after a failure logs a WARN and degrades health; Stop drops an armed request.
- [ ] 1.10 A frozen ast-source and a frozen doc-source each send one links-only request after their seed settles
  (component path and spawned config path); a watched one sends none at seed end.
- [ ] 1.11 The Go function and method note ends with the D3 sentence verbatim (exact-JSON oracle in code-context
  and the MCP projection).

## 2. Implementation

- [ ] 2.1 Per-path peer read set, first-install notification, frozen re-link marks and the coalesced worker (D1).
- [ ] 2.2 Resolution-input digest at seed, checked before and after the re-link walk (D2).
- [ ] 2.3 Note sentence (D3).
- [ ] 2.4 `LinksOnly` request field, validation, links-only attempt (D4).
- [ ] 2.5 Armed re-run, terminal WARN and health condition, Stop (D5).
- [ ] 2.6 Post-seed links-only request in ast-source and doc-source (D4).

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/ast-source/...
  ./processor/doc-source/... ./processor/supersession/... ./processor/code-context/... ./processor/mcp-gateway/...`,
  `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of the missed-peer check, the resolution-input guard and the
  links-only scope are each caught.
- [ ] 3.3 Live on the mini in an isolated compose project with the #657 one-shot `rel.json` (never the `dogfood-*`
  stack): `code_impact {"query":"NewBodyResolver","limit":100}` lists `buildBodyResolver` with `linked_by`, and
  `code_context {"query":"buildPayloadRegistry"}` has `mentioned_in`; record both on the PR.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
