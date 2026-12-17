# Tasks: drop unread GRAPH broadcasts

## 0. Approval

## 1. Stop publishing (D1, D4)

- [x] 1.1 Remove every publish to `graph.ingest.manifest`, `.status` and `.predicates`, with `broadcast`, `retryBroadcast`,
  the failing conditions, the publish seam and the output ports. The ticker keeps refreshing the served status. Premise:
  `processor/source-manifest/component.go:218`, `:278`, `:291`, `:304`, `:343`, `:446`, `:453`, `:475`, `:524`,
  `ingest.go:279`, `config.go:107-135`, `cmd/semsource/run.go:769-787`. Check: an integration test starts source-manifest,
  drives it through seeding to ready with a subscriber on the three subjects, and sees no message while
  `graph.query.sources`, `.predicates` and `.status` answer; a unit test sees the served timestamp advance on a tick.
- [x] 1.2 Recovery is still logged once per real transition. Premise: `status_recovery_edge_test.go`. Check: those tests
  assert served phases and log lines instead of publications.
- [x] 1.3 Remove the `manifest`, `status` and `predicates` registrations and envelope methods. Premise:
  `payload_registry.go`, `cmd/semsource/payload_envelope_test.go:27-34`. Check: that test covers the entity payload.

## 2. Narrow the stream (D2)

- [x] 2.1 GRAPH declares `graph.ingest.entity` only; the retention comment in `run.go` is true again. Premise:
  `cmd/semsource/run.go:1007-1013`, `:1040-1042`. Check: `TestGraphStreamConfig_PostureAndFixedShape` and
  `TestGraphStreamConfig_SubjectsExplicit_NoRPCOverlap`.
- [x] 2.2 An existing five-subject stream holding unread messages and an unapplied entity is narrowed at boot and the
  entity is applied. Check: a new integration test in `cmd/semsource/graph_stream_integration_test.go`.
- [x] 2.3 Booting into a full stream still works and logs no publish failure from source-manifest. Premise:
  `test/e2e/graph_retention_test.go:390`, `:485-511`. Check: `TestE2E_BootIntoFullGraphStream`.

- [x] 2.4 The generated composition changes with the ports, so its generation goes from 8 to 9. beta.18 is at 7 and `main`
  already at 8, so a release upgrade pays this rewrite of the retained configuration once either way. Check:
  `TestCompositionFingerprintMatchesGeneration`.

## 3. Correct what points at the broadcasts (D3)

- [x] 3.1 The add reply and source handle name `graph.query.status`. Premise: `ingest.go:173`, `http_sources.go:179`. Check: a
  test sends a request to the returned subject and gets the status.
- [x] 3.2 Docs: `AGENTS.md:94`, `docs/integration/m5-consumer-integration.md:43-49`, dated amendments to ADR-0003, comments and
  fixtures that list the five subjects. Historical notes and recorded reports stay as they are.

## 4. Close

- [ ] 4.1 `task verify`, integration and e2e tests, `-race` on source-manifest, targeted mutants.
- [ ] 4.2 Archive this change after the approving review record.

This change touches no gate file.
