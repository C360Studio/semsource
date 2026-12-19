# Every step of the beta.19 sets, checked for names supplied by hand (#814)

Generated; do not edit. The rule and its terms are at the top of [`supplied-names.py`](../supplied-names.py), the
conclusions in [`SUMMARY-supplied-names-beta19.md`](SUMMARY-supplied-names-beta19.md). A step number counts within its
way. A long command is cut at "…"; the result files hold it whole. `grep-gopls` is the baseline way, which on OSH is
`grep` plus a Java language server.

## beta19-rel-t0-set2006-inventory

### I01

> What in semsource and semteams depends on semsource's manifest payload (processor/source-manifest/payloads.go: ManifestPayload, ManifestType), and which ADRs and specs govern it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `(cd github-com-c360studio-semsource && "gopls" references processor/source-manifest/payloads.go:15:6) \| sed "s\|^<corpus>/\|\|"` | `ManifestPayload`: the question | yes | – |
| grep-gopls | 2 | `(cd github-com-c360studio-semsource && "gopls" references processor/source-manifest/payloads.go:11:5) \| sed "s\|^<corpus>/\|\|"` | `ManifestType`: the question | yes | – |
| grep-gopls | 3 | `grep -rnw --include='*.go' ManifestPayload github-com-c360studio-semengine github-com-c360studio-semteams` | `ManifestPayload`: the question | yes | – |
| grep-gopls | 4 | `grep -rniE --include='*.md' 'manifest' github-com-c360studio-semsource/docs/adr github-com-c360studio-semsource/openspec/specs github-com-c360studio-semsource/AGENTS.md g…` | `manifest`: the question | yes | – |
| semsource | 1 | `code_impact {"query":"ManifestPayload"}` | `ManifestPayload`: the question | yes | – |
| semsource | 2 | `code_context {"query":"ManifestPayload"}` | `ManifestPayload`: the question | yes | – |
| semsource | 3 | `doc_context {"query":"which ADRs and specs govern the semsource manifest payload and its broadcast","limit":40}` | `ADRs`: the question | yes | the its broadcast |
| semsource | 4 | `code_impact {"query":"ManifestType"}` | `ManifestType`: the question | yes | – |
| semsource | 5 | `code_context {"query":"ManifestType"}` | `ManifestType`: the question | yes | – |
| semsource | 6 | `doc_context {"query":"which ADRs decide when the semsource source manifest is published","limit":40}` | `ADRs`: the question | yes | decide when the is published |

### I02

> Which types implement semsource's SourceHandler interface (handler/handler.go), and which docs and specs describe it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `(cd github-com-c360studio-semsource && "gopls" implementation handler/handler.go:62:6) \| sed "s\|^<corpus>/\|\|"` | `SourceHandler`: the question | yes | – |
| grep-gopls | 2 | `grep -rnw --include='*.md' SourceHandler github-com-c360studio-semsource/docs/adr github-com-c360studio-semsource/docs/spec github-com-c360studio-semsource/openspec/specs…` | `SourceHandler`: the question | yes | – |
| semsource | 1 | `code_impact {"query":"SourceHandler"}` | `SourceHandler`: the question | yes | – |
| semsource | 2 | `code_context {"query":"SourceHandler"}` | `SourceHandler`: the question | yes | – |
| semsource | 3 | `doc_context {"query":"which docs and specs describe semsource's SourceHandler interface and the handlers that implement it","limit":40}` | `SourceHandler`: the question | yes | the handlers that |

### I03

> Where is semsource's source_roots config key read and enforced, and which ADRs and specs govern it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnw --include='*.go' source_roots github-com-c360studio-semsource` | `source_roots`: the question | yes | – |
| grep-gopls | 2 | `(cd github-com-c360studio-semsource && "gopls" references config/config.go:135:2) \| sed "s\|^<corpus>/\|\|"` | `SourceRoots`: step 1, `ub-com-c360studio-semsource/config/config.go:135: SourceRoots []string json:"source_roots,` | yes | – |
| grep-gopls | 3 | `grep -rn --include='*.go' 'sourceallow\.Enforce' github-com-c360studio-semsource` | `sourceallow`: step 1, `github-com-c360studio-semsource/internal/sourceallow/sourceallow_test.go:40: outsi`; `Enforce`: **supplied by hand** | **no** | – |
| grep-gopls | 4 | `grep -rnw --include='*.md' source_roots github-com-c360studio-semsource/docs/adr github-com-c360studio-semsource/openspec/specs github-com-c360studio-semsource/AGENTS.md …` | `source_roots`: the question | yes | – |
| semsource | 1 | `code_context {"query":"source_roots"}` | `source_roots`: the question | yes | – |
| semsource | 2 | `code_impact {"query":"SourceRoots"}` | `SourceRoots`: **supplied by hand** | **no** | – |
| semsource | 3 | `doc_context {"query":"which ADRs and specs govern the source_roots allowlist for path-based source registration","limit":40}` | `ADRs`: the question; `source_roots`: the question | yes | the allowlist for path based source registration |
| semsource | 4 | `code_impact {"query":"Enforce"}` | `Enforce`: **supplied by hand** | **no** | – |

### I04

