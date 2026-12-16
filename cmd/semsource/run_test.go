package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/health"
	"github.com/c360studio/semengine/service"
	"github.com/c360studio/semengine/types"
	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/processor/supersession"
)

// TestBuildSemstreamsConfig_IncludesSupersession guards that the supersession
// component is spawned in the default set. It serves graph.query.versionDiff
// (behind the code_changes MCP tool); if it drops out of the component map the
// query is unserved and code_changes times out — with no compile error to catch
// it (the factory is registered either way).
func TestBuildSemstreamsConfig_IncludesSupersession(t *testing.T) {
	ssCfg, err := buildSemstreamsConfig(&config.Config{Namespace: "acme"}, "acme")
	if err != nil {
		t.Fatalf("buildSemstreamsConfig() error = %v", err)
	}
	comp, ok := ssCfg.Components["supersession"]
	if !ok {
		t.Fatal("supersession missing from the default component set — graph.query.versionDiff would be unserved (code_changes times out)")
	}
	if comp.Type != types.ComponentTypeProcessor {
		t.Errorf("supersession type = %q, want processor", comp.Type)
	}
	if !comp.Enabled {
		t.Error("supersession component should be enabled")
	}
}

// TestBuildSemstreamsConfig_LineagePassOnlyOnRequest guards the default the
// spec, README and ROADMAP state: nothing runs the lineage pass on a timer.
// Giving it one needs #756 first, and those documents changed with it.
//
// spec: openspec/specs/versioned-source-supersession/spec.md#Requirement: Supersession edges
func TestBuildSemstreamsConfig_LineagePassOnlyOnRequest(t *testing.T) {
	ssCfg, err := buildSemstreamsConfig(&config.Config{Namespace: "acme"}, "acme")
	if err != nil {
		t.Fatalf("buildSemstreamsConfig() error = %v", err)
	}
	// The component decodes its config onto DefaultConfig, so an interval set
	// in either place counts.
	got := supersession.DefaultConfig()
	if err := json.Unmarshal(ssCfg.Components["supersession"].Config, &got); err != nil {
		t.Fatalf("decode supersession config: %v", err)
	}
	if got.Interval != "" {
		t.Errorf("supersession interval = %q, want none", got.Interval)
	}
}

