//go:build integration

package governance

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/entityid"
	semsourcegraph "github.com/c360studio/semsource/graph"
	dochandler "github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/internal/natstest"
	"github.com/c360studio/semsource/internal/testutil"
	astsource "github.com/c360studio/semsource/processor/ast-source"
	docsource "github.com/c360studio/semsource/processor/doc-source"
	"github.com/c360studio/semsource/processor/supersession"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// TestIntegration_ASTSweepDoesNotMarkLiveDocsOfSharedProject is the #286
// probe, kept: an AST source at <root> and a docs source at <root>/docs share
// one project, so one system slug. The AST source's periodic sweeps must not
// mark the live document stale — its path is relative to the docs root and
// means nothing under the AST root.
//
// Synchronized, not slept: the test observes the AST source's own lifecycle
// requests on the trigger subject (the boot sweep's, then one a new file
// forces), and once two have been sent it queues one more AST-shaped pass and
// a docs-shaped control. One worker runs queued passes in order, so the
// control's marker shows what the passes before it did.
// spec: openspec/specs/entity-staleness/spec.md#Requirement: A staleness sweep judges only the entities its own root produced
func TestIntegration_ASTSweepDoesNotMarkLiveDocsOfSharedProject(t *testing.T) {
	ctx := context.Background()
	tc, deps := startLifecycleStack(t, ctx)

	const org, project = "acme", "svc"
	root := t.TempDir()
	docs := filepath.Join(root, "docs")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "live.go"), []byte("package pkg\n\nfunc Live() int {\n\treturn 1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docs, "a.md"), []byte("# A\n\nStill here.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	startDocSource(t, ctx, deps, org, project, docs)

	system := entityid.ScopedSystemSlug(project, "")
	docID := docEntityID(t, system, "a.md")
	if waitForEntityState(t, ctx, tc.Client, docID, 30*time.Second) == nil {
		t.Fatalf("document %s never reached ENTITY_STATES", docID)
	}

	// The stamp and the sweep must agree on the owner key, or no sweep would
	// ever judge this document.
	if stored, ok := fetchEntity(ctx, tc.Client, docID); !ok ||
		tripleObject(stored.Triples, source.EntityLifecycleOwner) != semsourcegraph.LifecycleOwner("doc-source-svc", docs) {
		t.Fatalf("document %s does not carry its root's owner fact", docID)
	}

	// Count the AST source's own lifecycle requests. A plain subscriber sees
	// every request without answering it; supersession still replies.
	var astSweeps atomic.Int32
	observer, err := tc.Client.Subscribe(ctx, semsourcegraph.LifecycleTriggerSubject, func(_ context.Context, m *nats.Msg) {
		var req semsourcegraph.LifecycleRunRequest
		if json.Unmarshal(m.Data, &req) == nil && req.RootPath == root {
			astSweeps.Add(1)
		}
	})
	if err != nil {
		t.Fatalf("observe lifecycle trigger: %v", err)
	}
	t.Cleanup(func() { _ = observer.Unsubscribe() })

	astCfg, _ := json.Marshal(map[string]any{
		"watch_paths":    []map[string]any{{"path": root, "org": org, "project": project, "languages": []string{"go"}}},
		"instance_name":  "ast-source-svc",
		"watch_enabled":  true,
		"index_interval": "1s",
	})
	ad, err := astsource.NewComponent(astCfg, deps)
	if err != nil {
		t.Fatal(err)
	}
	astComp := ad.(*astsource.Component)
	if err := astComp.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := astComp.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, astComp.Stop) })

	// An idle source runs the pass only on its first sweep after boot (#438),
	// so a new file forces the second: by the time it is sent, the first has
	// long been received.
	if !testutil.WaitFor(t, 30*time.Second, func() bool { return astSweeps.Load() >= 1 }) {
		t.Fatalf("the AST source sent no lifecycle sweep after boot")
	}
	if err := os.WriteFile(filepath.Join(root, "more.go"), []byte("package pkg\n\nfunc More() int {\n\treturn 2\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !testutil.WaitFor(t, 30*time.Second, func() bool { return astSweeps.Load() >= 2 }) {
		t.Fatalf("the AST source sent %d lifecycle sweeps, want at least 2", astSweeps.Load())
	}
	// A trigger reply means queued, not done (#439), so the passes are judged
	// by the state they leave. One worker runs them in the order they were
	// accepted: the AST-shaped pass, then a docs-shaped control pass under the
	// wrong root, with its own reason. The control marks the live document
	// only if no earlier pass did, and a marker never changes reason once set,
	// so a file_deleted marker shows the AST-shaped pass and the AST source's
	// own path_missing sweeps left the document alone.
	if _, err := semsourcegraph.PublishLifecycleTrigger(ctx, tc.Client, semsourcegraph.LifecycleRunRequest{
		Org: org, Systems: []string{system}, RootPath: root,
		Reason: semsourcegraph.LifecycleReasonPathMissing, Owner: semsourcegraph.LifecycleOwner("ast-source-svc", root),
	}); err != nil {
		t.Fatalf("AST-shaped pass: %v", err)
	}
	docsRequest := func(docsRoot, reason string) {
		t.Helper()
		if _, err := semsourcegraph.PublishLifecycleTrigger(ctx, tc.Client, semsourcegraph.LifecycleRunRequest{
			Org: org, Systems: []string{system}, RootPath: docsRoot,
			Reason: reason, Owner: semsourcegraph.LifecycleOwner("doc-source-svc", docs),
		}); err != nil {
			t.Fatalf("docs-shaped pass under %s: %v", docsRoot, err)
		}
	}
	docsRequest(filepath.Join(root, "nowhere"), semsourcegraph.LifecycleReasonFileDeleted)
	waitTriple(t, ctx, tc.Client, docID, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonFileDeleted, 30*time.Second)
	if e, ok := fetchEntity(ctx, tc.Client, docID); !ok || countObject(e, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonPathMissing) != 0 {
		t.Fatalf("live document %s was marked stale by another root's sweep; its file %s still exists", docID, filepath.Join(docs, "a.md"))
	}

	// A docs pass under the right root clears the marker. It runs after the
	// control pass has finished, so the control pass's judgements are all in:
	// it must not have touched the code entities, which answer to the AST root.
	docsRequest(docs, semsourcegraph.LifecycleReasonFileDeleted)
	waitPredicateAbsent(t, ctx, tc.Client, docID, source.EntityLifecycleStale, 30*time.Second)
	live := pickByNameVersion(prefixAll(ctx, tc.Client, org+".test-a1b2c3."+system+".golang"), "Live", "")
	if live == nil {
		t.Fatal("code entity Live not readable")
	}
	if hasStaleMarker(live.Triples) {
		t.Fatalf("a docs pass marked code entity %s, which answers only to the AST root", live.ID)
	}
}

