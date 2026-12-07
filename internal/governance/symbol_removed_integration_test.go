//go:build integration

package governance

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	semgraph "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/entityid"
	semsourcegraph "github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/natstest"
	astsource "github.com/c360studio/semsource/processor/ast-source"
	"github.com/c360studio/semsource/processor/supersession"
	semsourceast "github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// TestIntegration_SymbolRemovedFromLiveFile proves #458 over a real graph stack
// and a real ast-source: a function deleted from a watched file that stays is
// marked symbol_removed by the staleness pass once the file's reindexed
// contains set lands, its live sibling is not, and restoring the function
// clears the marker.
//
// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestIntegration_SymbolRemovedFromLiveFile(t *testing.T) {
	ctx := context.Background()
	tc := natstest.New(t,
		natstest.WithJetStream(),
		natstest.WithStreams(natstest.Stream{Name: "GRAPH", Subjects: []string{"graph.ingest.entity"}}),
	)
	if _, err := BootstrapStandalone(nil); err != nil {
		t.Fatalf("BootstrapStandalone() error = %v", err)
	}
	reg := payloadregistry.New()
	if err := semsourcegraph.RegisterPayloads(reg); err != nil {
		t.Fatalf("RegisterPayloads() error = %v", err)
	}
	mr := metric.NewMetricsRegistry()
	ingest := startGraphIngest(t, ctx, tc.Client, reg, mr)
	t.Cleanup(func() { _ = stopWithin(5*time.Second, ingest.Stop) })
	index := startGraphIndex(t, ctx, tc.Client, mr)
	t.Cleanup(func() { _ = stopWithin(5*time.Second, index.Stop) })
	q := startGraphQuery(t, ctx, tc.Client, mr)
	t.Cleanup(func() { _ = stopWithin(5*time.Second, q.Stop) })
	platform := types.PlatformMeta{Org: "acme", Platform: "test-a1b2c3"}

	const org, project, instance = "acme", "svc", "ast-source-svc"
	root := t.TempDir()
	qPath := filepath.Join(root, "q.go")
	const both = "package pkg\n\nfunc A() int {\n\treturn 1\n}\n\nfunc B() int {\n\treturn 2\n}\n"
	const onlyA = "package pkg\n\nfunc A() int {\n\treturn 1\n}\n"
	writeSource(t, qPath, both)

	astCfg, _ := json.Marshal(map[string]any{
		"watch_paths":    []map[string]any{{"path": root, "org": org, "project": project, "languages": []string{"go"}}},
		"instance_name":  instance,
		"watch_enabled":  true,
		"index_interval": "", // passes are triggered below, after each edit has landed
	})
	disc, err := astsource.NewComponent(astCfg, component.Dependencies{NATSClient: tc.Client, Platform: platform})
	if err != nil {
		t.Fatalf("ast-source NewComponent: %v", err)
	}
	astComp := disc.(*astsource.Component)
	if err := astComp.Initialize(); err != nil {
		t.Fatalf("ast-source Initialize: %v", err)
	}
	if err := astComp.Start(ctx); err != nil {
		t.Fatalf("ast-source Start: %v", err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, astComp.Stop) })

	scfg, _ := json.Marshal(map[string]any{"max_entities": 1000})
	sdisc, err := supersession.NewComponent(scfg, component.Dependencies{NATSClient: tc.Client, Platform: platform})
	if err != nil {
		t.Fatalf("supersession NewComponent: %v", err)
	}
	scomp := sdisc.(*supersession.Component)
	if err := scomp.Start(ctx); err != nil {
		t.Fatalf("supersession Start: %v", err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, scomp.Stop) })

	system := entityid.ScopedSystemSlug(project, "")
	prefix := org + ".test-a1b2c3." + system + ".golang"
	var file, a, b *semgraph.EntityState
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		ents := prefixAll(ctx, tc.Client, prefix)
		file, a, b = pickFileEntity(ents, "q.go"), pickByNameVersion(ents, "A", ""), pickByNameVersion(ents, "B", "")
		if file != nil && a != nil && b != nil && listsChild(file, b.ID) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if file == nil || a == nil || b == nil {
		t.Fatalf("not all entities indexed: file=%v A=%v B=%v", file != nil, a != nil, b != nil)
	}

	pass := func() {
		t.Helper()
		if _, err := semsourcegraph.PublishLifecycleTrigger(ctx, tc.Client, semsourcegraph.LifecycleRunRequest{
			Org: org, Systems: []string{system}, RootPath: root,
			Reason: semsourcegraph.LifecycleReasonPathMissing,
			Owner:  semsourcegraph.LifecycleOwner(instance, root),
		}); err != nil {
			t.Fatalf("trigger lifecycle pass: %v", err)
		}
	}

	// Delete B from q.go; q.go stays. Once the file's reindexed contains set
	// omits B, a pass marks B and leaves A.
	writeSource(t, qPath, onlyA)
	waitContains(t, ctx, tc.Client, file.ID, b.ID, false, 20*time.Second)
	pass()
	waitTriple(t, ctx, tc.Client, b.ID, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonSymbolRemoved, 20*time.Second)
	if e, ok := fetchEntity(ctx, tc.Client, a.ID); !ok {
		t.Errorf("A was not retained")
	} else if countObject(e, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonSymbolRemoved) > 0 {
		t.Errorf("live A was marked symbol_removed")
	}

	// Restore B: once the file lists it again, a pass clears the marker.
	writeSource(t, qPath, both)
	waitContains(t, ctx, tc.Client, file.ID, b.ID, true, 20*time.Second)
	pass()
	waitPredicateAbsent(t, ctx, tc.Client, b.ID, source.EntityLifecycleStale, 20*time.Second)
}

func writeSource(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// pickFileEntity returns the AST file entity at root-relative path, or nil.
func pickFileEntity(ents []semgraph.EntityState, path string) *semgraph.EntityState {
	for i := range ents {
		var isFile, atPath bool
		for _, tr := range ents[i].Triples {
			switch tr.Predicate {
			case semsourceast.CodeType:
				isFile = tr.Object == string(semsourceast.TypeFile)
			case semsourceast.CodePath:
				atPath = tr.Object == path
			}
		}
		if isFile && atPath {
			return &ents[i]
		}
	}
	return nil
}

// listsChild reports whether parent carries a contains edge to child.
func listsChild(parent *semgraph.EntityState, child string) bool {
	for _, tr := range parent.Triples {
		if tr.Predicate == semsourceast.CodeContains && tr.Object == child {
			return true
		}
	}
	return false
}

// waitContains polls until parent's contains edges do (want) or do not list
// child, or fails the test after timeout.
func waitContains(t *testing.T, ctx context.Context, qc *natsclient.Client, parent, child string, want bool, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if e, ok := fetchEntity(ctx, qc, parent); ok && listsChild(e, child) == want {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("%s contains %s = %v not reached after %s", parent, child, want, timeout)
}
