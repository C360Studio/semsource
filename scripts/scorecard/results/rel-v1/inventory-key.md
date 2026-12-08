# Inventory question — answer key (rel-v1)

**Question:** what in semsource and semteams depends on semsource's manifest payload
(`processor/source-manifest/payloads.go`: `ManifestPayload`, `ManifestType`), and which ADRs and specs govern it?

**Pins:** semsource `6698e9a071a9`, semengine `08a477cdd891`, semteams `508a215872c5` (`corpus-rel.sh`).
The machine-readable key, with the literals each entry matches, is [`inventory-key.json`](inventory-key.json).
It was written from the pinned trees before any SemSource answer was read.

## Dependents (production code)

| Id | Repository | Entry | How it was found |
| --- | --- | --- | --- |
| K1 | semsource | `marshalManifest`, `processor/source-manifest/component.go:221` | `grep -rn ManifestPayload` at the pin, then the enclosing `func` |
| K2 | semsource | `publishManifest`, `component.go:248` (publishes as `ManifestType`) | `grep -rn ManifestType`, enclosing `func` |
| K3 | semsource | `RegisterPayloads`, `processor/source-manifest/payload_registry.go:18` (factory) | the same grep |
| K4 | semteams | the copied type `ManifestPayload`, `cmd/semteams/semsource/payload_manifest.go:12`: the same struct byte for byte and the same wire type `semsource`/`manifest`/`v1`, built on semstreams' `message` | `grep -rn ManifestPayload` in semteams; `diff` of the two struct bodies |
| K5 | semteams | `RegisterPayloads`, `cmd/semteams/semsource/payload.go:67` (the copy's factory) | the same grep |

semteams imports nothing from semsource: K4 is a copy of the contract, so no import edge, and no language server, links
it to semsource's type. One hop further out, and not graded: `buildPayloadRegistry` (semsource `cmd/semsource/run.go:378`)
and `registerProductPayloads` (semteams `cmd/semteams/product_tools.go:176`) call the two `RegisterPayloads`.

Tests that reference the type are not graded either: semsource `component_test.go` (three `TestManifestPayload_*` and two
more), `query_integration_test.go`, `broadcast_retry_integration_test.go`, `cmd/semsource/payload_envelope_test.go`; and
semteams `TestProductionPayloadRegistryDecodesProductPayloads` (`cmd/semteams/payload_registry_test.go:97`). The band's R03
uses that semteams test as its one-call literal, because the shared name `RegisterPayloads` cannot tell the repositories
apart.

## Governing docs

| Id | Repository | Entry | How it was found |
| --- | --- | --- | --- |
| D1 | semsource | `openspec/specs/ingestion-readiness/spec.md`, Requirement: A full ingest transport stream SHALL NOT stop SemSource from starting (the manifest broadcast's background retry) | `grep -rli manifest` over specs and ADRs, then read each hit |
| D2 | semsource | ADR-0001 (`docs/adr/0001-websocket-exports-raw-entities.md`): `/ws` no longer exports raw `manifest` payloads | the same |
| D3 | semsource | ADR-0013 (`docs/adr/0013-substrate-cutover-to-semengine.md`): the cutover table's `/ws` row lists the `manifest` payload | the same |
| D4 | semsource | `AGENTS.md`: the payload pattern names `processor/source-manifest/payload_registry.go` as its reference, and the manifest broadcast on `graph.ingest.*` | the same, over `AGENTS.md` |

Read and left out: ADR-0003 (it governs source-manifest's add/remove API and status, not the manifest payload) and the
other specs whose "manifest" is the next-boot discovery manifest or a status summary. semteams' and semengine's ADRs and
specs name no manifest payload. semengine's `message.Payload` contract governs every payload, not this one.