func hasStaleMarker(triples []message.Triple) bool {
	for _, tr := range triples {
		if tr.Predicate == source.EntityLifecycleStale {
			return true
		}
	}
	return false
}

func tripleObject(triples []message.Triple, predicate string) any {
	for _, tr := range triples {
		if tr.Predicate == predicate {
			return tr.Object
		}
	}
	return nil
}

// startLifecycleStack starts graph-ingest, graph-index, graph-query and the
// supersession (lifecycle) component on a fresh broker.
func startLifecycleStack(t *testing.T, ctx context.Context) (*natstest.Server, component.Dependencies) {
	t.Helper()
	tc := natstest.New(t, natstest.WithJetStream(),
		natstest.WithStreams(natstest.Stream{Name: "GRAPH", Subjects: []string{"graph.ingest.entity"}}))
	if _, err := BootstrapStandalone(nil); err != nil {
		t.Fatal(err)
	}
	reg := payloadregistry.New()
	if err := semsourcegraph.RegisterPayloads(reg); err != nil {
		t.Fatal(err)
	}
	mr := metric.NewMetricsRegistry()
	ingest := startGraphIngest(t, ctx, tc.Client, reg, mr)
	t.Cleanup(func() { _ = stopWithin(5*time.Second, ingest.Stop) })
	index := startGraphIndex(t, ctx, tc.Client, mr)
	t.Cleanup(func() { _ = stopWithin(5*time.Second, index.Stop) })
	q := startGraphQuery(t, ctx, tc.Client, mr)
	t.Cleanup(func() { _ = stopWithin(5*time.Second, q.Stop) })

	deps := component.Dependencies{NATSClient: tc.Client, Platform: types.PlatformMeta{Org: "acme", Platform: "test-a1b2c3"}}
	scfg, _ := json.Marshal(map[string]any{"max_entities": 1000})
	sd, err := supersession.NewComponent(scfg, deps)
	if err != nil {
		t.Fatal(err)
	}
	scomp := sd.(*supersession.Component)
	if err := scomp.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, scomp.Stop) })
	return tc, deps
}

// startDocSource starts one non-watching doc-source instance, "doc-source-svc",
// over paths.
func startDocSource(t *testing.T, ctx context.Context, deps component.Dependencies, org, project string, paths ...string) {
	t.Helper()
	docCfg, _ := json.Marshal(map[string]any{
		"paths": paths, "org": org, "project": project,
		"watch_enabled": false, "instance_name": "doc-source-svc",
	})
	dd, err := docsource.NewComponent(docCfg, deps)
	if err != nil {
		t.Fatalf("doc-source NewComponent: %v", err)
	}
	docComp := dd.(*docsource.Component)
	if err := docComp.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := docComp.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, docComp.Stop) })
}