> Which code in semengine, semsource and semteams declares, answers or sends requests on the graph.query.entity subject?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnF --include='*.go' 'graph.query.entity' github-com-c360studio-semengine github-com-c360studio-semsource github-com-c360studio-semteams` | `graph`: the question; `query`: the question; `entity`: the question | yes | – |
| grep-gopls | 2 | `(cd github-com-c360studio-semteams && "gopls" references cmd/semteams/chain/entity_reader.go:42:7) \| sed "s\|^<corpus>/\|\|"` | `DefaultGraphQueryEntitySubject`: step 1, `semteams/chainpause/decision_handler.go:369:const DefaultGraphQueryEntitySubject = "graph.query.entity"` | yes | – |
| grep-gopls | 3 | `(cd github-com-c360studio-semteams && "gopls" references cmd/semteams/chainpause/decision_handler.go:369:7) \| sed "s\|^<corpus>/\|\|"` | `DefaultGraphQueryEntitySubject`: step 1, `semteams/chainpause/decision_handler.go:369:const DefaultGraphQueryEntitySubject = "graph.query.entity"` | yes | – |
| semsource | 1 | `code_search {"query":"graph.query.entity"}` | `graph`: the question; `query`: the question; `entity`: the question | yes | – |
| semsource | 2 | `code_impact {"query":"DefaultGraphQueryEntitySubject"}` | `DefaultGraphQueryEntitySubject`: step 1, `.golang.const.cmd-semteams-chain-entity_reader-go-DefaultGraphQueryEntitySubject` | yes | – |

### I05

> What in semengine, semsource and semteams calls semengine's message.NewBaseMessage (message/base_message.go)?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `(cd github-com-c360studio-semengine && "gopls" references message/base_message.go:86:6) \| sed "s\|^<corpus>/\|\|"` | `NewBaseMessage`: the question | yes | – |
| grep-gopls | 2 | `grep -rnw --include='*.go' NewBaseMessage github-com-c360studio-semsource github-com-c360studio-semteams` | `NewBaseMessage`: the question | yes | – |
| semsource | 1 | `code_impact {"query":"NewBaseMessage"}` | `NewBaseMessage`: the question | yes | – |
| semsource | 2 | `code_context {"query":"NewBaseMessage"}` | `NewBaseMessage`: the question | yes | – |

### I06

> What in semsource calls the UI's parseSourceManifest (ui/src/lib/contracts/sourceManifest.ts), and which Go code advertises, builds and serves the JSON it parses?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnw parseSourceManifest github-com-c360studio-semsource/ui/src` | `parseSourceManifest`: the question | yes | – |
| grep-gopls | 2 | `grep -rnw --include='*.go' source_inventory github-com-c360studio-semsource` | `source_inventory`: **supplied by hand** | **no** | – |
| grep-gopls | 3 | `grep -rnF --include='*.go' 'json:"namespace"' github-com-c360studio-semsource` | `json`: the question; `namespace`: step 1, `ceManifest.test.ts:66: parseSourceManifest({ namespace: "acme", timestamp: "now", so` | yes | – |
| grep-gopls | 4 | `grep -rnF --include='*.go' 'json:"index_interval' github-com-c360studio-semsource` | `json`: the question; `index_interval`: **supplied by hand** | **no** | – |
| semsource | 1 | `code_impact {"query":"parseSourceManifest"}` | `parseSourceManifest`: the question | yes | – |
| semsource | 2 | `code_context {"query":"parseSourceManifest"}` | `parseSourceManifest`: the question | yes | – |
| semsource | 3 | `code_search {"query":"source_inventory"}` | `source_inventory`: **supplied by hand** | **no** | – |
| semsource | 4 | `code_search {"query":"json:\"namespace\"","limit":50}` | `json`: the question; `namespace`: step 1, `typeof item.namespace !== "string" \|\|` | yes | – |
| semsource | 5 | `code_search {"query":"json:\"index_interval\""}` | `json`: the question; `index_interval`: step 1, `"index_interval",` | yes | – |

### I07

> What in semteams' UI (ui/src) reads GET /graph/triples, which semengine Go code registers, validates and answers that route, and which semengine spec governs it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnF --include='*.ts' --include='*.svelte' --exclude='*.test.ts' '/graph/triples' github-com-c360studio-semteams/ui/src` | `graph`: the question; `triples`: the question | yes | – |
| grep-gopls | 2 | `grep -rnw --include='*.ts' --include='*.svelte' --exclude='*.test.ts' getTriples github-com-c360studio-semteams/ui/src` | `getTriples`: **supplied by hand** | **no** | – |
| grep-gopls | 3 | `grep -rnF --include='*.go' --exclude='*_test.go' '/graph/triples' github-com-c360studio-semengine` | `graph`: the question; `triples`: the question | yes | – |
| grep-gopls | 4 | `(cd github-com-c360studio-semengine && "gopls" references service/graph_triples_http.go:124:19) \| sed "s\|^<corpus>/\|\|"` | `handleGraphTriples`: step 3, `r_http.go:239: mux.HandleFunc("/graph/triples", m.handleGraphTriples)` | yes | – |
| grep-gopls | 5 | `(cd github-com-c360studio-semengine && "gopls" references service/graph_triples_http.go:158:6) \| sed "s\|^<corpus>/\|\|"` | `serveGraphTriples`: step 3, `io-semengine/service/graph_triples_http.go:141:// serveGraphTriples answers GET /graph/triples wi` | yes | – |
| grep-gopls | 6 | `grep -rnF --include='*.md' '/graph/triples' github-com-c360studio-semengine/docs/adr github-com-c360studio-semengine/openspec/specs` | `graph`: the question; `triples`: the question | yes | – |
| semsource | 1 | `code_search {"query":"/graph/triples","limit":50}` | `graph`: the question; `triples`: the question | yes | – |
| semsource | 2 | `code_impact {"query":"getTriples"}` | `getTriples`: **supplied by hand** | **no** | – |
| semsource | 3 | `code_context {"query":"getTriples"}` | `getTriples`: **supplied by hand** | **no** | – |
| semsource | 4 | `code_impact {"query":"handleGraphTriples"}` | `handleGraphTriples`: **supplied by hand** | **no** | – |
| semsource | 5 | `code_context {"query":"serveGraphTriples"}` | `serveGraphTriples`: **supplied by hand** | **no** | – |
| semsource | 6 | `doc_context {"query":"which semengine spec governs GET /graph/triples","limit":40}` | `GET`: the question; `graph`: the question; `triples`: the question | yes | – |

### I08

> In semteams, which Go code declares, writes and checks the agent.run.approval-pending run marker, which UI code reads it, and which ADR decides it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnF --include='*.go' --exclude='*_test.go' 'agent.run.approval-pending' github-com-c360studio-semteams/cmd` | `agent`: the question; `run`: the question; `approval`: the question; `pending`: the question | yes | – |
| grep-gopls | 2 | `grep -rnF --include='*.ts' --include='*.svelte' --exclude='*.test.ts' 'agent.run.approval-pending' github-com-c360studio-semteams/ui/src` | `agent`: the question; `run`: the question; `approval`: the question; `pending`: the question | yes | – |
| grep-gopls | 3 | `(cd github-com-c360studio-semteams && "gopls" references cmd/semteams/approvalpause/pauser.go:18:2) \| sed "s\|^<corpus>/\|\|"` | `MarkerApprovalPending`: step 1, `semteams/cmd/semteams/approvalpause/pauser.go:18: MarkerApprovalPending = "agent.run.approval-pending` | yes | – |
| grep-gopls | 4 | `grep -rnF --include='*.md' 'agent.run.approval-pending' github-com-c360studio-semteams/docs/adr github-com-c360studio-semteams/openspec/specs github-com-c360studio-semtea…` | `agent`: the question; `run`: the question; `approval`: the question; `pending`: the question | yes | – |
| semsource | 1 | `code_search {"query":"agent.run.approval-pending","limit":50}` | `agent`: the question; `run`: the question; `approval`: the question; `pending`: the question | yes | – |
| semsource | 2 | `code_impact {"query":"MarkerApprovalPending"}` | `MarkerApprovalPending`: step 1, `golang.const.cmd-semteams-approvalpause-pauser-go-MarkerApprovalPending` | yes | – |
| semsource | 3 | `code_context {"query":"MarkerApprovalPending"}` | `MarkerApprovalPending`: step 1, `golang.const.cmd-semteams-approvalpause-pauser-go-MarkerApprovalPending` | yes | – |
| semsource | 4 | `doc_context {"query":"which semteams ADR decides the agent.run.approval-pending run marker","limit":40}` | `ADR`: the question; `agent`: the question; `run`: the question; `approval`: the question | yes | – |