// TestBuildSemstreamsConfig_RequiredComponentSet guards the COMPLETE default
// component spawn map (ci-proof-chain D3), not just supersession
// (TestBuildSemstreamsConfig_IncludesSupersession above): mcp-gateway,
// code-context, doc-context, source-manifest, the graph subsystem, and
// websocket-output are every component the advertised product surface (MCP
// tools, GraphQL, WebSocket stream) depends on. With zero configured sources,
// this is the exact set buildSemstreamsConfig always produces — a dropped
// registration in any contributing builder function fails this test, which is
// the beta.1 bug class (supersession missing from the default set).
func TestBuildSemstreamsConfig_RequiredComponentSet(t *testing.T) {
	ssCfg, err := buildSemstreamsConfig(&config.Config{Namespace: "acme"}, "acme")
	if err != nil {
		t.Fatalf("buildSemstreamsConfig() error = %v", err)
	}

	required := []string{
		"source-manifest",
		"graph-ingest",
		"graph-index",
		"graph-lexical",
		"graph-query",
		"graph-gateway",
		"objectstore",
		"websocket-output",
		"code-context",
		"doc-context",
		"mcp-gateway",
		"supersession",
	}

	got := make([]string, 0, len(ssCfg.Components))
	for name := range ssCfg.Components {
		got = append(got, name)
	}
	sort.Strings(got)

	var missing []string
	for _, name := range required {
		comp, ok := ssCfg.Components[name]
		if !ok {
			missing = append(missing, name)
			continue
		}
		if !comp.Enabled {
			t.Errorf("component %q is registered but not enabled", name)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("default component set is missing required components %v; got %v", missing, got)
	}
}

func TestGraphSubsystemComponents_IngestOverrideIsCanonicalAndLeaseFree(t *testing.T) {
	components, err := graphSubsystemComponents(&config.Config{})
	if err != nil {
		t.Fatalf("graphSubsystemComponents() error = %v", err)
	}

	graphIngest, ok := components["graph-ingest"]
	if !ok {
		t.Fatal("graph-ingest component not configured")
	}

	var raw map[string]any
	if err := json.Unmarshal(graphIngest.Config, &raw); err != nil {
		t.Fatalf("unmarshal graph-ingest config: %v", err)
	}

	// The ownership model is deleted upstream (beta.160); its knob must not
	// reappear in any form.
	if _, present := raw["enforce_owner_lease"]; present {
		t.Fatal("enforce_owner_lease present; the ownership lease model was removed in beta.160")
	}

	// A declared ports section replaces defaults wholesale, so the override
	// must carry BOTH inputs: our entity_stream (canonical envelope, explicit
	// stream identity) and the restated mutation provider port.
	ports, _ := raw["ports"].(map[string]any)
	inputs, _ := ports["inputs"].([]any)
	if len(inputs) != 2 {
		t.Fatalf("graph-ingest input override count = %d, want 2 (entity_stream + mutations)", len(inputs))
	}
	byName := map[string]map[string]any{}
	for _, in := range inputs {
		m, _ := in.(map[string]any)
		name, _ := m["name"].(string)
		byName[name] = m
	}
	es, ok := byName["entity_stream"]
	if !ok {
		t.Fatal("entity_stream input missing")
	}
	esCfg, _ := es["config"].(map[string]any)
	if esCfg["kind"] != "jetstream" || esCfg["stream_name"] != "GRAPH" {
		t.Fatalf("entity_stream config = %v, want jetstream on GRAPH", esCfg)
	}
	mut, ok := byName["mutations"]
	if !ok {
		t.Fatal("mutations input missing — a wholesale ports override must restate the mutation provider")
	}
	mutCfg, _ := mut["config"].(map[string]any)
	if mutCfg["kind"] != "nats-request" {
		t.Fatalf("mutations config kind = %v, want nats-request", mutCfg["kind"])
	}
}

// TestGraphSubsystemComponents_ObjectStoreConfigured guards the ADR-0006 standup
// of the framework NATS objectstore (storage.objectstore.api), which backs
// location-independent verbatim content. The producer Put + Lens.Hydrate wiring
// lands later, but the store must be present in the subsystem now.
func TestGraphSubsystemComponents_ObjectStoreConfigured(t *testing.T) {
	components, err := graphSubsystemComponents(&config.Config{})
	if err != nil {
		t.Fatalf("graphSubsystemComponents() error = %v", err)
	}

	objStore, ok := components["objectstore"]
	if !ok {
		t.Fatal("objectstore component not configured")
	}
	if objStore.Type != "storage" {
		t.Errorf("objectstore type = %q, want %q", objStore.Type, "storage")
	}

	var raw map[string]any
	if err := json.Unmarshal(objStore.Config, &raw); err != nil {
		t.Fatalf("unmarshal objectstore config: %v", err)
	}
	if raw["bucket_name"] != "CONTENT" {
		t.Errorf("objectstore bucket_name = %v, want CONTENT", raw["bucket_name"])
	}
}

// The ComponentManager path applies no defaults (verified against the real
// binary: an empty configMap fails with "ports configuration is required"),
// so graph-query and graph-gateway restate their DefaultConfig ports exactly.
// These pins keep the restated shapes canonical and stop the retired
// per-operation port list from coming back.
func TestGraphSubsystemComponents_GraphQueryDeclaresFamilyPort(t *testing.T) {
	components, err := graphSubsystemComponents(&config.Config{})
	if err != nil {
		t.Fatalf("graphSubsystemComponents() error = %v", err)
	}
	graphQuery, ok := components["graph-query"]
	if !ok {
		t.Fatal("graph-query component not configured")
	}
	var raw map[string]any
	if err := json.Unmarshal(graphQuery.Config, &raw); err != nil {
		t.Fatalf("unmarshal graph-query config: %v", err)
	}
	ports, _ := raw["ports"].(map[string]any)
	inputs, _ := ports["inputs"].([]any)
	if len(inputs) != 1 {
		t.Fatalf("graph-query input count = %d, want exactly the family request port", len(inputs))
	}
	in, _ := inputs[0].(map[string]any)
	cfg, _ := in["config"].(map[string]any)
	if in["name"] != "graph_queries" || cfg["kind"] != "nats-request" || cfg["subject"] != "graph.query.*" {
		t.Fatalf("family port shape wrong: %v", in)
	}
}

func TestGraphSubsystemComponents_GraphGatewayDeclaresRequesterOutputs(t *testing.T) {
	components, err := graphSubsystemComponents(&config.Config{})
	if err != nil {
		t.Fatalf("graphSubsystemComponents() error = %v", err)
	}
	gw, ok := components["graph-gateway"]
	if !ok {
		t.Fatal("graph-gateway not configured")
	}
	var raw map[string]any
	if err := json.Unmarshal(gw.Config, &raw); err != nil {
		t.Fatalf("unmarshal graph-gateway config: %v", err)
	}
	ports, _ := raw["ports"].(map[string]any)
	outputs, _ := ports["outputs"].([]any)
	if len(outputs) != 1 {
		t.Fatalf("graph-gateway output count = %d, want 1 (graph_queries)", len(outputs))
	}
	if _, present := raw["bind_address"]; present {
		t.Fatalf("graph-gateway bind_address = %v, want omitted (shared ServiceManager HTTP mux)", raw["bind_address"])
	}
}

// TestGraphStreamConfig_PostureAndFixedShape pins the GRAPH transport
// (#160, #395): durable (the default) is file storage and ephemeral is memory;
// both keep workqueue retention, so graph-ingest's acknowledgement frees the
// space and the byte bound measures backlog; discard new, so the ceiling
// refuses rather than evicts; the five ingest subjects, 1h and one replica.
// max_bytes replaces only the 256 MiB byte bound.
//
// spec: openspec/specs/entity-publish-integrity/spec.md#Requirement: The ingest transport stream refuses rather than evicts
func TestGraphStreamConfig_PostureAndFixedShape(t *testing.T) {
	maxBytes := int64(1 << 20)
	wantSubjects := []string{
		"graph.ingest.entity",
		"graph.ingest.batch",
		"graph.ingest.manifest",
		"graph.ingest.status",
		"graph.ingest.predicates",
	}
	tests := []struct {
		name         string
		graphStream  config.GraphStreamConfig
		wantStorage  string
		wantMaxBytes int64
	}{
		{name: "default", wantStorage: "file", wantMaxBytes: 256 * 1024 * 1024},
		{name: "durable", graphStream: config.GraphStreamConfig{Posture: config.GraphStreamDurable}, wantStorage: "file", wantMaxBytes: 256 * 1024 * 1024},
		{name: "ephemeral", graphStream: config.GraphStreamConfig{Posture: config.GraphStreamEphemeral}, wantStorage: "memory", wantMaxBytes: 256 * 1024 * 1024},
		{name: "durable max_bytes", graphStream: config.GraphStreamConfig{MaxBytes: &maxBytes}, wantStorage: "file", wantMaxBytes: maxBytes},
		{name: "ephemeral max_bytes", graphStream: config.GraphStreamConfig{Posture: config.GraphStreamEphemeral, MaxBytes: &maxBytes}, wantStorage: "memory", wantMaxBytes: maxBytes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			streams := graphStreamConfig(&config.Config{GraphStream: tt.graphStream})
			if len(streams) != 1 {
				t.Fatalf("graphStreamConfig returned %d streams, want only GRAPH", len(streams))
			}
			stream, ok := streams["GRAPH"]
			if !ok {
				t.Fatal("GRAPH stream not configured")
			}
			want := semconfig.StreamConfig{
				Subjects:  wantSubjects,
				Storage:   tt.wantStorage,
				MaxBytes:  tt.wantMaxBytes,
				MaxAge:    "1h",
				Replicas:  1,
				Retention: "workqueue",
				Discard:   semconfig.StreamDiscardNew,
			}
			if !reflect.DeepEqual(stream, want) {
				t.Fatalf("GRAPH stream = %+v, want %+v", stream, want)
			}
		})
	}
}