// TestIntegration_TwoDocsRootsOfOneProjectAreRefused replaces the #293
// cross-mark probe: one doc-source instance over two roots of one project is
// refused at config time now (#349), so no such sweep can run.
// spec: openspec/specs/entity-identity-safety/spec.md#Requirement: Sources that would share an entity-ID system are refused
func TestIntegration_TwoDocsRootsOfOneProjectAreRefused(t *testing.T) {
	base := t.TempDir()
	cfg, _ := json.Marshal(map[string]any{
		"paths": []string{filepath.Join(base, "a"), filepath.Join(base, "b")}, "org": "acme", "project": "svc",
		"watch_enabled": false, "instance_name": "doc-source-svc",
	})
	_, err := docsource.NewComponent(cfg, component.Dependencies{Platform: types.PlatformMeta{Org: "acme", Platform: "test-a1b2c3"}})
	if err == nil || !strings.Contains(err.Error(), `would share entity-ID system "svc"`) {
		t.Fatalf("doc-source NewComponent over two roots of one project: err = %v, want a refusal", err)
	}
}

// TestIntegration_OverlappingDocsRootsRetractBothViews is the #293 review's
// second case: one watched doc-source over [root, root/sub]. A file under
// root/sub is ingested twice — sub/a.md owned by root and a.md owned by
// root/sub — so its deletion must sweep both roots, and both documents and
// their passages must end up stale. Sweeping only the first containing root
// would leave the inner root's view current indefinitely. Since #349 the two
// roots carry no project, so each mints under its own path-derived system;
// under one project the component is refused.
// spec: openspec/specs/entity-staleness/spec.md#Requirement: A staleness sweep judges only the entities its own root produced
func TestIntegration_OverlappingDocsRootsRetractBothViews(t *testing.T) {
	ctx := context.Background()
	tc, deps := startLifecycleStack(t, ctx)

	const org = "acme"
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "a.md")
	if err := os.WriteFile(file, []byte("# A\n\nFirst.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	shared, _ := json.Marshal(map[string]any{
		"paths": []string{root, sub}, "org": org, "project": "svc",
		"watch_enabled": true, "instance_name": "doc-source-svc",
	})
	if _, err := docsource.NewComponent(shared, deps); err == nil {
		t.Fatal("doc-source over overlapping roots of one project was admitted (#349)")
	}
	docCfg, _ := json.Marshal(map[string]any{
		"paths": []string{root, sub}, "org": org,
		"watch_enabled": true, "instance_name": "doc-source-svc",
	})
	dd, err := docsource.NewComponent(docCfg, deps)
	if err != nil {
		t.Fatalf("doc-source NewComponent: %v", err)
	}
	docComp := dd.(*docsource.Component)
	if err := docComp.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := docComp.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, docComp.Stop) })

	outer := docEntityID(t, entityid.SystemSlug(root), "sub/a.md")
	inner := docEntityID(t, entityid.SystemSlug(sub), "a.md")
	if outer == inner {
		t.Fatalf("fixture drift: the two views must have distinct IDs, both %s", outer)
	}
	for _, id := range []string{outer, inner} {
		if waitForEntityState(t, ctx, tc.Client, id, 30*time.Second) == nil {
			t.Fatalf("document %s never reached ENTITY_STATES", id)
		}
	}

	// Prove both watchers are armed before the delete: an edit must reach both
	// views as a new title.
	if err := os.WriteFile(file, []byte("# Edited\n\nSecond.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	titled := func(id string) bool {
		e, ok := fetchEntity(ctx, tc.Client, id)
		return ok && tripleObject(e.Triples, source.DcTitle) == "Edited"
	}
	if !testutil.WaitFor(t, 30*time.Second, func() bool { return titled(outer) && titled(inner) }) {
		t.Fatal("the watchers never republished both views of the edited file")
	}

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	stale := func(id string) bool {
		e, ok := fetchEntity(ctx, tc.Client, id)
		return ok && hasStaleMarker(e.Triples)
	}
	if !testutil.WaitFor(t, 30*time.Second, func() bool { return stale(outer) && stale(inner) }) {
		t.Fatalf("after deletion: %s stale=%v, %s stale=%v; want both views retracted",
			outer, stale(outer), inner, stale(inner))
	}
	for _, id := range []string{outer, inner} {
		// The first passage encodes "<path>#0000": '#' is "_23".
		passage := strings.Replace(id, ".web.doc.", ".web.chunk.", 1) + "_230000"
		if !stale(passage) {
			t.Errorf("passage %s of a deleted document carries no stale marker", passage)
		}
	}
}

// docEntityID is the ID the doc pipeline gives logicalPath under system. It is
// a lookup key here, not the assertion: these fixtures always fit the limit.
func docEntityID(t *testing.T, system, logicalPath string) string {
	t.Helper()
	id, err := dochandler.DocumentEntityID(fixtureAuthority(), system, logicalPath)
	if err != nil {
		t.Fatalf("DocumentEntityID(%q, %q): %v", system, logicalPath, err)
	}
	return id
}