| Question | Way | Published | Without supplied names | Entries lost | Wrong assertions | Steps kept | Bytes |
|---|---|---|---|---|---|---|---|
| I01 | grep-gopls | 11/11 | 11/11 | – | 0 | 4 of 4 | 33,363 |
| I01 | semsource | 11/11 | 11/11 | – | 0 | 6 of 6 | 53,482 |
| I02 | grep-gopls | 10/10 | 10/10 | – | 0 | 2 of 2 | 904 |
| I02 | semsource | 9/10 | 9/10 | – | 0 | 3 of 3 | 23,490 |
| I03 | grep-gopls | 9/10 | 7/10 | C5 C6 | 0 | 3 of 4 | 6,678 |
| I03 | semsource | 10/10 | 4/10 | C1 C2 C3 C4 C5 C6 | 0 | 2 of 4 | 18,232 |
| I04 | grep-gopls | 6/12 | 6/12 | – | 0 | 3 of 3 | 10,163 |
| I04 | semsource | 5/12 | 5/12 | – | 0 | 2 of 2 | 12,233 |
| I05 | grep-gopls | 3/3 | 3/3 | – | 0 | 2 of 2 | 7,460 |
| I05 | semsource | 3/3 | 3/3 | – | 0 | 2 of 2 | 13,463 |
| I06 | grep-gopls | 4/6 | 2/6 | U2 U6 | 0 | 2 of 4 | 3,159 |
| I06 | semsource | 4/6 | 3/6 | U2 | 0 | 4 of 5 | 11,626 |
| I07 | grep-gopls | 11/13 | 7/13 | T2 T3 T4 T5 | 0 | 5 of 6 | 6,574 |
| I07 | semsource | 10/13 | 2/13 | T1 T2 T3 T4 T5 G2 G3 G4 | 0 | 2 of 6 | 21,548 |
| I08 | grep-gopls | 9/9 | 9/9 | – | 0 | 4 of 4 | 2,633 |
| I08 | semsource | 7/9 | 7/9 | – | 0 | 4 of 4 | 29,535 |
| **All** | grep-gopls | 63/74; whole: 4 of 8 | 55/74; whole: 4 of 8 | 8 | 0 | 25 of 29 | 70,934 |
| **All** | semsource | 59/74; whole: 3 of 8 | 44/74; whole: 2 of 8 | 15 | 0 | 25 of 32 | 183,609 |

## beta19-rel-t1-set2006-inventory

### I01

> What in semsource and semteams depends on semsource's manifest payload (processor/source-manifest/payloads.go: ManifestPayload, ManifestType), and which ADRs and specs govern it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `(cd github-com-c360studio-semsource && "gopls" references processor/source-manifest/payloads.go:15:6) \| sed "s\|^<corpus>/\|\|"` | `ManifestPayload`: the question | yes | – |
| grep-gopls | 2 | `(cd github-com-c360studio-semsource && "gopls" references processor/source-manifest/payloads.go:11:5) \| sed "s\|^<corpus>/\|\|"` | `ManifestType`: the question | yes | – |
| grep-gopls | 3 | `grep -rnw --include='*.go' ManifestPayload github-com-c360studio-semengine github-com-c360studio-semteams` | `ManifestPayload`: the question | yes | – |
| grep-gopls | 4 | `grep -rniE --include='*.md' 'manifest' github-com-c360studio-semsource/docs/adr github-com-c360studio-semsource/openspec/specs github-com-c360studio-semsource/AGENTS.md g…` | `manifest`: the question | yes | – |
| semsource | 1 | `code_impact {"query":"ManifestPayload"}` | `ManifestPayload`: the question | yes | – |
| semsource | 2 | `code_context {"query":"ManifestPayload"}` | `ManifestPayload`: the question | yes | – |
| semsource | 3 | `doc_context {"query":"which ADRs and specs govern the semsource manifest payload and its broadcast","limit":40}` | `ADRs`: the question | yes | the its broadcast |
| semsource | 4 | `code_impact {"query":"ManifestType"}` | `ManifestType`: the question | yes | – |
| semsource | 5 | `code_context {"query":"ManifestType"}` | `ManifestType`: the question | yes | – |
| semsource | 6 | `doc_context {"query":"which ADRs decide when the semsource source manifest is published","limit":40}` | `ADRs`: the question | yes | decide when the is published |

### I02

> Which types implement semsource's SourceHandler interface (handler/handler.go), and which docs and specs describe it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `(cd github-com-c360studio-semsource && "gopls" implementation handler/handler.go:62:6) \| sed "s\|^<corpus>/\|\|"` | `SourceHandler`: the question | yes | – |
| grep-gopls | 2 | `grep -rnw --include='*.md' SourceHandler github-com-c360studio-semsource/docs/adr github-com-c360studio-semsource/docs/spec github-com-c360studio-semsource/openspec/specs…` | `SourceHandler`: the question | yes | – |
| semsource | 1 | `code_impact {"query":"SourceHandler"}` | `SourceHandler`: the question | yes | – |
| semsource | 2 | `code_context {"query":"SourceHandler"}` | `SourceHandler`: the question | yes | – |
| semsource | 3 | `doc_context {"query":"which docs and specs describe semsource's SourceHandler interface and the handlers that implement it","limit":40}` | `SourceHandler`: the question | yes | the handlers that |

### I03

> Where is semsource's source_roots config key read and enforced, and which ADRs and specs govern it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnw --include='*.go' source_roots github-com-c360studio-semsource` | `source_roots`: the question | yes | – |
| grep-gopls | 2 | `(cd github-com-c360studio-semsource && "gopls" references config/config.go:135:2) \| sed "s\|^<corpus>/\|\|"` | `SourceRoots`: step 1, `ub-com-c360studio-semsource/config/config.go:135: SourceRoots []string json:"source_roots,` | yes | – |
| grep-gopls | 3 | `grep -rn --include='*.go' 'sourceallow\.Enforce' github-com-c360studio-semsource` | `sourceallow`: step 1, `github-com-c360studio-semsource/internal/sourceallow/sourceallow_test.go:40: outsi`; `Enforce`: **supplied by hand** | **no** | – |
| grep-gopls | 4 | `grep -rnw --include='*.md' source_roots github-com-c360studio-semsource/docs/adr github-com-c360studio-semsource/openspec/specs github-com-c360studio-semsource/AGENTS.md …` | `source_roots`: the question | yes | – |
| semsource | 1 | `code_context {"query":"source_roots"}` | `source_roots`: the question | yes | – |
| semsource | 2 | `code_impact {"query":"SourceRoots"}` | `SourceRoots`: **supplied by hand** | **no** | – |
| semsource | 3 | `doc_context {"query":"which ADRs and specs govern the source_roots allowlist for path-based source registration","limit":40}` | `ADRs`: the question; `source_roots`: the question | yes | the allowlist for path based source registration |
| semsource | 4 | `code_impact {"query":"Enforce"}` | `Enforce`: **supplied by hand** | **no** | – |

