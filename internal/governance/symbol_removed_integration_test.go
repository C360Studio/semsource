//go:build integration

package governance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	semgraph "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/pkg/fusion"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/entityid"
	semsourcegraph "github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/natstest"
	astsource "github.com/c360studio/semsource/processor/ast-source"
	codecontext "github.com/c360studio/semsource/processor/code-context"
	"github.com/c360studio/semsource/processor/supersession"
	semsourceast "github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// TestIntegration_SymbolRemovedFromLiveFile proves #458 over a real graph stack
// and a real ast-source with periodic indexing off: a function deleted from a
// watched file that stays is marked symbol_removed by the pass the watcher's
// edit triggers, its live sibling is not, and restoring the function
// clears the marker.
//
// spec: entity-staleness / A symbol removed from a file that still exists goes stale
// spec: rust-symbol-extraction / Rust sources contribute code symbols
func TestIntegration_SymbolRemovedFromLiveFile(t *testing.T) {
	t.Run("go", func(t *testing.T) {
		symbolRemovedFromLiveFile(t, "go", "golang", "q.go",
			"package pkg\n\nfunc A() int {\n\treturn 1\n}\n\nfunc B() int {\n\treturn 2\n}\n",
			"package pkg\n\nfunc A() int {\n\treturn 1\n}\n")
	})
	t.Run("rust", func(t *testing.T) {
		symbolRemovedFromLiveFile(t, "rust", "rust", "q.rs", "fn A() -> u8 { 1 }\n\nfn B() -> u8 { 2 }\n", "fn A() -> u8 { 1 }\n")
	})
}

