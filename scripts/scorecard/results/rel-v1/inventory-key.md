# Inventory question — answer key (rel-v1)

**Question:** what in semsource and semteams depends on semsource's manifest payload
(`processor/source-manifest/payloads.go`: `ManifestPayload`, `ManifestType`), and which ADRs and specs govern it?

**Pins:** semsource `6698e9a071a9`, semengine `08a477cdd891`, semteams `508a215872c5` (`corpus-rel.sh`).
The machine-readable key is [`inventory-key.json`](inventory-key.json): the same 11 entries, each with its repository,
file and line span or section, which [`inventory-grade.jq`](../../inventory-grade.jq) matches against. It was written
from the pinned trees, never from a SemSource answer. Round 1 of review (PR #634) added D5 and D6, which the first
version had wrongly excluded. A code entry is credited from a grep/gopls location inside its span, or from a SemSource
node, relation or dependent named as its symbol; a doc entry from a grep line inside its range, or a passage under its
section. The band's R03 needs D6 and D5 by name; D4 (AGENTS.md) counts here only.

## Dependents (production code)

| Id | Repository | Entry | Span | How it was found |
| --- | --- | --- | --- | --- |
| K1 | semsource | `marshalManifest` returns and builds the payload | `processor/source-manifest/component.go:221-239` | `grep -rn ManifestPayload` at the pin, then the enclosing `func` |
| K2 | semsource | `publishManifest` publishes it as `ManifestType` | `component.go:243-252` | `grep -rn ManifestType`, enclosing `func` |
| K3 | semsource | `RegisterPayloads` registers its factory (line 18) | `processor/source-manifest/payload_registry.go:11-63` | the same grep |
| K4 | semteams | the copied type `ManifestPayload`: the same struct byte for byte, the same wire type `semsource`/`manifest`/`v1`, built on semstreams' `message` | `cmd/semteams/semsource/payload_manifest.go:12-16` | `grep -rn ManifestPayload` in semteams; `diff` of the two struct bodies |
| K5 | semteams | `RegisterPayloads` registers the copy's factory (line 67) | `cmd/semteams/semsource/payload.go:37-77` | the same grep |

semteams imports nothing from semsource: K4 is a copy of the contract, so no import edge, and no language server, links
it to semsource's type. One hop further out, and not graded: `buildPayloadRegistry` (semsource `cmd/semsource/run.go:378`)
and `registerProductPayloads` (semteams `cmd/semteams/product_tools.go:176`) call the two `RegisterPayloads`.

Tests that reference the type are not graded: semsource `component_test.go` (three `TestManifestPayload_*` and
`TestHandleSources_GET`), `query_integration_test.go`, `broadcast_retry_integration_test.go`,
`cmd/semsource/payload_envelope_test.go`; and semteams `TestProductionPayloadRegistryDecodesProductPayloads`
(`cmd/semteams/payload_registry_test.go:97`). The band's R03 uses that semteams test as its one-call literal, because the
shared name `RegisterPayloads` cannot tell the repositories apart.

## Governing docs (all in semsource)

| Id | Entry | Range | Section (as a passage heading path names it) |
| --- | --- | --- | --- |
| D1 | spec `ingestion-readiness`, Requirement: A full ingest transport stream SHALL NOT stop SemSource from starting (the manifest broadcast's background retry) | `openspec/specs/ingestion-readiness/spec.md:321-358` | the Requirement's title |
| D2 | ADR-0001: `/ws` no longer exports raw `manifest` payloads (line 53) | `docs/adr/0001-websocket-exports-raw-entities.md:51-55` | Negative / Consumer Impact, or the passage that holds it, `… (Amended from Raw GRAPH Stream) § Consequences` (#672: the splitter keeps the two short subsections in their parent's passage) |
| D3 | ADR-0013: the cutover table's `/ws` row lists the `manifest` payload (line 62) | `docs/adr/0013-substrate-cutover-to-semengine.md:52-76` | Consumer contracts: v1.0.0-beta.9 |
| D4 | `AGENTS.md` Architecture: manifest broadcasts on `graph.ingest.*` (line 94); the payload pattern names `processor/source-manifest/payload_registry.go` as its reference (line 112) | `AGENTS.md:57-127` | SemSource § Architecture |
| D5 | spec `advertised-surface-coverage`, Requirement: Published envelopes decode through the bootstrap registry; removing the manifest registration must fail a test | `openspec/specs/advertised-surface-coverage/spec.md:287-296` | the Requirement's title |
| D6 | ADR-0003, amendment of 2026-11-26 (#405): the manifest is built from the configured sources and published once, at Start (`startManifest`); Add and Remove do not touch it | `docs/adr/0003-programmatic-source-add-api.md:240-247` | What is out of scope for v1 |

How they were found: `grep -rli manifest` over each repository's ADRs, specs and `AGENTS.md`, then each hit read. Left
out after reading: the specs whose "manifest" is the next-boot discovery manifest (`source-discovery`) or a status summary
(`semstreams-governance`), ADR-0003's other sections (the superseded add-time republish, lines 233-238, is the text the
amendment D6 corrects), and ADR-0009. semteams' and semengine's ADRs and specs name no manifest payload; semengine's
`message.Payload` contract governs every payload, not this one.