### I04

> Which code in semengine, semsource and semteams declares, answers or sends requests on the graph.query.entity subject?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnF --include='*.go' 'graph.query.entity' github-com-c360studio-semengine github-com-c360studio-semsource github-com-c360studio-semteams` | `graph`: the question; `query`: the question; `entity`: the question | yes | – |
| grep-gopls | 2 | `(cd github-com-c360studio-semteams && "gopls" references cmd/semteams/chain/entity_reader.go:42:7) \| sed "s\|^<corpus>/\|\|"` | `DefaultGraphQueryEntitySubject`: step 1, `semteams/chainpause/decision_handler.go:369:const DefaultGraphQueryEntitySubject = "graph.query.entity"` | yes | – |
| grep-gopls | 3 | `(cd github-com-c360studio-semteams && "gopls" references cmd/semteams/chainpause/decision_handler.go:369:7) \| sed "s\|^<corpus>/\|\|"` | `DefaultGraphQueryEntitySubject`: step 1, `semteams/chainpause/decision_handler.go:369:const DefaultGraphQueryEntitySubject = "graph.query.entity"` | yes | – |
| semsource | 1 | `code_search {"query":"graph.query.entity"}` | `graph`: the question; `query`: the question; `entity`: the question | yes | – |
| semsource | 2 | `code_impact {"query":"DefaultGraphQueryEntitySubject"}` | `DefaultGraphQueryEntitySubject`: step 1, `.golang.const.cmd-semteams-chain-entity_reader-go-DefaultGraphQueryEntitySubject` | yes | – |

### I05

> What in semengine, semsource and semteams calls semengine's message.NewBaseMessage (message/base_message.go)?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `(cd github-com-c360studio-semengine && "gopls" references message/base_message.go:86:6) \| sed "s\|^<corpus>/\|\|"` | `NewBaseMessage`: the question | yes | – |
| grep-gopls | 2 | `grep -rnw --include='*.go' NewBaseMessage github-com-c360studio-semsource github-com-c360studio-semteams` | `NewBaseMessage`: the question | yes | – |
| semsource | 1 | `code_impact {"query":"NewBaseMessage"}` | `NewBaseMessage`: the question | yes | – |
| semsource | 2 | `code_context {"query":"NewBaseMessage"}` | `NewBaseMessage`: the question | yes | – |

### I06

> What in semsource calls the UI's parseSourceManifest (ui/src/lib/contracts/sourceManifest.ts), and which Go code advertises, builds and serves the JSON it parses?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnw parseSourceManifest github-com-c360studio-semsource/ui/src` | `parseSourceManifest`: the question | yes | – |
| grep-gopls | 2 | `grep -rnw --include='*.go' source_inventory github-com-c360studio-semsource` | `source_inventory`: **supplied by hand** | **no** | – |
| grep-gopls | 3 | `grep -rnF --include='*.go' 'json:"namespace"' github-com-c360studio-semsource` | `json`: the question; `namespace`: step 1, `ceManifest.test.ts:66: parseSourceManifest({ namespace: "acme", timestamp: "now", so` | yes | – |
| grep-gopls | 4 | `grep -rnF --include='*.go' 'json:"index_interval' github-com-c360studio-semsource` | `json`: the question; `index_interval`: **supplied by hand** | **no** | – |
| semsource | 1 | `code_impact {"query":"parseSourceManifest"}` | `parseSourceManifest`: the question | yes | – |
| semsource | 2 | `code_context {"query":"parseSourceManifest"}` | `parseSourceManifest`: the question | yes | – |
| semsource | 3 | `code_search {"query":"source_inventory"}` | `source_inventory`: **supplied by hand** | **no** | – |
| semsource | 4 | `code_search {"query":"json:\"namespace\"","limit":50}` | `json`: the question; `namespace`: step 1, `typeof item.namespace !== "string" \|\|` | yes | – |
| semsource | 5 | `code_search {"query":"json:\"index_interval\""}` | `json`: the question; `index_interval`: step 1, `"index_interval",` | yes | – |

### I07

> What in semteams' UI (ui/src) reads GET /graph/triples, which semengine Go code registers, validates and answers that route, and which semengine spec governs it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnF --include='*.ts' --include='*.svelte' --exclude='*.test.ts' '/graph/triples' github-com-c360studio-semteams/ui/src` | `graph`: the question; `triples`: the question | yes | – |
| grep-gopls | 2 | `grep -rnw --include='*.ts' --include='*.svelte' --exclude='*.test.ts' getTriples github-com-c360studio-semteams/ui/src` | `getTriples`: **supplied by hand** | **no** | – |
| grep-gopls | 3 | `grep -rnF --include='*.go' --exclude='*_test.go' '/graph/triples' github-com-c360studio-semengine` | `graph`: the question; `triples`: the question | yes | – |
| grep-gopls | 4 | `(cd github-com-c360studio-semengine && "gopls" references service/graph_triples_http.go:124:19) \| sed "s\|^<corpus>/\|\|"` | `handleGraphTriples`: step 3, `r_http.go:239: mux.HandleFunc("/graph/triples", m.handleGraphTriples)` | yes | – |
| grep-gopls | 5 | `(cd github-com-c360studio-semengine && "gopls" references service/graph_triples_http.go:158:6) \| sed "s\|^<corpus>/\|\|"` | `serveGraphTriples`: step 3, `io-semengine/service/graph_triples_http.go:141:// serveGraphTriples answers GET /graph/triples wi` | yes | – |
| grep-gopls | 6 | `grep -rnF --include='*.md' '/graph/triples' github-com-c360studio-semengine/docs/adr github-com-c360studio-semengine/openspec/specs` | `graph`: the question; `triples`: the question | yes | – |
| semsource | 1 | `code_search {"query":"/graph/triples","limit":50}` | `graph`: the question; `triples`: the question | yes | – |
| semsource | 2 | `code_impact {"query":"getTriples"}` | `getTriples`: **supplied by hand** | **no** | – |
| semsource | 3 | `code_context {"query":"getTriples"}` | `getTriples`: **supplied by hand** | **no** | – |
| semsource | 4 | `code_impact {"query":"handleGraphTriples"}` | `handleGraphTriples`: **supplied by hand** | **no** | – |
| semsource | 5 | `code_context {"query":"serveGraphTriples"}` | `serveGraphTriples`: **supplied by hand** | **no** | – |
| semsource | 6 | `doc_context {"query":"which semengine spec governs GET /graph/triples","limit":40}` | `GET`: the question; `graph`: the question; `triples`: the question | yes | – |

### I08

