//go:build integration

package mcpgateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/component"
	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	graphindex "github.com/c360studio/semengine/processor/graph-index"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	graphlexical "github.com/c360studio/semengine/processor/graph-lexical"
	graphquery "github.com/c360studio/semengine/processor/graph-query"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph/prefixlist"
	"github.com/c360studio/semsource/handler/cfgfile"
	"github.com/c360studio/semsource/internal/natstest"
	"github.com/c360studio/semsource/internal/testutil"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// graphToolComponent wires a gateway to a live test NATS client.
func graphToolComponent(t *testing.T, client *natsclient.Client) *Component {
	t.Helper()
	c := &Component{
		name:   "mcp-gateway",
		config: Config{Namespace: "acme", RequestTimeoutMs: 3000},
		client: client,
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	c.server = c.buildServer()
	return c
}

// realGraphQuery starts graph-ingest, graph-lexical and graph-query with no
// clustering (the Tier 0 shape) on a fresh JetStream server, and returns its
// client and a function writing an entity state to ENTITY_STATES.
func realGraphQuery(t *testing.T) (*natstest.Server, func(gtypes.EntityState)) {
	t.Helper()
	ctx := t.Context()
	// graph-ingest serves graph-query's batch read-back of the matched
	// entities; its default entity stream must exist for it to start.
	tc := natstest.New(t, natstest.WithJetStream(),
		natstest.WithStreams(natstest.Stream{Name: "ENTITY", Subjects: []string{"entity.>"}}))
	states, err := tc.Client.CreateKeyValueBucket(ctx, jetstream.KeyValueConfig{Bucket: gtypes.BucketEntityStates})
	if err != nil {
		t.Fatalf("create ENTITY_STATES: %v", err)
	}
	put := func(e gtypes.EntityState) {
		raw, err := gtypes.MarshalEntityState(&e)
		if err != nil {
			t.Fatalf("marshal %s: %v", e.ID, err)
		}
		if _, err := states.Put(ctx, e.ID, raw); err != nil {
			t.Fatalf("put %s: %v", e.ID, err)
		}
	}
	deps := component.Dependencies{NATSClient: tc.Client, MetricsRegistry: metric.NewMetricsRegistry()}
	startLifecycle(t, "graph-ingest", func() (component.Discoverable, error) {
		withRegistry := deps
		withRegistry.PayloadRegistry = payloadregistry.New()
		withRegistry.Platform = types.PlatformMeta{Org: "acme", Platform: "semsource"}
		return graphingest.CreateGraphIngest(json.RawMessage(`{}`), withRegistry)
	})
	startLifecycle(t, "graph-lexical", func() (component.Discoverable, error) {
		return graphlexical.CreateGraphLexical(json.RawMessage(`{}`), deps)
	})
	startLifecycle(t, "graph-query", func() (component.Discoverable, error) {
		return graphquery.CreateGraphQuery(json.RawMessage(`{}`), deps)
	})
	return tc, put
}

// TestIntegration_GraphSearchFallsBackWhenOneHundredEntitiesDoNotFit: the
// substrate reads every fetched match's entity in one batch before it fits its
// reply, so 100 commits that each touched 40 build files exceed the 1 MiB
// payload and the 100-match request is refused as response_too_large. The tool
// asks again at 25 and answers with 25 rows of 100, truncated, never an error
// (#809 review: a multi-module release history).
// spec: graphrag-access / One entity type does not fill the whole match list
func TestIntegration_GraphSearchFallsBackWhenOneHundredEntitiesDoNotFit(t *testing.T) {
	tc, put := realGraphQuery(t)
	now := time.Now().UTC()
	for n := range 100 {
		id := fmt.Sprintf("acme.semsource.repo.git.commit.%040x", n+1)
		triples := []message.Triple{{Subject: id, Predicate: source.DcTitle, Object: fmt.Sprintf("Update release version %d", n), Source: "test", Timestamp: now}}
		for m := range 40 {
			path := fmt.Sprintf("modules/service-%d/%s/build.gradle", m, strings.Repeat("nested-directory-level/", 12))
			triples = append(triples, message.Triple{Subject: id, Predicate: source.GitCommitTouches, Object: path, Source: "test", Timestamp: now})
		}
		put(gtypes.EntityState{ID: id, Triples: triples})
	}

	// The substrate's own refusal at 100, so the fallback is not tested against
	// a fixture too small to need it.
	raw, _ := json.Marshal(gtypes.GlobalSearchRequest{Query: "release version", Limit: gtypes.MaxSimilarityLimit})
	var refused error
	if !testutil.WaitFor(t, 15*time.Second, func() bool {
		_, refused = tc.Client.RequestClassified(t.Context(), "graph.query.searchGraph", raw, 3*time.Second)
		return prefixlist.IsResponseTooLarge(refused)
	}) {
		t.Fatalf("limit 100 was not refused as response_too_large; last error: %v", refused)
	}

	cs := connect(t, graphToolComponent(t, tc.Client))
	res := callTool(t, cs, "graph_search", map[string]any{"query": "release version"})
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		t.Fatalf("graph_search failed instead of falling back to 25: %s", text)
	}
	var out graphSearchResult
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(out.Matches) != maxGraphMatches || out.TotalMatches != 100 || !out.Truncated {
		t.Fatalf("matches=%d total=%d truncated=%v, want 25 of 100, truncated", len(out.Matches), out.TotalMatches, out.Truncated)
	}
}

