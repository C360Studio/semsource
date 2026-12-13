//go:build integration

package docsource

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/types"
	"github.com/nats-io/nats.go"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/linkvis"
	"github.com/c360studio/semsource/internal/linkvis/linkvistest"
	"github.com/c360studio/semsource/internal/natstest"
	"github.com/c360studio/semsource/internal/sourcespawn"
	"github.com/c360studio/semsource/internal/sourcestatus"
)

// spawnedDocSource builds a doc-source from what sourcespawn makes of an
// add_source docs entry for root, against a real test NATS.
func spawnedDocSource(t *testing.T, tc *natstest.Server, root string, watch bool) *Component {
	t.Helper()
	built, err := sourcespawn.Build(config.SourceEntry{Type: "docs", Paths: []string{root}, Watch: watch}, sourcespawn.Options{Org: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	for _, cc := range built {
		if cc.Name != "doc-source" {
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
	t.Fatal("no doc-source spawned")
	return nil
}

// TestIntegration_FrozenDocSeedAsksForLinksOnceVisible: a doc-source spawned
// from add_source with watch off sends no links-only request while the graph
// has not applied its passage's mentions, and exactly one, carrying only the
// org, once it has. A watched doc-source records nothing to wait for. Its
// status reports doc_links awaiting while it waits and publishes requested at
// once when the request is accepted; the watched one reports none.
// spec: doc-code-links / A source indexed once links once its seed is visible in the graph
// spec: ingestion-readiness / Status reports whether doc-to-code links have landed
func TestIntegration_FrozenDocSeedAsksForLinksOnceVisible(t *testing.T) {
	root := t.TempDir()
	doc := "# Guide\n\n## Component pattern\n\nWire each payload into `buildPayloadRegistry` at bootstrap.\n"
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	tc := natstest.New(t, natstest.WithStreams(natstest.Stream{
		Name: "GRAPH", Subjects: []string{"graph.ingest.entity", "graph.ingest.batch"},
	}))

	watched := spawnedDocSource(t, tc, root, true)
	if !watched.config.WatchEnabled {
		t.Fatal("fixture: the watched spawn is not watching")
	}
	if got := watched.buildStatusReport("watching").DocLinks; got != "" {
		t.Fatalf("watched source doc_links = %q, want none", got)
	}

	c := spawnedDocSource(t, tc, root, false)
	g := &linkvistest.StreamGraph{T: t, Client: tc.Client}
	g.Hold(func(id string) bool { return strings.Contains(id, ".chunk.") })
	c.linkLister = g
	sent := make(chan graph.LifecycleRunRequest, 4)
	c.linkSend = func(_ context.Context, req graph.LifecycleRunRequest) error {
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
	requested := make(chan struct{}, 1)
	reports, err := tc.Client.Subscribe(context.Background(), "semsource.internal.status", func(_ context.Context, m *nats.Msg) {
		var r sourcestatus.Report
		if json.Unmarshal(m.Data, &r) == nil && r.InstanceName == c.config.InstanceName && r.DocLinks == "requested" {
			select {
			case requested <- struct{}{}:
			default:
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reports.Unsubscribe() })
	if err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = c.Stop(ctx)
	})

	select {
	case <-parked:
	case <-time.After(60 * time.Second):
		t.Fatal("the seed never reached the visibility wait")
	}
	if got := c.buildStatusReport(c.currentPhase()).DocLinks; got != "awaiting" {
		t.Fatalf("doc_links while waiting = %q, want awaiting", got)
	}
	if len(sent) != 0 {
		t.Fatal("a links-only request was sent while the passage was not visible")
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
	select {
	case <-requested:
	case <-time.After(30 * time.Second):
		t.Fatal("no status report with doc_links requested after the request was accepted")
	}
}