> In semteams, which Go code declares, writes and checks the agent.run.approval-pending run marker, which UI code reads it, and which ADR decides it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnF --include='*.go' --exclude='*_test.go' 'agent.run.approval-pending' github-com-c360studio-semteams/cmd` | `agent`: the question; `run`: the question; `approval`: the question; `pending`: the question | yes | – |
| grep-gopls | 2 | `grep -rnF --include='*.ts' --include='*.svelte' --exclude='*.test.ts' 'agent.run.approval-pending' github-com-c360studio-semteams/ui/src` | `agent`: the question; `run`: the question; `approval`: the question; `pending`: the question | yes | – |
| grep-gopls | 3 | `(cd github-com-c360studio-semteams && "gopls" references cmd/semteams/approvalpause/pauser.go:18:2) \| sed "s\|^<corpus>/\|\|"` | `MarkerApprovalPending`: step 1, `semteams/cmd/semteams/approvalpause/pauser.go:18: MarkerApprovalPending = "agent.run.approval-pending` | yes | – |
| grep-gopls | 4 | `grep -rnF --include='*.md' 'agent.run.approval-pending' github-com-c360studio-semteams/docs/adr github-com-c360studio-semteams/openspec/specs github-com-c360studio-semtea…` | `agent`: the question; `run`: the question; `approval`: the question; `pending`: the question | yes | – |
| semsource | 1 | `code_search {"query":"agent.run.approval-pending","limit":50}` | `agent`: the question; `run`: the question; `approval`: the question; `pending`: the question | yes | – |
| semsource | 2 | `code_impact {"query":"MarkerApprovalPending"}` | `MarkerApprovalPending`: step 1, `golang.const.cmd-semteams-approvalpause-pauser-go-MarkerApprovalPending` | yes | – |
| semsource | 3 | `code_context {"query":"MarkerApprovalPending"}` | `MarkerApprovalPending`: step 1, `golang.const.cmd-semteams-approvalpause-pauser-go-MarkerApprovalPending` | yes | – |
| semsource | 4 | `doc_context {"query":"which semteams ADR decides the agent.run.approval-pending run marker","limit":40}` | `ADR`: the question; `agent`: the question; `run`: the question; `approval`: the question | yes | – |

| Question | Way | Published | Without supplied names | Entries lost | Wrong assertions | Steps kept | Bytes |
|---|---|---|---|---|---|---|---|
| I01 | grep-gopls | 11/11 | 11/11 | – | 0 | 4 of 4 | 33,363 |
| I01 | semsource | 10/11 | 10/11 | – | 0 | 6 of 6 | 49,688 |
| I02 | grep-gopls | 10/10 | 10/10 | – | 0 | 2 of 2 | 904 |
| I02 | semsource | 10/10 | 10/10 | – | 0 | 3 of 3 | 21,526 |
| I03 | grep-gopls | 9/10 | 7/10 | C5 C6 | 0 | 3 of 4 | 6,678 |
| I03 | semsource | 10/10 | 4/10 | C1 C2 C3 C4 C5 C6 | 0 | 2 of 4 | 18,161 |
| I04 | grep-gopls | 6/12 | 6/12 | – | 0 | 3 of 3 | 10,163 |
| I04 | semsource | 5/12 | 5/12 | – | 0 | 2 of 2 | 12,233 |
| I05 | grep-gopls | 3/3 | 3/3 | – | 0 | 2 of 2 | 7,460 |
| I05 | semsource | 3/3 | 3/3 | – | 0 | 2 of 2 | 13,463 |
| I06 | grep-gopls | 4/6 | 2/6 | U2 U6 | 0 | 2 of 4 | 3,159 |
| I06 | semsource | 4/6 | 3/6 | U2 | 0 | 4 of 5 | 11,626 |
| I07 | grep-gopls | 11/13 | 7/13 | T2 T3 T4 T5 | 0 | 5 of 6 | 6,574 |
| I07 | semsource | 10/13 | 2/13 | T1 T2 T3 T4 T5 G2 G3 G4 | 0 | 2 of 6 | 19,158 |
| I08 | grep-gopls | 9/9 | 9/9 | – | 0 | 4 of 4 | 2,633 |
| I08 | semsource | 6/9 | 6/9 | – | 0 | 4 of 4 | 30,479 |
| **All** | grep-gopls | 63/74; whole: 4 of 8 | 55/74; whole: 4 of 8 | 8 | 0 | 25 of 29 | 70,934 |
| **All** | semsource | 58/74; whole: 3 of 8 | 43/74; whole: 2 of 8 | 15 | 0 | 25 of 32 | 176,334 |

## beta19-osh-t0-history-relationship

### OR01

> Which classes outside tests and test fixtures extend OSH's AbstractSensorModule, and which sections of the guides explain it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `"jdtls" implementation github-com-opensensorhub-osh-core/sensorhub-core/src/main/java/org/sensorhub/impl/sensor/AbstractSensorModule.java:91:23` | `AbstractSensorModule`: the question | yes | – |
| grep-gopls | 2 | `grep -rnE --include='*.md' '\bAbstractSensorModule\b' github-com-opensensorhub-osh-core` | `AbstractSensorModule`: the question | yes | – |
| semsource | 1 | `code_impact {"query":"AbstractSensorModule"}` | `AbstractSensorModule`: the question | yes | – |
| semsource | 2 | `doc_context {"query":"how do I use the AbstractSensorModule base class to write a sensor driver"}` | `AbstractSensorModule`: the question | yes | how do I use base class to write a sensor driver |

### OR02

> OSH's guides tell the author of a sensor network driver to implement IMultiSourceDataProducer. Where do they say so, and which commit removed that interface from the code?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnE --include='*.md' '\bIMultiSourceDataProducer\b' github-com-opensensorhub-osh-core` | `IMultiSourceDataProducer`: the question | yes | – |
| grep-gopls | 2 | `grep -rnE --include='*.java' '\bIMultiSourceDataProducer\b' github-com-opensensorhub-osh-core` | `IMultiSourceDataProducer`: the question | yes | – |
| grep-gopls | 3 | `git -C github-com-opensensorhub-osh-core log --date=short --format='github-com-opensensorhub-osh-core@%H %ad %s' -S'interface IMultiSourceDataProducer' -- '*.java'` | `IMultiSourceDataProducer`: the question | yes | – |
| semsource | 1 | `doc_context {"query":"which interface must a sensor network driver implement for multiple entities"}` |  | yes | must for multiple entities |
| semsource | 2 | `code_context {"query":"IMultiSourceDataProducer"}` | `IMultiSourceDataProducer`: the question | yes | – |
| semsource | 3 | `graph_search {"query":"which commit removed IMultiSourceDataProducer"}` | `IMultiSourceDataProducer`: the question | yes | – |

### OR03