func symbolRemovedFromLiveFile(t *testing.T, lang, domain, name, both, onlyA string) {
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
	qPath := filepath.Join(root, name)
	writeSource(t, qPath, both)

	astCfg, _ := json.Marshal(map[string]any{
		"watch_paths":    []map[string]any{{"path": root, "org": org, "project": project, "languages": []string{lang}}},
		"instance_name":  instance,
		"watch_enabled":  true,
		"index_interval": "", // no sweep: only the watcher's own triggers run the pass (#458 round 1, finding 2)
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
	prefix := org + ".test-a1b2c3." + system + "." + domain
	var file, a, b *semgraph.EntityState
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		ents := prefixAll(ctx, tc.Client, prefix)
		file, a, b = pickFileEntity(ents, name), pickByNameVersion(ents, "A", ""), pickByNameVersion(ents, "B", "")
		if file != nil && a != nil && b != nil && listsChild(file, b.ID) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if file == nil || a == nil || b == nil {
		t.Fatalf("not all entities indexed: file=%v A=%v B=%v", file != nil, a != nil, b != nil)
	}

	awaitRootWatching(t, ctx, tc.Client, root, lang, org+".test-a1b2c3."+system)

	// Delete B from q.go; q.go stays. The watcher's edit triggers the pass
	// (#458 D2); nothing else is requested, and no sweep runs.
	writeSource(t, qPath, onlyA)
	waitContains(t, ctx, tc.Client, file.ID, b.ID, false, 20*time.Second)
	waitTriple(t, ctx, tc.Client, b.ID, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonSymbolRemoved, 20*time.Second)
	if e, ok := fetchEntity(ctx, tc.Client, a.ID); !ok {
		t.Errorf("A was not retained")
	} else if countObject(e, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonSymbolRemoved) > 0 {
		t.Errorf("live A was marked symbol_removed")
	}

	// Restore B through the watcher alone: its pass clears the marker.
	writeSource(t, qPath, both)
	waitContains(t, ctx, tc.Client, file.ID, b.ID, true, 20*time.Second)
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

// TestIntegration_SymbolReasonFollowsTheFile is #458's D1 acceptance case,
// through code-context's exact lookup over NATS: for one retained handle, `Run`
// is found after its file is deleted, not found after the file is recreated
// without it, and found again after a second deletion. Visibility follows the
// marker's reason (D4), so the reason must follow the file.
//
// spec: entity-staleness / A symbol removed from a file that still exists goes stale
// spec: fusion-gateway / Code answers leave out symbols removed from a live file
// spec: rust-symbol-extraction / Rust sources contribute code symbols
func TestIntegration_SymbolReasonFollowsTheFile(t *testing.T) {
	t.Run("go", func(t *testing.T) {
		symbolReasonFollowsTheFile(t, "go", "golang", "go",
			"package pkg\n\nfunc Run() int {\n\treturn 1\n}\n\nfunc Other() int {\n\treturn 2\n}\n",
			"package pkg\n\nfunc Other() int {\n\treturn 2\n}\n", "package pkg\n\nfunc Sibling() {}\n")
	})
	t.Run("rust", func(t *testing.T) {
		symbolReasonFollowsTheFile(t, "rust", "rust", "rs", "fn Run() -> u8 { 1 }\n\nfn Other() -> u8 { 2 }\n",
			"fn Other() -> u8 { 2 }\n", "fn Sibling() {}\n")
	})
}

func symbolReasonFollowsTheFile(t *testing.T, lang, domain, ext, both, onlyOther, sibling string) {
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
	name := "q." + ext
	qPath := filepath.Join(root, name)
	writeSource(t, qPath, both)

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

	astCfg, _ := json.Marshal(map[string]any{
		"watch_paths":    []map[string]any{{"path": root, "org": org, "project": project, "languages": []string{lang}}},
		"instance_name":  instance,
		"watch_enabled":  true,
		"index_interval": "", // no sweep: only the watcher's own triggers run the pass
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

	system := entityid.ScopedSystemSlug(project, "")
	ccfg, _ := json.Marshal(map[string]any{"lens": "code", "source_systems": []string{system}, "semantic_enabled": false})
	cdisc, err := codecontext.NewComponent(ccfg, component.Dependencies{NATSClient: tc.Client, Platform: platform})
	if err != nil {
		t.Fatalf("code-context NewComponent: %v", err)
	}
	ccomp := cdisc.(*codecontext.Component)
	if err := ccomp.Start(ctx); err != nil {
		t.Fatalf("code-context Start: %v", err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, ccomp.Stop) })

	prefix := org + ".test-a1b2c3." + system + "." + domain
	var file, run *semgraph.EntityState
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		ents := prefixAll(ctx, tc.Client, prefix)
		file, run = pickFileEntity(ents, name), pickByNameVersion(ents, "Run", "")
		if file != nil && run != nil && listsChild(file, run.ID) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if file == nil || run == nil {
		t.Fatalf("not indexed: file=%v Run=%v", file != nil, run != nil)
	}
	waitLookup(t, ctx, tc.Client, "Run", run.ID, true, 20*time.Second)
	awaitRootWatching(t, ctx, tc.Client, root, lang, org+".test-a1b2c3."+system)

	// 1. Delete q.go: the watch delete's pass marks Run with a filesystem
	// reason, and Run is still found by name (Tier 0's deletion contract).
	if err := os.Remove(qPath); err != nil {
		t.Fatalf("remove q.go: %v", err)
	}
	waitTriple(t, ctx, tc.Client, run.ID, source.EntityLifecycleStale, source.LifecycleReasonFileDeleted, 20*time.Second)
	waitLookup(t, ctx, tc.Client, "Run", run.ID, true, 20*time.Second)

	// 2. Recreate q.go without Run: the watcher's create triggers the pass,
	// which turns Run's reason to symbol_removed; the name stops being found.
	writeSource(t, qPath, onlyOther)
	waitContains(t, ctx, tc.Client, file.ID, run.ID, false, 20*time.Second)
	waitTriple(t, ctx, tc.Client, run.ID, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonSymbolRemoved, 20*time.Second)
	waitLookup(t, ctx, tc.Client, "Run", run.ID, false, 20*time.Second)

	// 3. Delete q.go again: Run takes the filesystem reason back and is found.
	if err := os.Remove(qPath); err != nil {
		t.Fatalf("remove q.go again: %v", err)
	}
	// A sibling edit at the same moment runs its own pass. The delete's pass
	// is sent first, so this rarely orders the sibling's first; the reverse
	// order is TestDecideRequest_ObservedDeleteNamesTheReasonInEitherOrder,
	// and on this stack the delete request delayed 2 s (#458 round 2, 3).
	writeSource(t, filepath.Join(root, "s."+ext), sibling)
	waitTriple(t, ctx, tc.Client, run.ID, source.EntityLifecycleStale, source.LifecycleReasonFileDeleted, 20*time.Second)
	waitLookup(t, ctx, tc.Client, "Run", run.ID, true, 20*time.Second)
}

// waitLookup polls code-context's exact lookup for name until handle is (want)
// or is not among the reply's nodes on a ready reply, or fails after timeout.
func waitLookup(t *testing.T, ctx context.Context, qc *natsclient.Client, name, handle string, want bool, timeout time.Duration) {
	t.Helper()
	body, _ := json.Marshal(fusion.Request{Query: name})
	var last []string
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		raw, err := qc.RequestClassified(ctx, "code.v1.context", body, 5*time.Second)
		var resp fusion.Response
		if err == nil && json.Unmarshal(raw, &resp) == nil && !resp.Deferred {
			last = last[:0]
			found := false
			for _, n := range resp.Nodes {
				last = append(last, n.Handle)
				found = found || n.Handle == handle
			}
			if found == want {
				return
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("lookup %q: want found=%v for %s, last nodes %v", name, want, handle, last)
}

// awaitRootWatching proves the watcher delivers events before a test acts once
// (a delete cannot be re-applied; #458 review round 1, finding 5). The seed is
// readable before the watcher starts, so it waits for the repo entity, which
// the seed publishes after its walk, and then rewrites a probe file under root
// with a new function each round until the graph shows one: a write made
// before the watcher started is lost, and the next round's write is not.
func awaitRootWatching(t *testing.T, ctx context.Context, qc *natsclient.Client, root, lang, systemPrefix string) {
	t.Helper()
	probe, source := "probe.go", "package pkg\n\nfunc Probe%d() {}\n"
	if lang == "rust" {
		probe, source = "probe.rs", "fn Probe%d() {}\n"
	}
	deadline := time.Now().Add(30 * time.Second)
	for round := 0; time.Now().Before(deadline); round++ {
		ents := prefixAll(ctx, qc, systemPrefix)
		for _, e := range ents {
			for _, tr := range e.Triples {
				if tr.Predicate == semsourceast.DcTitle {
					if title, ok := tr.Object.(string); ok && strings.HasPrefix(title, "Probe") {
						return // checked before writing again: no extra edit pass
					}
				}
			}
		}
		if pickByType(ents, semsourceast.TypeRepo) != nil {
			writeSource(t, filepath.Join(root, probe), fmt.Sprintf(source, round))
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("watcher under %s never delivered a probe write", root)
}

// pickByType returns the first AST entity of the given type, or nil.
func pickByType(ents []semgraph.EntityState, typ semsourceast.CodeEntityType) *semgraph.EntityState {
	for i := range ents {
		for _, tr := range ents[i].Triples {
			if tr.Predicate == semsourceast.CodeType && tr.Object == string(typ) {
				return &ents[i]
			}
		}
	}
	return nil
}