// TestIntegration_GraphSearchAgainstRealGraphQuery drives graph_search through
// a real graph-query and graph-lexical with no clustering (the Tier 0 shape),
// so the request is decoded strictly and the reply is the pinned substrate's
// own. It proves the tool answers rather than refusing, ranks the word hits
// with their IDs, labels, and allowlisted values, and says the answer is NOT
// community-backed.
// spec: openspec/specs/graphrag-access/spec.md#Requirement: The surface is available at every tier
func TestIntegration_GraphSearchAgainstRealGraphQuery(t *testing.T) {
	tc, put := realGraphQuery(t)
	const (
		depID   = "acme.semsource.repo.config.dependency.guava"
		otherID = "acme.semsource.docs.web.doc.unrelated"
	)
	now := time.Now().UTC()
	fact := func(subject, predicate string, object any) message.Triple {
		return message.Triple{Subject: subject, Predicate: predicate, Object: object, Source: "test", Timestamp: now}
	}
	put(gtypes.EntityState{ID: depID, Triples: []message.Triple{
		fact(depID, source.DcTitle, "cobalt lantern routing library"),
		fact(depID, source.ConfigDepVersion, "33.0.0-jre"),
	}})
	put(gtypes.EntityState{ID: otherID, Triples: []message.Triple{
		fact(otherID, source.DcTitle, "an unrelated page"),
	}})

	cs := connect(t, graphToolComponent(t, tc.Client))
	var out graphSearchResult
	var last string
	answered := testutil.WaitFor(t, 15*time.Second, func() bool {
		res := callTool(t, cs, "graph_search", map[string]any{"query": "cobalt lantern routing"})
		last = res.Content[0].(*mcp.TextContent).Text
		if res.IsError {
			return false // the word index refuses index_not_ready until it has caught up
		}
		out = graphSearchResult{}
		return json.Unmarshal([]byte(last), &out) == nil && len(out.Matches) > 0
	})
	if !answered {
		t.Fatalf("graph_search never answered with matches; last result: %s", last)
	}

	if len(out.Matches) != 1 || out.TotalMatches != 1 || out.Truncated {
		t.Fatalf("matches = %+v total=%d truncated=%v, want exactly the guava dependency",
			out.Matches, out.TotalMatches, out.Truncated)
	}
	m := out.Matches[0]
	if m.ID != depID || m.Type != "dependency" || m.Label == "" || m.Relevance <= 0 {
		t.Errorf("match lost the substrate's ID, label, or score: %+v", m)
	}
	if m.Properties[source.ConfigDepVersion] != "33.0.0-jre" {
		t.Errorf("properties = %v, want the dependency version from the matched entity", m.Properties)
	}
	if out.Retrieval.CommunityBacked || out.Retrieval.Rung != rungEntitiesOnly {
		t.Errorf("a clustering-off answer was reported as community-backed: %+v", out.Retrieval)
	}
	if out.Answer == "" || out.Retrieval.AnswerSource != answerSourceTemplate {
		t.Errorf("answer=%q source=%q, want the substrate's template answer disclosed as such",
			out.Answer, out.Retrieval.AnswerSource)
	}
	if strings.Contains(last, source.DcTitle) {
		t.Errorf("graph_search leaked entity triples into the result: %s", last)
	}
}