> Which Gradle file declares the deep-cloning library (com.rits.cloning), at which version, and which classes use it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnE --include='*.gradle' 'cloning' github-com-opensensorhub-osh-core` | `cloning`: the question | yes | – |
| grep-gopls | 2 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-core/src/main/java/org/sensorhub/utils/ConfigCloner.java:21:25` | `Cloner`: **supplied by hand** | **no** | – |
| grep-gopls | 3 | `grep -rnE --include='*.java' 'com\.rits\.cloning' github-com-opensensorhub-osh-core` | `com`: the question; `rits`: the question; `cloning`: the question | yes | – |
| semsource | 1 | `graph_search {"query":"cloning library gradle dependency version"}` |  | yes | dependency |
| semsource | 2 | `code_search {"query":"com.rits.cloning.Cloner"}` | `com`: the question; `rits`: the question; `cloning`: the question; `Cloner`: **supplied by hand** | **no** | – |

### OR04

> Which Gradle file declares Lucene, at which version, which class uses it, and which datastore classes build that class?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnE --include='*.gradle' 'lucene' github-com-opensensorhub-osh-core` | `lucene`: the question | yes | – |
| grep-gopls | 2 | `grep -rnE --include='*.java' 'org\.apache\.lucene' github-com-opensensorhub-osh-core` | `org`: step 1, `sorhub-datastore-h2/build.gradle:8: embeddedApi 'org.apache.lucene:lucene-analyzer`; `apache`: step 1, `ub-datastore-h2/build.gradle:8: embeddedApi 'org.apache.lucene:lucene-analyzers-commo`; `lucene`: the question | yes | – |
| grep-gopls | 3 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-datastore-h2/src/main/java/org/sensorhub/impl/datastore/h2/index/FullTextIndex.java:48:14` | `FullTextIndex`: step 2, `c/main/java/org/sensorhub/impl/datastore/h2/index/FullTextIndex.java:23:import org.apache.luc` | yes | – |
| semsource | 1 | `graph_search {"query":"lucene gradle dependency version"}` |  | yes | dependency |
| semsource | 2 | `code_search {"query":"org.apache.lucene"}` | `org`: **supplied by hand**; `apache`: **supplied by hand**; `lucene`: the question | **no** | – |
| semsource | 3 | `code_impact {"query":"FullTextIndex"}` | `FullTextIndex`: **supplied by hand** | **no** | – |

### OR05

> Which commit introduced OSH's ConfigValidator, and where does the code run it on a module's configuration?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `git -C github-com-opensensorhub-osh-core log --date=short --format='github-com-opensensorhub-osh-core@%H %ad %s' -S'class ConfigValidator' -- '*.java'` | `ConfigValidator`: the question | yes | class |
| grep-gopls | 2 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-core/src/main/java/org/sensorhub/utils/ConfigValidator.java:40:14` | `ConfigValidator`: the question | yes | – |
| semsource | 1 | `graph_search {"query":"which commit introduced ConfigValidator"}` | `ConfigValidator`: the question | yes | – |
| semsource | 2 | `code_impact {"query":"ConfigValidator"}` | `ConfigValidator`: the question | yes | – |

### OR06

> Which commit added ${...} variable expansion to OSH's module configuration file, and which code outside tests expands variables today?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `git -C github-com-opensensorhub-osh-core log --date=short --format='github-com-opensensorhub-osh-core@%H %ad %s' -S'ModuleUtils.expand(' -- '*.java'` | `ModuleUtils`: **supplied by hand**; `expand`: **supplied by hand** | **no** | – |
| grep-gopls | 2 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-core/src/main/java/org/sensorhub/utils/ModuleUtils.java:253:26` | `expand`: **supplied by hand** | **no** | – |
| grep-gopls | 3 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-core/src/main/java/org/sensorhub/utils/ModuleUtils.java:293:26` | `expand`: **supplied by hand** | **no** | – |
| semsource | 1 | `graph_search {"query":"which commit added ModuleUtils.expand for variables in the config file"}` | `ModuleUtils`: **supplied by hand**; `expand`: **supplied by hand** | **no** | for in the config |
| semsource | 2 | `code_impact {"query":"expand"}` | `expand`: **supplied by hand** | **no** | – |
| semsource | 3 | `code_search {"query":"where are ${name} variables in configuration values expanded"}` |  | yes | where are name in values expanded |

| Question | Way | Published | Without supplied names | Entries lost | Wrong assertions | Steps kept | Bytes |
|---|---|---|---|---|---|---|---|
| OR01 | grep-gopls | 5/5 | 5/5 | – | 0 | 2 of 2 | 3,790 |
| OR01 | semsource | 5/5 | 5/5 | – | 0 | 2 of 2 | 38,146 |
| OR02 | grep-gopls | 2/2 | 2/2 | – | 0 | 3 of 3 | 1,272 |
| OR02 | semsource | 2/2 | 2/2 | – | 0 | 3 of 3 | 15,737 |
| OR03 | grep-gopls | 5/5 | 5/5 | – | 0 | 2 of 3 | 1,303 |
| OR03 | semsource | 0/5 | 0/5 | – | 0 | 1 of 2 | 7,281 |
| OR04 | grep-gopls | 6/6 | 6/6 | – | 0 | 3 of 3 | 2,351 |
| OR04 | semsource | 5/6 | 0/6 | U1 S1 S2 S3 S4 | 0 | 1 of 3 | 7,265 |
| OR05 | grep-gopls | 2/2 | 2/2 | – | 0 | 2 of 2 | 4,182 |
| OR05 | semsource | 1/2 | 1/2 | – | 0 | 2 of 2 | 23,544 |
| OR06 | grep-gopls | 4/4 | 0/4 | C1 U1 U2 U3 | 0 | 0 of 3 | 0 |
| OR06 | semsource | 4/4 | 0/4 | C1 U1 U2 U3 | 0 | 1 of 3 | 8,769 |
| **All** | grep-gopls | 24/24; whole: 6 of 6 | 20/24; whole: 5 of 6 | 4 | 0 | 12 of 16 | 12,898 |
| **All** | semsource | 17/24; whole: 3 of 6 | 8/24; whole: 2 of 6 | 9 | 0 | 10 of 15 | 100,742 |

## beta19-osh-t1-history-relationship

### OR01

> Which classes outside tests and test fixtures extend OSH's AbstractSensorModule, and which sections of the guides explain it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `"jdtls" implementation github-com-opensensorhub-osh-core/sensorhub-core/src/main/java/org/sensorhub/impl/sensor/AbstractSensorModule.java:91:23` | `AbstractSensorModule`: the question | yes | – |
| grep-gopls | 2 | `grep -rnE --include='*.md' '\bAbstractSensorModule\b' github-com-opensensorhub-osh-core` | `AbstractSensorModule`: the question | yes | – |
| semsource | 1 | `code_impact {"query":"AbstractSensorModule"}` | `AbstractSensorModule`: the question | yes | – |
| semsource | 2 | `doc_context {"query":"how do I use the AbstractSensorModule base class to write a sensor driver"}` | `AbstractSensorModule`: the question | yes | how do I use base class to write a sensor driver |

### OR02

> OSH's guides tell the author of a sensor network driver to implement IMultiSourceDataProducer. Where do they say so, and which commit removed that interface from the code?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnE --include='*.md' '\bIMultiSourceDataProducer\b' github-com-opensensorhub-osh-core` | `IMultiSourceDataProducer`: the question | yes | – |
| grep-gopls | 2 | `grep -rnE --include='*.java' '\bIMultiSourceDataProducer\b' github-com-opensensorhub-osh-core` | `IMultiSourceDataProducer`: the question | yes | – |
| grep-gopls | 3 | `git -C github-com-opensensorhub-osh-core log --date=short --format='github-com-opensensorhub-osh-core@%H %ad %s' -S'interface IMultiSourceDataProducer' -- '*.java'` | `IMultiSourceDataProducer`: the question | yes | – |
| semsource | 1 | `doc_context {"query":"which interface must a sensor network driver implement for multiple entities"}` |  | yes | must for multiple entities |
| semsource | 2 | `code_context {"query":"IMultiSourceDataProducer"}` | `IMultiSourceDataProducer`: the question | yes | – |
| semsource | 3 | `graph_search {"query":"which commit removed IMultiSourceDataProducer"}` | `IMultiSourceDataProducer`: the question | yes | – |

