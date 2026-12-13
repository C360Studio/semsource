# Inventory questions I02–I06 — answer keys (rel-v1)

**Pins:** semsource `6698e9a071a9`, semengine `08a477cdd891`, semteams `508a215872c5` (`corpus-rel.sh`), the same as
I01's [key](inventory-key.md). Each question's machine-readable key is `inventory-key-I0n.json` beside this file; the
set is [`inventory-rel.json`](../../inventory-rel.json) (version 2002). Every key was written from the pinned trees
(`grep`, gopls v0.20.0 `implementation`/`references` over a `go.work` of the three modules, then each hit read), never
from a SemSource answer. Matching is I01's ([`inventory-grade.jq`](../../inventory-grade.jq)): a code entry is credited
from a grep/gopls location inside its span or a SemSource node, relation or dependent named as its symbol; a doc entry
from a grep line inside its range or a passage under its section. Tests are never graded.

| Question | Seed kind | Scope | Entries |
| --- | --- | --- | --- |
| I02 | Go interface | one repository, code and docs | 7 code, 3 doc |
| I03 | config key | one repository, code and docs | 6 code, 4 doc |
| I04 | wire constant | across repositories (semengine, semteams) | 12 code |
| I05 | Go function | across repositories (semengine, semsource) | 3 code |
| I06 | TypeScript function (not Go) | one repository, TypeScript and Go | 1 TypeScript, 5 Go |