// TestIntegration_GraphSearchUnreadableReplyDisclosesUnknown pins the request
// the tool sends (exactly the GlobalSearchRequest keys the substrate accepts)
// and that an unreadable reply lowers the disclosure rather than failing the
// call or claiming community backing.
// spec: graphrag-access / An answer discloses how far it escalated
// spec: graphrag-access / One entity type does not fill the whole match list
func TestIntegration_GraphSearchUnreadableReplyDisclosesUnknown(t *testing.T) {
	ctx := context.Background()
	tc := natstest.New(t)
	sub, err := tc.Client.SubscribeForRequests(ctx, "graph.query.searchGraph",
		func(_ context.Context, data []byte) ([]byte, error) {
			var req map[string]any
			if err := json.Unmarshal(data, &req); err != nil {
				return nil, err
			}
			want := map[string]any{"query": "how does readiness gating work", "limit": float64(gtypes.MaxSimilarityLimit)}
			if !jsonEqual(req, want) {
				t.Errorf("request = %v, want exactly %v", req, want)
			}
			return []byte(`not json at all`), nil
		})
	if err != nil {
		t.Fatalf("subscribe stub: %v", err)
	}
	t.Cleanup(func() { _ = sub.Unsubscribe() })

	cs := connect(t, graphToolComponent(t, tc.Client))
	res := callTool(t, cs, "graph_search", map[string]any{"query": "how does readiness gating work"})
	if res.IsError {
		t.Fatalf("an unreadable reply must not fail the call: %+v", res)
	}
	var out graphSearchResult
	if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &out); err != nil {
		t.Fatalf("unmarshal tool result: %v", err)
	}
	if out.Retrieval.Rung != rungUnknown || out.Retrieval.CommunityBacked || out.Retrieval.Note == "" {
		t.Errorf("disclosure = %+v, want the unknown rung, explained, never community-backed", out.Retrieval)
	}
}

// TestIntegration_GraphSearchCarriesHonouredEntityAnswer drives the tool end
// to end on a one-word reference the substrate answered beside zero word
// matches: the entity reaches the agent, honoured, with no triples leaked.
// spec: graphrag-access / An answer discloses how far it escalated
func TestIntegration_GraphSearchCarriesHonouredEntityAnswer(t *testing.T) {
	ctx := context.Background()
	tc := natstest.New(t)
	const reply = `{"data":{"text":{"level":0,"groups":[],"matches":[],"matched":0,"missing":0,
		"bodies_not_indexed":0,"truncated":false,"unreadable_groups":0,"answer":"Found 0 matching entities in 0 groups."},
		"entity":{"entity":{"id":"acme.semsource.repo.config.dependency.guava","triples":[
			{"subject":"acme.semsource.repo.config.dependency.guava","predicate":"dc.terms.title","object":"guava"}]},"kv_revision":3},
		"hints":[{"hint":"entity","detail":"guava","honoured":true}]},
		"indexed_revision":3,"producer":"graph-query"}`
	sub, err := tc.Client.SubscribeForRequests(ctx, "graph.query.searchGraph",
		func(context.Context, []byte) ([]byte, error) { return []byte(reply), nil })
	if err != nil {
		t.Fatalf("subscribe stub: %v", err)
	}
	t.Cleanup(func() { _ = sub.Unsubscribe() })

	cs := connect(t, graphToolComponent(t, tc.Client))
	res := callTool(t, cs, "graph_search", map[string]any{"query": "guava"})
	raw := res.Content[0].(*mcp.TextContent).Text
	var out graphSearchResult
	if res.IsError || json.Unmarshal([]byte(raw), &out) != nil {
		t.Fatalf("graph_search failed: %s", raw)
	}
	if out.Entity == nil || out.Entity.ID != "acme.semsource.repo.config.dependency.guava" || out.Entity.Label != "guava" {
		t.Fatalf("honoured entity answer lost: %s", raw)
	}
	if len(out.Hints) != 1 || !out.Hints[0].Honoured || len(out.Matches) != 0 {
		t.Errorf("hints=%+v matches=%d, want the honoured hint beside zero matches", out.Hints, len(out.Matches))
	}
	if strings.Contains(raw, `"triples"`) {
		t.Errorf("the entity answer leaked raw triples: %s", raw)
	}
}