### OR03

> Which Gradle file declares the deep-cloning library (com.rits.cloning), at which version, and which classes use it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnE --include='*.gradle' 'cloning' github-com-opensensorhub-osh-core` | `cloning`: the question | yes | – |
| grep-gopls | 2 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-core/src/main/java/org/sensorhub/utils/ConfigCloner.java:21:25` | `Cloner`: **supplied by hand** | **no** | – |
| grep-gopls | 3 | `grep -rnE --include='*.java' 'com\.rits\.cloning' github-com-opensensorhub-osh-core` | `com`: the question; `rits`: the question; `cloning`: the question | yes | – |
| semsource | 1 | `graph_search {"query":"cloning library gradle dependency version"}` |  | yes | dependency |
| semsource | 2 | `code_search {"query":"com.rits.cloning.Cloner"}` | `com`: the question; `rits`: the question; `cloning`: the question; `Cloner`: **supplied by hand** | **no** | – |

### OR04

> Which Gradle file declares Lucene, at which version, which class uses it, and which datastore classes build that class?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rnE --include='*.gradle' 'lucene' github-com-opensensorhub-osh-core` | `lucene`: the question | yes | – |
| grep-gopls | 2 | `grep -rnE --include='*.java' 'org\.apache\.lucene' github-com-opensensorhub-osh-core` | `org`: step 1, `sorhub-datastore-h2/build.gradle:8: embeddedApi 'org.apache.lucene:lucene-analyzer`; `apache`: step 1, `ub-datastore-h2/build.gradle:8: embeddedApi 'org.apache.lucene:lucene-analyzers-commo`; `lucene`: the question | yes | – |
| grep-gopls | 3 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-datastore-h2/src/main/java/org/sensorhub/impl/datastore/h2/index/FullTextIndex.java:48:14` | `FullTextIndex`: step 2, `c/main/java/org/sensorhub/impl/datastore/h2/index/FullTextIndex.java:23:import org.apache.luc` | yes | – |
| semsource | 1 | `graph_search {"query":"lucene gradle dependency version"}` |  | yes | dependency |
| semsource | 2 | `code_search {"query":"org.apache.lucene"}` | `org`: **supplied by hand**; `apache`: **supplied by hand**; `lucene`: the question | **no** | – |
| semsource | 3 | `code_impact {"query":"FullTextIndex"}` | `FullTextIndex`: **supplied by hand** | **no** | – |

### OR05

