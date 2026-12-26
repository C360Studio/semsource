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
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/types"

	semsourcegraph "github.com/c360studio/semsource/graph"
	cfghandler "github.com/c360studio/semsource/handler/cfgfile"
	"github.com/c360studio/semsource/internal/natstest"
	cfgfilesource "github.com/c360studio/semsource/processor/cfgfile-source"
	"github.com/c360studio/semsource/processor/supersession"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// TestIntegration_CfgfileStaleness proves, over a real graph stack and a real
// cfgfile-source, that deleting a watched manifest marks its module and
// dependency entities stale through cfgfile-source's own trigger, that
// re-creating it clears the marker through the same trigger (#393), and that
// an entity a manifest that still exists stops declaring is retained and
// marked declaration_removed, also after a package rename in the same save, a
// changed Dockerfile FROM line, and a last requirement removed while the
// source was stopped; declared again, it is cleared; and a comment-only edit
// of a go.mod require block marks nothing (#421).
//
// spec: entity-staleness / Config-file entities go stale with their manifest
// spec: entity-staleness / An entity a live manifest stops declaring goes stale
// spec: entity-publish-integrity / A watched cfgfile manifest root reconciles its first publish after a start
func TestIntegration_CfgfileStaleness(t *testing.T) {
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

	// The supersession responder starts first so the seed's trigger is answered.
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

	root := t.TempDir()
	svcMod := filepath.Join(root, "svc", "go.mod")
	liveMod := filepath.Join(root, "live", "go.mod")
	const svcContent = "module example.com/svc\n\ngo 1.23\n\nrequire github.com/a/b v1.2.0\n"
	writeManifest(t, svcMod, svcContent)
	const liveBoth = "module example.com/live\n\ngo 1.23\n\nrequire (\n\tgithub.com/c/d v1.0.0\n\tgithub.com/e/f v1.0.0\n)\n"
	writeManifest(t, liveMod, liveBoth)
	webPkg := filepath.Join(root, "web", "package.json")
	writeManifest(t, webPkg, `{"name":"old-app","version":"1.0.0","dependencies":{"left-pad":"1.0.0","chalk":"5.0.0"}}`)
	imgDocker := filepath.Join(root, "img", "Dockerfile")
	writeManifest(t, imgDocker, "FROM node:20 AS build\nFROM nginx:1.27\n")

	ccfg, _ := json.Marshal(map[string]any{
		"paths": []string{root}, "org": "acme", "watch_enabled": true, "instance_name": "cfgfile-source-test",
	})
	var ccomp *cfgfilesource.Component
	startCfg := func() {
		t.Helper()
		cdisc, err := cfgfilesource.NewComponent(ccfg, component.Dependencies{NATSClient: tc.Client, Platform: platform})
		if err != nil {
			t.Fatalf("cfgfile-source NewComponent: %v", err)
		}
		ccomp = cdisc.(*cfgfilesource.Component)
		if err := ccomp.Start(ctx); err != nil {
			t.Fatalf("cfgfile-source Start: %v", err)
		}
	}
	startCfg()
	t.Cleanup(func() {
		if ccomp != nil {
			_ = stopWithin(5*time.Second, ccomp.Stop)
		}
	})

	prefix := "acme.test-a1b2c3." + cfghandler.SystemSlug("", root) + ".config"
	byTitle := func() map[string]semgraph.EntityState {
		out := map[string]semgraph.EntityState{}
		for _, e := range prefixAll(ctx, tc.Client, prefix) {
			for _, tr := range e.Triples {
				if tr.Predicate == source.DcTitle {
					if s, ok := tr.Object.(string); ok {
						out[s] = e
					}
				}
			}
		}
		return out
	}
	titles := []string{"example.com/svc", "github.com/a/b", "example.com/live", "github.com/c/d", "github.com/e/f",
		"old-app", "left-pad", "chalk", "node", "nginx", "svc/go.mod", "live/go.mod"}
	var seeded map[string]semgraph.EntityState
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		seeded = byTitle()
		if hasAll(seeded, titles) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !hasAll(seeded, titles) {
		t.Fatalf("seed incomplete: got %d of %v", len(seeded), titles)
	}

	// A dependency dropped from a manifest that still exists is retained and
	// marked; the one still declared is not.
	writeManifest(t, liveMod, "module example.com/live\n\ngo 1.23\n\nrequire github.com/e/f v1.0.0\n")
	waitRequiresAbsent(t, ctx, tc, seeded["example.com/live"].ID, seeded["github.com/c/d"].ID, 20*time.Second)
	waitTriple(t, ctx, tc.Client, seeded["github.com/c/d"].ID, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonDeclarationRemoved, 20*time.Second)
	assertUnmarked(t, ctx, tc, seeded, "example.com/live", "github.com/e/f")

	// Deleting the watched manifest marks its module and its dependency.
	if err := os.Remove(svcMod); err != nil {
		t.Fatalf("remove svc/go.mod: %v", err)
	}
	for _, title := range []string{"example.com/svc", "github.com/a/b"} {
		waitTriple(t, ctx, tc.Client, seeded[title].ID, source.EntityLifecycleStale, source.LifecycleReasonFileDeleted, 20*time.Second)
	}
	for _, title := range []string{"example.com/live", "github.com/c/d", "github.com/e/f"} {
		if e, ok := fetchEntity(ctx, tc.Client, seeded[title].ID); !ok {
			t.Errorf("%s was not retained", title)
		} else if countObject(e, source.EntityLifecycleStale, source.LifecycleReasonFileDeleted) > 0 {
			t.Errorf("%s of a live manifest was marked stale", title)
		}
	}

	// Re-creating the manifest is a watch create, and cfgfile-source's own
	// pass clears the marker.
	writeManifest(t, svcMod, svcContent)
	for _, title := range []string{"example.com/svc", "github.com/a/b"} {
		waitPredicateAbsent(t, ctx, tc.Client, seeded[title].ID, source.EntityLifecycleStale, 20*time.Second)
	}

	// Declared again, the dropped dependency is cleared.
	writeManifest(t, liveMod, liveBoth)
	waitPredicateAbsent(t, ctx, tc.Client, seeded["github.com/c/d"].ID, source.EntityLifecycleStale, 20*time.Second)

	// A comment-only edit of the require block (commented opener, closer
	// and line) declares the same two dependencies (review round 1 on PR
	// #886). The rename below is a real removal in the same root, so its
	// pass, which runs after this edit's, re-judges live/go.mod too.
	writeManifest(t, liveMod, "module example.com/live\n\ngo 1.23\n\nrequire ( // direct dependencies\n\tgithub.com/c/d v1.0.0 // pinned\n\tgithub.com/e/f v1.0.0\n) // end of requires\n")

	// One save renames the package and drops left-pad: the old package
	// entity still lists left-pad, but only the manifest entity is evidence.
	writeManifest(t, webPkg, `{"name":"new-app","version":"1.0.0","dependencies":{"chalk":"5.0.0"}}`)
	for _, title := range []string{"old-app", "left-pad"} {
		waitTriple(t, ctx, tc.Client, seeded[title].ID, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonDeclarationRemoved, 20*time.Second)
	}
	assertUnmarked(t, ctx, tc, seeded, "chalk", "github.com/c/d", "github.com/e/f")
	liveModule, _ := fetchEntity(ctx, tc.Client, seeded["example.com/live"].ID)
	liveManifest, _ := fetchEntity(ctx, tc.Client, seeded["live/go.mod"].ID)
	for _, title := range []string{"github.com/c/d", "github.com/e/f"} {
		id := seeded[title].ID
		if liveModule == nil || countObject(liveModule, source.ConfigRequires, id) != 1 {
			t.Errorf("after the comment-only edit the live module does not require %s", title)
		}
		if liveManifest == nil || countObject(liveManifest, source.ConfigDeclares, id) != 1 {
			t.Errorf("after the comment-only edit live/go.mod does not declare %s", title)
		}
	}

	// A changed FROM line marks the image it no longer names.
	writeManifest(t, imgDocker, "FROM golang:1.23 AS build\nFROM nginx:1.27\n")
	waitTriple(t, ctx, tc.Client, seeded["node"].ID, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonDeclarationRemoved, 20*time.Second)
	assertUnmarked(t, ctx, tc, seeded, "nginx")
	var after map[string]semgraph.EntityState
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(150 * time.Millisecond) {
		if after = byTitle(); hasAll(after, []string{"new-app", "golang"}) {
			break
		}
	}
	if !hasAll(after, []string{"new-app", "golang"}) {
		t.Fatal("the renamed package or the new image never appeared")
	}
	assertUnmarked(t, ctx, tc, after, "new-app", "golang")

	// The last requirements removed while the source is stopped are marked
	// by the next start's settled seed sweep.
	if err := stopWithin(5*time.Second, ccomp.Stop); err != nil {
		t.Fatalf("cfgfile-source Stop: %v", err)
	}
	ccomp = nil
	writeManifest(t, liveMod, "module example.com/live\n\ngo 1.23\n")
	startCfg()
	for _, title := range []string{"github.com/c/d", "github.com/e/f"} {
		waitTriple(t, ctx, tc.Client, seeded[title].ID, source.EntityLifecycleStale, semsourcegraph.LifecycleReasonDeclarationRemoved, 30*time.Second)
	}
	waitRequiresAbsent(t, ctx, tc, seeded["example.com/live"].ID, seeded["github.com/e/f"].ID, 20*time.Second)
	assertUnmarked(t, ctx, tc, seeded, "example.com/live")
}

// assertUnmarked fails for each titled entity that is missing or carries the
// staleness marker.
func assertUnmarked(t *testing.T, ctx context.Context, tc *natstest.Server, byTitle map[string]semgraph.EntityState, titles ...string) {
	t.Helper()
	for _, title := range titles {
		e, ok := fetchEntity(ctx, tc.Client, byTitle[title].ID)
		if !ok {
			t.Errorf("%s was not retained", title)
			continue
		}
		if n := countPredicate(e, source.EntityLifecycleStale); n > 0 {
			t.Errorf("%s carries the staleness marker", title)
		}
	}
}

func writeManifest(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hasAll(m map[string]semgraph.EntityState, keys []string) bool {
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	return true
}

// waitRequiresAbsent polls until module no longer names dep with a requires
// edge, or fails after timeout.
func waitRequiresAbsent(t *testing.T, ctx context.Context, tc *natstest.Server, module, dep string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if e, ok := fetchEntity(ctx, tc.Client, module); ok && countObject(e, source.ConfigRequires, dep) == 0 {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("%s still requires %s after %s", module, dep, timeout)
}