// TestGraphStreamConfig_SubjectsExplicit_NoRPCOverlap pins the GRAPH stream's
// subject list (ci-proof-chain D3) — the sole protection against the
// documented PubAck silent-empty-results footgun: a stream subject filter that
// overlaps a request/reply subject would capture RPC traffic into the stream,
// racing (and usually beating) the real reply. Broadening the list — adding a
// subject, or worse, a wildcard — must be a deliberate, reviewed act that
// fails this test until updated, never a silent drift.
func TestGraphStreamConfig_SubjectsExplicit_NoRPCOverlap(t *testing.T) {
	streams := graphStreamConfig(&config.Config{})
	stream, ok := streams["GRAPH"]
	if !ok {
		t.Fatal("GRAPH stream not configured")
	}

	wantSubjects := []string{
		"graph.ingest.entity",
		"graph.ingest.batch",
		"graph.ingest.manifest",
		"graph.ingest.status",
		"graph.ingest.predicates",
	}
	if !reflect.DeepEqual(stream.Subjects, wantSubjects) {
		t.Fatalf("GRAPH stream Subjects = %v, want %v", stream.Subjects, wantSubjects)
	}

	for _, s := range stream.Subjects {
		if strings.ContainsAny(s, "*>") {
			t.Errorf("GRAPH stream subject %q contains a wildcard; the stream subject list must stay an explicit enumeration", s)
		}
	}

	// Every request/reply subject semsource's own components register — a
	// broadened stream filter must never swallow any of these. Grouped by
	// owner for maintainability; namespace-parameterized subjects (source-
	// manifest's add/remove) use a representative concrete namespace.
	rpcReplySubjects := []string{
		// graph-query input ports (graphQueryInputPorts).
		"graph.query.entity", "graph.query.entityByAlias", "graph.query.batch",
		"graph.query.relationships", "graph.query.pathSearch", "graph.query.hierarchyStats",
		"graph.query.prefix", "graph.query.spatial", "graph.query.temporal",
		"graph.query.semantic", "graph.query.similar", "graph.query.localSearch",
		"graph.query.globalSearch", "graph.query.summary", "graph.query.searchGraph",
		// graph-ingest's own query + mutation subjects (framework-registered
		// unconditionally alongside the GRAPH stream input).
		"graph.ingest.query.entity", "graph.ingest.query.batch",
		"graph.ingest.query.prefix", "graph.ingest.query.suffix",
		"graph.mutation.triple.add", "graph.mutation.triple.add_batch", "graph.mutation.triple.remove",
		"graph.mutation.entity.create", "graph.mutation.entity.create_with_triples",
		"graph.mutation.entity.update", "graph.mutation.entity.update_with_triples",
		"graph.mutation.entity.delete",
		// supersession.
		"graph.supersession.run", "graph.query.versionDiff", "graph.lifecycle.run",
		// source-manifest.
		"graph.query.sources", "graph.query.status", "graph.query.predicates",
		"graph.ingest.add.acme", "graph.ingest.remove.acme",
	}
	for _, subj := range stream.Subjects {
		for _, rpc := range rpcReplySubjects {
			if subjectOverlaps(subj, rpc) {
				t.Errorf("GRAPH stream subject %q overlaps request/reply subject %q — this is the PubAck silent-empty-results footgun", subj, rpc)
			}
		}
	}
}

