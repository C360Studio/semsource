# One-shot sources get K's relationship links — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval. Owner (or judge) approves `proposal.md`, `design.md` and the
  spec deltas.

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 Two frozen Go paths in one component and in two components, both walks started before either view
  installs: after both seeds the consumer's call targets the peer's admitted ID and the earlier `external:` target is
  reconciled away. Test: `TestFrozenPathRelinksAfterPeerView`.
- [ ] 1.2 Guard: a frozen relink whose checkout gained, lost or changed a file publishes nothing and keeps its view.
  Test: `TestFrozenRelinkRefusesChangedCheckout`.
- [ ] 1.3 Guard: a watched or swept component ignores the notification; a re-install of an existing registration
  raises no generation. Test: `TestPeerGenerationOnlyOnNewRegistration`.
- [ ] 1.4 The spawned `add_source` config with `watch: false` reaches the same relink (spawned config path).
- [ ] 1.5 Supersession: a links-only request marks and clears nothing in a scope holding a missing path and a
  marked entity, and links a passage. Test: `TestLinksOnlyPassMarksNothing`.
- [ ] 1.6 Supersession: a links-only request with `systems`, `root_path`, `absent`, `owner` or `deleted` is refused;
  identical waiting ones merge.
- [ ] 1.7 Supersession: a links-only pass behind the index is re-queued and succeeds once the index catches up;
  it gives up after the bound; Stop drops a scheduled re-push (fake clock, no sleeps).
- [ ] 1.8 A frozen ast-source and a frozen doc-source each send one links-only request after their seed settles; a
  watched one sends none at seed end.
- [ ] 1.9 The Go function and method note ends with the D3 sentence (exact-JSON oracle in code-context and the MCP
  projection).

## 2. Implementation

- [ ] 2.1 Registry generation, notification and per-path recorded generation (design D1).
- [ ] 2.2 Frozen relink worker and the seed-end check, with the snapshot guard (D1, D2).
- [ ] 2.3 Note sentence (D3).
- [ ] 2.4 `LinksOnly` request field, validation, links-only attempt (D4).
- [ ] 2.5 Re-queue while the index is behind (D5).
- [ ] 2.6 Post-seed links-only trigger in ast-source and doc-source (D4).

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/ast-source/...
  ./processor/doc-source/... ./processor/supersession/... ./processor/code-context/... ./processor/mcp-gateway/...`,
  `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of the generation check, the snapshot guard and the links-only
  scope are each caught.
- [ ] 3.3 Live on the mini in an isolated compose project with the #657 one-shot `rel.json` (never the `dogfood-*`
  stack): `code_impact {"query":"NewBodyResolver","limit":100}` lists `buildBodyResolver` with `linked_by`, and
  `code_context {"query":"buildPayloadRegistry"}` has `mentioned_in`; record both on the PR.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