// startLifecycle creates, initializes, and starts a substrate component, and
// stops it at cleanup.
func startLifecycle(t *testing.T, name string, create func() (component.Discoverable, error)) {
	t.Helper()
	d, err := create()
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	lc, ok := d.(component.LifecycleComponent)
	if !ok {
		t.Fatalf("%s is not a lifecycle component", name)
	}
	if err := lc.Initialize(); err != nil {
		t.Fatalf("%s Initialize: %v", name, err)
	}
	if err := lc.Start(t.Context()); err != nil {
		t.Fatalf("%s Start: %v", name, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := lc.Stop(ctx); err != nil {
			t.Errorf("%s Stop: %v", name, err)
		}
	})
}

// TestIntegration_GraphSearchListsOnlyDeclaredDependencies runs the added
// dependency rows through the real listing: go.mod dependencies as the config
// handler records them, read back by pattern from a real graph-ingest. The one
// marked stale is left out.
// spec: graphrag-access / A dependency question lists the dependencies it names
func TestIntegration_GraphSearchListsOnlyDeclaredDependencies(t *testing.T) {
	tc, put := realGraphQuery(t)
	dir := t.TempDir()
	mod := "module example.com/app\n\ngo 1.27\n\nrequire (\n\tgithub.com/c360studio/semengine v0.1.0\n\tgithub.com/c360studio/semstreams v1.0.0\n\tgithub.com/google/uuid v1.6.0\n)\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o600); err != nil {
		t.Fatal(err)
	}
	states, err := cfgfile.New(nil).IngestEntityStates(t.Context(), configDir{dir}, entityid.Authority{Org: "acme", Platform: "semsource"})
	if err != nil {
		t.Fatalf("ingest go.mod: %v", err)
	}
	written := 0
	for _, s := range states {
		e := gtypes.EntityState{ID: s.ID, Triples: s.Triples}
		if entityTypeSegment(e.ID) == "dependency" {
			written++
			if dependencyName(e) == "github.com/c360studio/semstreams" {
				e = markedStale(e)
			}
		}
		for i := range e.Triples { // the publisher stamps what the handler records
			e.Triples[i].Source, e.Triples[i].Timestamp = "test", time.Now().UTC()
		}
		put(e)
	}
	if written != 3 {
		t.Fatalf("the handler recorded %d dependencies, want 3", written)
	}

	cs := connect(t, graphToolComponent(t, tc.Client))
	var out graphSearchResult
	var last string
	if !testutil.WaitFor(t, 15*time.Second, func() bool {
		res := callTool(t, cs, "graph_search", map[string]any{"query": r05})
		last = res.Content[0].(*mcp.TextContent).Text
		out = graphSearchResult{}
		return !res.IsError && json.Unmarshal([]byte(last), &out) == nil && out.DependencyMatches != nil && out.DependencyMatches.Matched > 0
	}) {
		t.Fatalf("graph_search never listed a dependency; last result: %s", last)
	}
	d := out.DependencyMatches
	if d.Matched != 1 || d.Shown != 1 || d.Error != "" {
		t.Fatalf("dependency_matches = %+v, want the one declared dependency: %s", d, last)
	}
	row := out.Matches[len(out.Matches)-1]
	if row.Properties[source.ConfigDepName] != "github.com/c360studio/semengine" || row.Properties[source.ConfigDepVersion] != "v0.1.0" || row.Repository == "" {
		t.Errorf("added row = %+v, want semengine v0.1.0 with its repository", row)
	}
}