// subjectOverlaps reports whether two NATS subjects could both match the same
// concrete message subject, per NATS wildcard semantics: "*" matches exactly
// one token, ">" matches one-or-more trailing tokens (only meaningful as the
// final token, which is all this pin needs to check).
func subjectOverlaps(a, b string) bool {
	at := strings.Split(a, ".")
	bt := strings.Split(b, ".")
	i := 0
	for i < len(at) && i < len(bt) {
		if at[i] == ">" || bt[i] == ">" {
			return true
		}
		if at[i] != "*" && bt[i] != "*" && at[i] != bt[i] {
			return false
		}
		i++
	}
	return len(at) == len(bt)
}

func portDefinitions(t *testing.T, raw map[string]any, direction string) map[string]string {
	t.Helper()

	ports, ok := raw["ports"].(map[string]any)
	if !ok {
		t.Fatalf("ports missing or malformed: %#v", raw["ports"])
	}

	defs, ok := ports[direction].([]any)
	if !ok {
		t.Fatalf("%s ports missing or malformed: %#v", direction, ports[direction])
	}

	result := make(map[string]string, len(defs))
	for _, def := range defs {
		port, ok := def.(map[string]any)
		if !ok {
			t.Fatalf("port definition malformed: %#v", def)
		}
		name, nameOK := port["name"].(string)
		subject, subjectOK := port["subject"].(string)
		if !nameOK || !subjectOK {
			t.Fatalf("port name/subject malformed: %#v", port)
		}
		if _, exists := result[name]; exists {
			t.Fatalf("duplicate port name %q", name)
		}
		result[name] = subject
	}
	return result
}

func assertPortSubjects(t *testing.T, got, want map[string]string) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("port count = %d, want %d; got %#v", len(got), len(want), got)
	}
	for name, wantSubject := range want {
		gotSubject, ok := got[name]
		if !ok {
			t.Fatalf("missing port %q; got %#v", name, got)
		}
		if gotSubject != wantSubject {
			t.Fatalf("port %q subject = %q, want %q", name, gotSubject, wantSubject)
		}
	}
}