I02, I03 and I06 are the single-repository cross-kind questions (#669's owner decision of 2026-12-10); a summary
reports them apart from I04 and I05.

## I02 — the `SourceHandler` interface

**Question:** which types implement semsource's `SourceHandler` interface (`handler/handler.go`), and which docs and
specs describe it?

| Id | Entry | Span | How it was found |
| --- | --- | --- | --- |
| H1 | `ast.Handler` | `handler/ast/handler.go:48-51` | `gopls implementation handler/handler.go:62:6` |
| H2 | `audio.Handler` | `handler/audio/handler.go:61-71` | the same |
| H3 | `cfgfile.ConfigHandler` | `handler/cfgfile/handler.go:54-57` | the same |
| H4 | `git.Handler` | `handler/git/handler.go:81-104` | the same |
| H5 | `image.Handler` | `handler/image/handler.go:59-70` | the same |
| H6 | `urlhandler.URLHandler` | `handler/url/handler.go:36-43` | the same |
| H7 | `video.Handler` | `handler/video/handler.go:59-71` | the same |
| D1 | `AGENTS.md` Architecture: "All handlers implement `SourceHandler`" and the handler table | `AGENTS.md:64-74` (SemSource § Architecture) | `grep -rnw SourceHandler` over the docs scope |
| D2 | the specification's handler interface, quoted in Go | `docs/spec/semsource-spec-v3.md:265-284` (5.2 Handler Interface) | the same |
| D3 | milestone M1: "Implement `SourceHandler` interface including `Watch()`" | `docs/spec/semsource-spec-v3.md:583-590` (M1 — Repo & Scaffold) | the same |

The trap: `doc.Handler` (`handler/doc/handler.go:21`) says "It implements handler.SourceHandler", and `AGENTS.md` and the
specification list a `DocHandler`, but it has no `Ingest` method (it ingests through `IngestEntityStates`), so it does
not implement the interface and is not an entry. No production code names `SourceHandler` as a type: every
implementation is implicit, so no import edge reaches the implementers. The test type at `handler/handler_test.go:30`
is not graded. Docs scope: `docs/adr`, `docs/spec`, `openspec/specs`, `AGENTS.md`, `README.md`; archived OpenSpec changes
and the agent contracts under `.agents/` are left out. Sections that describe handlers without naming the interface
(the specification's 5.1 and 5.3 tables) are not entries.

## I03 — the `source_roots` config key

**Question:** where is semsource's `source_roots` config key read and enforced, and which ADRs and specs govern it?

| Id | Entry | Span | How it was found |
| --- | --- | --- | --- |
| C1 | `Config.SourceRoots`, the field the key decodes into | `config/config.go:129-135` | `grep -rnw source_roots` over Go |
| C2 | `mcpGatewayComponentConfig` passes it to mcp-gateway as `allowed_roots` (line 739) | `cmd/semsource/run.go:735-758` | `gopls references config/config.go:135:2` |
| C3 | `ingestHandlerConfig` passes it to the HTTP ingest handler as `AllowedRoots` (line 1144) | `cmd/semsource/run.go:1140-1146` | the same |
| C4 | `sourceallow.Enforce`, the containment check, whose refusals name `source_roots` | `internal/sourceallow/sourceallow.go:43-77` | the first grep |
| C5 | `handleAddHTTP` enforces it on an HTTP add (line 73) | `processor/source-manifest/http_sources.go:45-87` | `grep -rn 'sourceallow\.Enforce'` |
| C6 | `addSource` enforces it on the MCP `add_source` tool (line 77) | `processor/mcp-gateway/tools.go:71-98` | the same |
| D1 | spec `source-lifecycle`, Requirement: A path-based registration is confined to the resolved source roots | `openspec/specs/source-lifecycle/spec.md:82-138` | `grep -rnw source_roots` over the docs scope |
| D2 | ADR-0006 status note: the filesystem-root allowlist (`source_roots`) landed with the trust model | `docs/adr/0006-external-service-source-registration.md:16-20` (the ADR's title section) | the same |
| D3 | ADR-0007 §3: filesystem-root allowlisting ships in v1 of the sidecar path | `docs/adr/0007-sidecar-repo-registration-branch-lifecycle.md:64-75` (3. In-place indexing) | README's row cites ADR-0007; read. It never names the key, so grep cannot find it |
| D4 | README's optional top-level fields table, row `source_roots` | `README.md:445` (the table sits under the Git submodules heading) | the docs grep |

Not graded: the carrier fields `IngestHandlerConfig.AllowedRoots` (`processor/source-manifest/ingest.go:50`) and
mcp-gateway's `Config.AllowedRoots` (`processor/mcp-gateway/config.go:30`), and `enforceGitData`, which `Enforce`
calls. Config files that set the key (`configs/mvp.json`, `configs/tiers/*.json`) neither read nor enforce it. Docs
scope is I01's (`docs/adr`, `openspec/specs`, `AGENTS.md`, `README.md`); `runtime-configuration`'s scenario at line 564
names `source_roots` only as a precondition of a git-URL requirement and is left out.

## I04 — the `graph.query.entity` subject

**Question:** which code in semengine, semsource and semteams declares, answers or sends requests on the
`graph.query.entity` subject?

| Id | Repository | Entry | Span | How it was found |
| --- | --- | --- | --- | --- |
| E1 | semengine | `QueryVerbs`: the row declaring `graph.query.entity` for graph-query | `graph/query_verbs.go:115-116` | `grep -rnF graph.query.entity` |
| E2 | semengine | `subscribeQueries`: graph-query subscribes on every graph-query row's subject | `processor/graph-query/query.go:120-140` | read from the `QueryVerbs` callers |
| E3 | semengine | `queryHandlers`: graph-query answers `entity` by forwarding to graph-ingest's `entity` (line 28) | `processor/graph-query/query.go:26-95` | the same |
| E4 | semengine | `handleQueryEntityNATS`, the graph-ingest handler the forward reaches | `processor/graph-ingest/query.go:67-108` | graph-ingest's `queryHandlers` (line 32) |
| E5 | semengine | `rootResolvers`: graph-gateway binds its `entity` field to the graph-query `entity` row | `gateway/graph-gateway/resolve.go:43-61` | read from the `QueryVerbs` callers |
| E6 | semengine | `entity`: graph-gateway's resolver, which sends on the row's subject | `gateway/graph-gateway/resolve.go:99-125` | the same |
| E7 | semteams | `chain.DefaultGraphQueryEntitySubject` | `cmd/semteams/chain/entity_reader.go:42` | the grep |
| E8 | semteams | `NewNATSEntityReader` defaults the reader's subject to it | `cmd/semteams/chain/entity_reader.go:85-90` | `gopls references` on E7 |
| E9 | semteams | `requestEntity` sends on the reader's subject (line 140) | `cmd/semteams/chain/entity_reader.go:130-152` | read |
| E10 | semteams | `chainpause.DefaultGraphQueryEntitySubject`, the mirrored constant | `cmd/semteams/chainpause/decision_handler.go:369` | the grep |
| E11 | semteams | `NewNATSPauseDataReader` defaults the pause reader's subject to it | `cmd/semteams/chainpause/decision_handler.go:375-380` | `gopls references` on E10 |
| E12 | semteams | `ReadPauseData` sends on the pause reader's subject (line 413) | `cmd/semteams/chainpause/decision_handler.go:402-458` | read |

semsource names the subject only in integration notes, so it has no entry. semteams builds on semstreams, not
semengine, so nothing links its constants to semengine's row but the string itself. Only E1, E7 and E10 hold the
literal: every other entry reaches the subject through a table row or a struct field, which grep and `gopls references`
on the constants do not follow. One hop out and not graded: the nine call sites of the two reader constructors
(eight of chain's in `main.go`, `product_tools.go` and `commands/implementspec/command.go`, and chainpause's in `main.go:365`), graph-ingest's own `queryHandlers` row, and the
specs that use `graph.query.entity` as an example (semengine `composition-validation` and `graph-gateway`).

## I05 — `message.NewBaseMessage`

**Question:** what in semengine, semsource and semteams calls semengine's `message.NewBaseMessage`
(`message/base_message.go`)?

| Id | Repository | Entry | Span | How it was found |
| --- | --- | --- | --- | --- |
| F1 | semsource | `Publisher.publishOne` wraps each entity payload (line 552) | `internal/entitypub/publisher.go:547-635` | `gopls references message/base_message.go:86:6` |
| F2 | semsource | `Component.publishPayload` wraps the manifest, status and predicate broadcasts (line 647) | `processor/source-manifest/component.go:643-656` | the same |
| F3 | semengine | the object store's `write` wraps its stored-message notice (line 85) | `storage/objectstore/write.go:69-98` | the same |

The trap: semteams calls a `message.NewBaseMessage` three times (`chainpause/decision_handler.go:340`,
`commands/teamhint/command.go:90`, `scripts/measure-agent-contract-family.go:604`), but its `message` is semstreams'
(`go.mod` requires semstreams, not semengine), so none of them is an entry. A by-name answer that lists them names
another function. Tests are not graded.

## I06 — the UI's `parseSourceManifest` (TypeScript)

**Question:** what in semsource calls the UI's `parseSourceManifest` (`ui/src/lib/contracts/sourceManifest.ts`), and
which Go code advertises, builds and serves the JSON it parses?

| Id | Entry | Span | How it was found |
| --- | --- | --- | --- |
| U1 | `loadInventory`, the UI's inventory loader, which parses the fetched body (line 112) | `ui/src/lib/api/workbench.ts:102-121` | `grep -rnw parseSourceManifest ui/src` |
| U2 | `buildWorkbenchCapabilities` advertises `source_inventory` as `GET /source-manifest/sources` (line 169), the route `loadInventory` resolves | `processor/source-manifest/workbench_capabilities.go:145-218` | `grep -rnw source_inventory` over Go |
| U3 | `handleSources` serves the stored manifest JSON on that route | `processor/source-manifest/component.go:814-827` | `RegisterHTTPHandlers` (line 771), read |
| U4 | `marshalManifest` builds the manifest and stores the JSON `handleSources` serves (line 236) | `processor/source-manifest/component.go:221-239` | the writer of `responseData`, read |
| U5 | `ManifestPayload`, the body's Go shape: `namespace`, `sources`, `timestamp` | `processor/source-manifest/payloads.go:15-19` | `grep -rnF 'json:"namespace"'` |
| U6 | `ManifestSource`, the Go shape of each source entry the parser checks field by field | `processor/source-manifest/config.go:69-90` | `grep -rnF 'json:"index_interval'` |

No language server links the two halves: the TypeScript reaches the Go only through an advertised route string and
JSON field names. The baseline is grep alone (no TypeScript language server is in the pinned toolset). Not graded: the
component that renders the result (`WorkbenchShell.svelte` uses `sourceKey` and the `ManifestSource` type, not the
parser) and `sourceManifest.test.ts`.