// TestIntegration_DependenciesOfReadsTheStoredEdges runs dependencies_of over
// the real listing and batch read of graph-ingest: a Go module and an npm
// package as the config handler records them.
// spec: graphrag-access / A project's declared dependencies are listed on request
func TestIntegration_DependenciesOfReadsTheStoredEdges(t *testing.T) {
	tc, put := realGraphQuery(t)
	g := indexed(t, map[string]string{
		"svc/go.mod":       "module m.org/svc\n\ngo 1.27\n\nrequire (\n\ta.org/a v1.0.0\n\tb.org/b v1.2.0 // indirect\n)\n",
		"web/package.json": `{"name":"site","devDependencies":{"vite":"^7.0.0"}}`,
	})
	for _, e := range g.entities {
		for i := range e.Triples { // the publisher stamps what the handler records
			e.Triples[i].Source, e.Triples[i].Timestamp = "test", time.Now().UTC()
		}
		put(e)
	}

	cs := connect(t, graphToolComponent(t, tc.Client))
	for asked, want := range map[string]string{
		"svc": "svc go.mod: a.org/a@v1.0.0()", "site": "web package.json: vite@^7.0.0(dev)",
	} {
		var out dependenciesResult
		var last string
		if !testutil.WaitFor(t, 15*time.Second, func() bool {
			res := callTool(t, cs, "graph_search", map[string]any{"dependencies_of": asked})
			last = res.Content[0].(*mcp.TextContent).Text
			out = dependenciesResult{}
			return !res.IsError && json.Unmarshal([]byte(last), &out) == nil && len(out.Projects) == 1
		}) {
			t.Fatalf("dependencies_of %q never listed its project; last result: %s", asked, last)
		}
		if got := said(out); len(got) != 1 || got[0] != want {
			t.Errorf("dependencies_of %q = %q, want %q", asked, got, want)
		}
	}
}

// TestIntegration_GraphSearchReturnsTheEntityAnIDNames runs the entity hint
// through the real graph-query, graph-index and graph-ingest: a question that
// is one full ID comes back as that entity, its hint honoured. The substrate
// is asked first, so a failure here is the gateway's (#974).
// spec: graphrag-access / An answer discloses how far it escalated
func TestIntegration_GraphSearchReturnsTheEntityAnIDNames(t *testing.T) {
	tc, put := realGraphQuery(t)
	startLifecycle(t, "graph-index", func() (component.Discoverable, error) {
		return graphindex.CreateGraphIndex(json.RawMessage(`{}`),
			component.Dependencies{NATSClient: tc.Client, MetricsRegistry: metric.NewMetricsRegistry()})
	})
	const id = "acme.semsource.repo.config.project.sensorhub-h2"
	now := time.Now().UTC()
	put(gtypes.EntityState{ID: id, Triples: []message.Triple{
		{Subject: id, Predicate: source.DcTitle, Object: "sensorhub-h2", Source: "test", Timestamp: now},
		{Subject: id, Predicate: source.ConfigProjectBuild, Object: "gradle", Source: "test", Timestamp: now},
	}})

	request, err := json.Marshal(gtypes.GlobalSearchRequest{Query: id})
	if err != nil {
		t.Fatal(err)
	}
	var substrate string
	if !testutil.WaitFor(t, 20*time.Second, func() bool {
		raw, err := tc.Client.RequestClassified(t.Context(), "graph.query.searchGraph", request, 3*time.Second)
		substrate = fmt.Sprintf("%s (error: %v)", raw, err)
		var reply graphSearchReply
		return err == nil && json.Unmarshal(raw, &reply) == nil && len(reply.Data.Hints) == 1 && reply.Data.Hints[0].Honoured
	}) {
		t.Fatalf("the substrate never honoured the entity hint; last reply: %s", substrate)
	}

	res := callTool(t, connect(t, graphToolComponent(t, tc.Client)), "graph_search", map[string]any{"query": id})
	text := res.Content[0].(*mcp.TextContent).Text
	var out graphSearchResult
	if res.IsError || json.Unmarshal([]byte(text), &out) != nil {
		t.Fatalf("graph_search failed: %s", text)
	}
	if out.Entity == nil || out.Entity.ID != id || out.Entity.Label != "sensorhub-h2" || out.Entity.Repository != "repo" ||
		out.Entity.Properties[source.ConfigProjectBuild] != "gradle" {
		t.Errorf("entity = %+v, want %s with its label and values; the substrate sent %s", out.Entity, id, substrate)
	}
	if len(out.Hints) != 1 || out.Hints[0].Hint != hintEntity || !out.Hints[0].Honoured {
		t.Errorf("hints = %+v, want the entity hint honoured", out.Hints)
	}
}