// TestGraphSubsystemComponents_GraphLexicalDefersToDefaultPorts: graph-lexical
// keeps its default ports at both tiers, and graph-embedding is composed only
// at tier 1.
// spec: openspec/specs/tier1-consumer-qualification/spec.md#Requirement: Tier 1 is an explicit opt-in neural composition
func TestGraphSubsystemComponents_GraphLexicalDefersToDefaultPorts(t *testing.T) {
	on := true
	for _, tc := range []struct {
		name          string
		graph         *config.GraphConfig
		wantEmbedding bool
	}{
		{name: "tier 0", graph: &config.GraphConfig{EnableClustering: true}},
		{name: "tier 1", graph: &config.GraphConfig{EnableClustering: true, SemanticSearch: &on}, wantEmbedding: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			components, err := graphSubsystemComponents(&config.Config{Graph: tc.graph})
			if err != nil {
				t.Fatalf("graphSubsystemComponents() error = %v", err)
			}
			if _, ok := components["graph-embedding"]; ok != tc.wantEmbedding {
				t.Fatalf("graph-embedding composed = %v, want %v: SemEngine refuses it without an embedder, and tier 1 needs it",
					ok, tc.wantEmbedding)
			}
			suffixesOf := func(name string) []string {
				t.Helper()
				comp, ok := components[name]
				if !ok {
					t.Fatalf("%s component not configured", name)
				}
				var raw struct {
					Ports        json.RawMessage `json:"ports"`
					TextSuffixes []string        `json:"text_suffixes"`
				}
				if err := json.Unmarshal(comp.Config, &raw); err != nil {
					t.Fatalf("unmarshal %s config: %v", name, err)
				}
				if raw.Ports != nil {
					t.Fatalf("%s config overrides ports; its DefaultConfig owns them", name)
				}
				return raw.TextSuffixes
			}
			lexical := suffixesOf("graph-lexical")
			// A non-empty list replaces SemEngine's defaults: it must keep a default
			// (.title) and add the code doc predicates, or signatures and docstrings
			// never reach word search.
			for _, want := range []string{".title", ".signature", ".comment"} {
				if !slices.Contains(lexical, want) {
					t.Fatalf("graph-lexical text_suffixes %v lack %s", lexical, want)
				}
			}
			if clustering := suffixesOf("graph-clustering"); !slices.Equal(clustering, lexical) {
				t.Fatalf("graph-clustering text_suffixes %v differ from graph-lexical's %v", clustering, lexical)
			}
			// The merge ranks one entity's word and vector places together, so
			// both lists must read the same text.
			if tc.wantEmbedding {
				if embedding := suffixesOf("graph-embedding"); !slices.Equal(embedding, lexical) {
					t.Fatalf("graph-embedding text_suffixes %v differ from graph-lexical's %v", embedding, lexical)
				}
			}
		})
	}
}