> Which commit introduced OSH's ConfigValidator, and where does the code run it on a module's configuration?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `git -C github-com-opensensorhub-osh-core log --date=short --format='github-com-opensensorhub-osh-core@%H %ad %s' -S'class ConfigValidator' -- '*.java'` | `ConfigValidator`: the question | yes | class |
| grep-gopls | 2 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-core/src/main/java/org/sensorhub/utils/ConfigValidator.java:40:14` | `ConfigValidator`: the question | yes | – |
| semsource | 1 | `graph_search {"query":"which commit introduced ConfigValidator"}` | `ConfigValidator`: the question | yes | – |
| semsource | 2 | `code_impact {"query":"ConfigValidator"}` | `ConfigValidator`: the question | yes | – |

### OR06

> Which commit added ${...} variable expansion to OSH's module configuration file, and which code outside tests expands variables today?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `git -C github-com-opensensorhub-osh-core log --date=short --format='github-com-opensensorhub-osh-core@%H %ad %s' -S'ModuleUtils.expand(' -- '*.java'` | `ModuleUtils`: **supplied by hand**; `expand`: **supplied by hand** | **no** | – |
| grep-gopls | 2 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-core/src/main/java/org/sensorhub/utils/ModuleUtils.java:253:26` | `expand`: **supplied by hand** | **no** | – |
| grep-gopls | 3 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-core/src/main/java/org/sensorhub/utils/ModuleUtils.java:293:26` | `expand`: **supplied by hand** | **no** | – |
| semsource | 1 | `graph_search {"query":"which commit added ModuleUtils.expand for variables in the config file"}` | `ModuleUtils`: **supplied by hand**; `expand`: **supplied by hand** | **no** | for in the config |
| semsource | 2 | `code_impact {"query":"expand"}` | `expand`: **supplied by hand** | **no** | – |
| semsource | 3 | `code_search {"query":"where are ${name} variables in configuration values expanded"}` |  | yes | where are name in values expanded |

| Question | Way | Published | Without supplied names | Entries lost | Wrong assertions | Steps kept | Bytes |
|---|---|---|---|---|---|---|---|
| OR01 | grep-gopls | 5/5 | 5/5 | – | 0 | 2 of 2 | 3,790 |
| OR01 | semsource | 5/5 | 5/5 | – | 0 | 2 of 2 | 38,048 |
| OR02 | grep-gopls | 2/2 | 2/2 | – | 0 | 3 of 3 | 1,272 |
| OR02 | semsource | 2/2 | 2/2 | – | 0 | 3 of 3 | 16,028 |
| OR03 | grep-gopls | 5/5 | 5/5 | – | 0 | 2 of 3 | 1,303 |
| OR03 | semsource | 1/5 | 1/5 | – | 0 | 1 of 2 | 8,478 |
| OR04 | grep-gopls | 6/6 | 6/6 | – | 0 | 3 of 3 | 2,351 |
| OR04 | semsource | 5/6 | 0/6 | U1 S1 S2 S3 S4 | 0 | 1 of 3 | 8,098 |
| OR05 | grep-gopls | 2/2 | 2/2 | – | 0 | 2 of 2 | 4,182 |
| OR05 | semsource | 2/2 | 2/2 | – | 0 | 2 of 2 | 23,777 |
| OR06 | grep-gopls | 4/4 | 0/4 | C1 U1 U2 U3 | 0 | 0 of 3 | 0 |
| OR06 | semsource | 4/4 | 0/4 | C1 U1 U2 U3 | 0 | 1 of 3 | 8,970 |
| **All** | grep-gopls | 24/24; whole: 6 of 6 | 20/24; whole: 5 of 6 | 4 | 0 | 12 of 16 | 12,898 |
| **All** | semsource | 19/24; whole: 4 of 6 | 10/24; whole: 3 of 6 | 9 | 0 | 10 of 15 | 103,399 |

## beta19-osh-t0-history-inventory

### OI01

> What in OSH implements replay of historical observations at a chosen speed, in both the SOS and the Connected Systems services, which doc describes it, and which commits since 2020 added or fixed it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rniE --include='*.java' 'replayspeed\|replaystream' github-com-opensensorhub-osh-core` | `replayspeed`: **supplied by hand**; `replaystream`: **supplied by hand** | **no** | – |
| grep-gopls | 2 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/SOSProviderUtils.java:67:27` | `isReplayRequest`: **supplied by hand** | **no** | – |
| grep-gopls | 3 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/SOSProviderUtils.java:73:26` | `getReplaySpeed`: **supplied by hand** | **no** | – |
| grep-gopls | 4 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-service-consys/src/main/java/org/sensorhub/impl/service/consys/obs/ObsHandler.java:369:20` | `startReplayStream`: **supplied by hand** | **no** | – |
| grep-gopls | 5 | `grep -rnE --include='*.md' '[Rr]eplay' github-com-opensensorhub-osh-core` | `replay`: the question | yes | – |
| grep-gopls | 6 | `git -C github-com-opensensorhub-osh-core log --date=short --format='github-com-opensensorhub-osh-core@%H %ad %s' --since=2020-01-01 -i --grep=replay` | `replay`: the question | yes | – |
| semsource | 1 | `code_search {"query":"replaySpeed"}` | `replaySpeed`: **supplied by hand** | **no** | – |
| semsource | 2 | `code_impact {"query":"isReplayRequest"}` | `isReplayRequest`: **supplied by hand** | **no** | – |
| semsource | 3 | `code_impact {"query":"getReplaySpeed"}` | `getReplaySpeed`: **supplied by hand** | **no** | – |
| semsource | 4 | `code_impact {"query":"startReplayStream"}` | `startReplayStream`: **supplied by hand** | **no** | – |
| semsource | 5 | `doc_context {"query":"how does replaying historical observations at a chosen speed work","limit":40}` |  | yes | how does replaying work |
| semsource | 6 | `graph_search {"query":"commits that added or fixed replay of historical observations"}` |  | yes | that |

| Question | Way | Published | Without supplied names | Entries lost | Wrong assertions | Steps kept | Bytes |
|---|---|---|---|---|---|---|---|
| OI01 | grep-gopls | 12/13 | 5/13 | R2 R3 R4 R5 R6 R7 R8 | 0 | 2 of 6 | 1,646 |
| OI01 | semsource | 10/13 | 3/13 | R1 R2 R3 R4 R5 R7 R8 | 0 | 2 of 6 | 15,790 |
| **All** | grep-gopls | 12/13; whole: 0 of 1 | 5/13; whole: 0 of 1 | 7 | 0 | 2 of 6 | 1,646 |
| **All** | semsource | 10/13; whole: 0 of 1 | 3/13; whole: 0 of 1 | 7 | 0 | 2 of 6 | 15,790 |

## beta19-osh-t1-history-inventory

### OI01

> What in OSH implements replay of historical observations at a chosen speed, in both the SOS and the Connected Systems services, which doc describes it, and which commits since 2020 added or fixed it?

| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |
|---|---|---|---|---|---|
| grep-gopls | 1 | `grep -rniE --include='*.java' 'replayspeed\|replaystream' github-com-opensensorhub-osh-core` | `replayspeed`: **supplied by hand**; `replaystream`: **supplied by hand** | **no** | – |
| grep-gopls | 2 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/SOSProviderUtils.java:67:27` | `isReplayRequest`: **supplied by hand** | **no** | – |
| grep-gopls | 3 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/SOSProviderUtils.java:73:26` | `getReplaySpeed`: **supplied by hand** | **no** | – |
| grep-gopls | 4 | `"jdtls" references github-com-opensensorhub-osh-core/sensorhub-service-consys/src/main/java/org/sensorhub/impl/service/consys/obs/ObsHandler.java:369:20` | `startReplayStream`: **supplied by hand** | **no** | – |
| grep-gopls | 5 | `grep -rnE --include='*.md' '[Rr]eplay' github-com-opensensorhub-osh-core` | `replay`: the question | yes | – |
| grep-gopls | 6 | `git -C github-com-opensensorhub-osh-core log --date=short --format='github-com-opensensorhub-osh-core@%H %ad %s' --since=2020-01-01 -i --grep=replay` | `replay`: the question | yes | – |
| semsource | 1 | `code_search {"query":"replaySpeed"}` | `replaySpeed`: **supplied by hand** | **no** | – |
| semsource | 2 | `code_impact {"query":"isReplayRequest"}` | `isReplayRequest`: **supplied by hand** | **no** | – |
| semsource | 3 | `code_impact {"query":"getReplaySpeed"}` | `getReplaySpeed`: **supplied by hand** | **no** | – |
| semsource | 4 | `code_impact {"query":"startReplayStream"}` | `startReplayStream`: **supplied by hand** | **no** | – |
| semsource | 5 | `doc_context {"query":"how does replaying historical observations at a chosen speed work","limit":40}` |  | yes | how does replaying work |
| semsource | 6 | `graph_search {"query":"commits that added or fixed replay of historical observations"}` |  | yes | that |

| Question | Way | Published | Without supplied names | Entries lost | Wrong assertions | Steps kept | Bytes |
|---|---|---|---|---|---|---|---|
| OI01 | grep-gopls | 12/13 | 5/13 | R2 R3 R4 R5 R6 R7 R8 | 0 | 2 of 6 | 1,646 |
| OI01 | semsource | 10/13 | 3/13 | R1 R2 R3 R4 R5 R7 R8 | 0 | 2 of 6 | 23,024 |
| **All** | grep-gopls | 12/13; whole: 0 of 1 | 5/13; whole: 0 of 1 | 7 | 0 | 2 of 6 | 1,646 |
| **All** | semsource | 10/13; whole: 0 of 1 | 3/13; whole: 0 of 1 | 7 | 0 | 2 of 6 | 23,024 |
