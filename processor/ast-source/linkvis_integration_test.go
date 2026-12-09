//go:build integration

package astsource

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/linkvis"
	"github.com/c360studio/semsource/internal/linkvis/linkvistest"
	"github.com/c360studio/semsource/internal/natstest"
	"github.com/c360studio/semsource/internal/sourcespawn"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// spawnedComponent builds an ast-source from what sourcespawn makes of an
// add_source entry for root, against a real test NATS.
func spawnedComponent(t *testing.T, tc *natstest.Server, root string, watch bool) *Component {
	t.Helper()
	built, err := sourcespawn.Build(config.SourceEntry{Type: "ast", Path: root, Language: "go", Watch: watch},
		sourcespawn.Options{Org: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	for _, cc := range built {
		if cc.Name != "ast-source" {
			continue
		}
		comp, err := NewComponent(cc.Config, component.Dependencies{
			NATSClient: tc.Client, Platform: types.PlatformMeta{Org: "acme", Platform: "test-a1b2c3"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return comp.(*Component)
	}
	t.Fatal("no ast-source spawned")
	return nil
}

// TestIntegration_FrozenSeedAsksForLinksOnceVisible: an ast-source spawned
// from add_source with watch off seeds, and asks for no links-only pass while
// the graph lacks one of its offered entities; once that entity's statements
// are visible it sends exactly one, carrying only the org. A watched source
// records nothing to wait for.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
func TestIntegration_FrozenSeedAsksForLinksOnceVisible(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.org/app\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app.go"), []byte("package app\n\ntype Client struct{}\n\nfunc (c *Client) Close() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tc := natstest.New(t, natstest.WithStreams(natstest.Stream{
		Name: "GRAPH", Subjects: []string{"graph.ingest.entity", "graph.ingest.batch"},
	}))

	watched := spawnedComponent(t, tc, root, true)
	if watched.frozen() {
		t.Fatal("a watched spawned source reads as frozen")
	}

	c := spawnedComponent(t, tc, root, false)
	if !c.frozen() {
		t.Fatal("a watch:false spawned source with no index_interval does not read as frozen")
	}
	g := &linkvistest.StreamGraph{T: t, Client: tc.Client}
	g.Hold(func(id string) bool { return strings.Contains(id, ".method.") })
	c.linkLister = g
	sent := make(chan graph.LifecycleRunRequest, 4)
	c.lifecycleTrigger = func(_ context.Context, req graph.LifecycleRunRequest) error {
		sent <- req
		return nil
	}
	parked := make(chan struct{}, 4)
	timer := make(chan time.Time)
	c.linkWait = func(w *linkvis.Waiter) {
		w.Now = func() time.Time { return time.Unix(0, 0) }
		w.After = func(time.Duration) <-chan time.Time {
			parked <- struct{}{}
			return timer
		}
	}
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stopWithin(10*time.Second, c.Stop) })

	select {
	case <-parked:
	case <-time.After(60 * time.Second):
		t.Fatal("the seed never reached the visibility wait")
	}
	if len(sent) != 0 {
		t.Fatal("a links-only request was sent while the method was not visible")
	}
	if c.linkFacts.Len() == 0 {
		t.Fatal("the frozen seed recorded no link statements; the fixture is vacuous")
	}
	g.Hold(nil)
	timer <- time.Time{}
	select {
	case req := <-sent:
		if !req.LinksOnly || req.Org != "acme" || req.Reason != "" || len(req.Systems) != 0 {
			t.Fatalf("request = %+v, want links-only carrying only the org", req)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no links-only request once the seed was visible")
	}
}

// TestIntegration_ParallelOneShotSeedsLinkAcrossRepositories: two sources
// spawned from add_source with watch off start together, so both walks can
// begin before either view installs. Whatever order they finish in, once both
// seeds are over the caller's published calls include the engine's admitted
// method.
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestIntegration_ParallelOneShotSeedsLinkAcrossRepositories(t *testing.T) {
	appDir, engDir := t.TempDir(), t.TempDir()
	writeFiles(t, appDir, map[string]string{"go.mod": "module example.org/app\n", appCallerRel: appCallerSrc})
	writeFiles(t, engDir, map[string]string{"go.mod": "module example.org/engine\n", "natsclient/client.go": engineClientSrc})
	tc := natstest.New(t, natstest.WithStreams(natstest.Stream{
		Name: "GRAPH", Subjects: []string{"graph.ingest.entity", "graph.ingest.batch"},
	}))
	g := &linkvistest.StreamGraph{T: t, Client: tc.Client}
	finished := make(chan struct{}, 2)
	var comps []*Component
	idle := map[*Component]chan struct{}{}
	for _, dir := range []string{appDir, engDir} {
		c := spawnedComponent(t, tc, dir, false)
		c.linkLister = g
		c.lifecycleTrigger = func(context.Context, graph.LifecycleRunRequest) error { return nil }
		c.afterSeed = func() { finished <- struct{}{} }
		ch := make(chan struct{}, 16)
		c.relinkIdle = func() { ch <- struct{}{} }
		idle[c] = ch
		comps = append(comps, c)
	}
	for _, c := range comps {
		if err := c.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = stopWithin(10*time.Second, c.Stop) })
	}
	for range comps {
		select {
		case <-finished:
		case <-time.After(60 * time.Second):
			t.Fatal("a seed never finished")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// Every re-link worker started before its source's afterSeed or the other
	// source's (installs happen inside seeds); wait for each to return.
	for _, c := range comps {
		for c.relinkRunning.Load() {
			select {
			case <-idle[c]:
			case <-ctx.Done():
				t.Fatal("a re-link worker never returned")
			}
		}
		if err := c.publisher.WaitSettled(ctx); err != nil {
			t.Fatal(err)
		}
	}
	linked := false
	for id, s := range linkvistest.StreamStates(ctx, t, tc.Client) {
		if !strings.HasSuffix(id, "subscribeVerb") {
			continue
		}
		for _, tr := range s.Triples {
			obj, _ := tr.Object.(string)
			if tr.Predicate != semsourceast.CodeCalls || !strings.Contains(obj, "SubscribeForRequests") {
				continue
			}
			if !strings.HasPrefix(obj, "external:") && strings.Contains(obj, ".golang.method.") {
				linked = true
			}
		}
	}
	if !linked {
		t.Fatal("the caller never published an edge to the engine's method")
	}
}