// spec: openspec/specs/tier0-consumer-qualification/spec.md#Requirement: Tier 0 qualifies an exclusive no-embedder composition
// spec: openspec/specs/tier1-consumer-qualification/spec.md#Requirement: Tier 1 is an explicit opt-in neural composition
func TestGraphSubsystemComponents_LexicalSearchFalseIsStructuralOnly(t *testing.T) {
	off, on := false, true
	for _, tc := range []struct {
		name         string
		graph        *config.GraphConfig
		wantLexical  bool
		wantEmbed    bool
		wantSemantic bool // source-manifest / mcp-gateway semantic_enabled
	}{
		{name: "tier 0 structural", graph: &config.GraphConfig{LexicalSearch: &off}},
		{name: "tier 0 lexical", graph: nil, wantLexical: true, wantSemantic: true},
		{name: "tier 1", graph: &config.GraphConfig{SemanticSearch: &on}, wantLexical: true, wantEmbed: true, wantSemantic: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ssCfg, err := buildSemstreamsConfig(&config.Config{Namespace: "acme", Graph: tc.graph}, "acme")
			if err != nil {
				t.Fatalf("buildSemstreamsConfig() error = %v", err)
			}
			for name, want := range map[string]bool{"graph-lexical": tc.wantLexical, "graph-embedding": tc.wantEmbed} {
				if _, ok := ssCfg.Components[name]; ok != want {
					t.Fatalf("%s composed = %v, want %v", name, ok, want)
				}
			}
			var queryRaw map[string]any
			if err := json.Unmarshal(ssCfg.Components["graph-query"].Config, &queryRaw); err != nil {
				t.Fatalf("unmarshal graph-query config: %v", err)
			}
			if enabled, _ := queryRaw["embedding_enabled"].(bool); enabled != tc.wantEmbed {
				t.Fatalf("graph-query embedding_enabled = %v, want %v (true exactly when graph-embedding is composed)",
					enabled, tc.wantEmbed)
			}
			for _, compName := range []string{"source-manifest", "mcp-gateway"} {
				var raw map[string]any
				if err := json.Unmarshal(ssCfg.Components[compName].Config, &raw); err != nil {
					t.Fatalf("unmarshal %s config: %v", compName, err)
				}
				// semantic_enabled is written only to turn the search index off.
				enabled, ok := raw["semantic_enabled"].(bool)
				if tc.wantSemantic == (ok && !enabled) {
					t.Fatalf("%s semantic_enabled = %v, want search on = %v", compName, raw["semantic_enabled"], tc.wantSemantic)
				}
				// At tier 1 readiness must also wait on graph-embedding.
				if embedding, _ := raw["embedding_enabled"].(bool); embedding != tc.wantEmbed {
					t.Fatalf("%s embedding_enabled = %v, want %v", compName, raw["embedding_enabled"], tc.wantEmbed)
				}
			}
		})
	}
}

// TestWebsocketComponentConfig_PathReachesTheComponent guards the restored
// websocket_path wiring (semstreams beta.161 / #945): the configured path must
// land in the component JSON, and the default must stay the documented "/ws"
// contract path. Without this, the knob silently regresses to a no-op — the
// exact defect class semsource#147 was about.
func TestWebsocketComponentConfig_PathReachesTheComponent(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string
		want string
	}{
		{"default is the /ws contract path", "", "/ws"},
		{"configured path is honored", "/graph", "/graph"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cc, err := websocketComponentConfig(&config.Config{Namespace: "acme", WebSocketPath: tc.path})
			if err != nil {
				t.Fatalf("websocketComponentConfig() error = %v", err)
			}
			var raw map[string]any
			if err := json.Unmarshal(cc.Config, &raw); err != nil {
				t.Fatalf("unmarshal websocket config: %v", err)
			}
			got, _ := raw["path"].(string)
			if got != tc.want {
				t.Errorf("websocket config path = %q, want %q", got, tc.want)
			}
		})
	}
}

type blockingStartService struct {
	name    string
	started chan struct{}
}

func (b *blockingStartService) Name() string { return b.name }

func (b *blockingStartService) Start(ctx context.Context) error {
	if b.started != nil {
		close(b.started)
	}
	<-ctx.Done()
	return ctx.Err()
}

func (b *blockingStartService) Stop(context.Context) error { return nil }
func (b *blockingStartService) Status() service.Status     { return service.StatusStarting }
func (b *blockingStartService) IsHealthy() bool            { return false }
func (b *blockingStartService) GetStatus() service.Info {
	return service.Info{Name: b.name, Status: service.StatusStarting}
}
func (b *blockingStartService) Health() health.Status {
	return health.NewDegraded(b.name, "starting")
}

// TestServeUntilSignal_CancellingSignalContextInterruptsBlockedStart proves that
// serveUntilSignal hands StartAll the live signalCtx (rather than wrapping it in
// context.WithoutCancel) per SemEngine ADR-113 (#231, semengine#361): when a
// service's Start blocks, cancelling signalCtx cuts boot short immediately.
// spec: openspec/specs/tier0-consumer-qualification/spec.md#Requirement: Tier 0 qualifies an exclusive no-embedder composition
func TestServeUntilSignal_CancellingSignalContextInterruptsBlockedStart(t *testing.T) {
	mgr := service.NewServiceManager(service.NewServiceRegistry())
	started := make(chan struct{})
	if err := mgr.RegisterInstance("component-manager", &blockingStartService{
		name:    "component-manager",
		started: started,
	}); err != nil {
		t.Fatalf("RegisterInstance: %v", err)
	}

	signalCtx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	go func() {
		done <- serveUntilSignal(signalCtx, mgr, logger)
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for StartAll to invoke blocking Start")
	}

	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("serveUntilSignal err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serveUntilSignal did not return after signalCtx was canceled during StartAll")
	}
}
