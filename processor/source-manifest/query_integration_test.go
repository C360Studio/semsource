//go:build integration

package sourcemanifest

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/natstest"
)

// spec: openspec/specs/semstreams-governance/spec.md#Requirement: A request subject has exactly one handler
// spec: openspec/specs/advertised-surface-coverage/spec.md#Requirement: Documented status and query routes have behavior tests
func TestIntegration_QuerySubjects(t *testing.T) {
	ctx := context.Background()
	tc := natstest.New(t)

	cfg := Config{
		Namespace: "acme",
		Sources: []ManifestSource{
			{Type: "ast", Path: "/workspace/src", Language: "go", Watch: false},
		},
		ExpectedSourceCount: 1,
		HeartbeatInterval:   "1h",
		SeedTimeout:         "1h",
	}
	rawCfg, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	disc, err := NewComponent(rawCfg, component.Dependencies{NATSClient: tc.Client})
	if err != nil {
		t.Fatalf("NewComponent: %v", err)
	}
	c := disc.(*Component)
	if err := c.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, c.Stop) })

	var manifest ManifestPayload
	requestJSON(t, ctx, tc.Client, querySubject, &manifest)
	if manifest.Namespace != "acme" || len(manifest.Sources) != 1 || manifest.Sources[0].Type != "ast" {
		t.Fatalf("unexpected graph.query.sources response: %+v", manifest)
	}

	// The summary moved off graph.query.summary, which the substrate's
	// graph-query owns and answers with a different shape. Requesting the
	// SemSource subject by its constant pins the move: if the constant ever
	// reverts, this asserts against a subject two handlers answer and the
	// payload becomes a coin flip.
	var summary SummaryPayload
	requestJSON(t, ctx, tc.Client, summaryQuerySubject, &summary)
	if summaryQuerySubject != "graph.query.sourceSummary" {
		t.Fatalf("source-manifest summary subject regressed to %q — graph.query.summary is the substrate's", summaryQuerySubject)
	}
	if summary.Namespace != "acme" || summary.EntityIDFormat == "" {
		t.Fatalf("unexpected %s response: %+v", summaryQuerySubject, summary)
	}

	var predicates PredicateSchemaPayload
	requestJSON(t, ctx, tc.Client, predicatesQuerySubject, &predicates)
	if len(predicates.Sources) != 1 || predicates.Sources[0].SourceType != "ast" {
		t.Fatalf("unexpected graph.query.predicates sources: %+v", predicates.Sources)
	}
	if len(predicates.Sources[0].Predicates) == 0 {
		t.Fatal("graph.query.predicates returned no ast predicates")
	}

	report := SourceStatusReport{
		InstanceName: "ast-source-repo",
		SourceType:   "ast",
		Phase:        SourcePhaseWatching,
		EntityCount:  42,
		TypeCounts: map[string]int64{
			"code.symbol": 40,
			"code.file":   2,
		},
		Timestamp: time.Now(),
	}
	reportData, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	if err := tc.Client.Publish(ctx, statusReportSubject, reportData); err != nil {
		t.Fatalf("publish status report: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		var status StatusPayload
		requestJSON(t, ctx, tc.Client, statusQuerySubject, &status)
		if status.Namespace == "acme" && status.Phase == PhaseReady && status.TotalEntities == 42 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("graph.query.status never reached ready with 42 entities")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func requestJSON(t *testing.T, ctx context.Context, client *natsclient.Client, subject string, out any) {
	t.Helper()
	raw, err := client.RequestClassified(ctx, subject, []byte("{}"), 3*time.Second)
	if err != nil {
		t.Fatalf("%s request: %v", subject, err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("decode %s response %q: %v", subject, raw, err)
	}
}

// TestIntegration_NothingIsPublishedToTheIngestStream starts source-manifest on
// a GRAPH stream that still captures the former broadcast subjects (#468),
// drives it through seeding, a seed timeout, recovery and refresh ticks, which
// were all of its publish points, and expects the stream to stay empty. The
// subject an add reply hands out must answer a request.
//
// spec: ingestion-readiness / A full ingest transport stream SHALL NOT stop SemSource from starting
// spec: source-lifecycle / A registration reply names a status subject that answers
func TestIntegration_NothingIsPublishedToTheIngestStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tc := natstest.New(t, natstest.WithStreams(natstest.Stream{
		Name:     "GRAPH",
		Subjects: []string{"graph.ingest.entity", "graph.ingest.manifest", "graph.ingest.status", "graph.ingest.predicates"},
	}))
	raw, err := json.Marshal(Config{
		Namespace:           "acme",
		Sources:             []ManifestSource{{Type: "ast", Path: "/workspace/src", Language: "go"}},
		ExpectedSourceCount: 1,
		HeartbeatInterval:   "5ms",
		SeedTimeout:         "20ms",
	})
	if err != nil {
		t.Fatal(err)
	}
	disc, err := NewComponent(raw, component.Dependencies{NATSClient: tc.Client})
	if err != nil {
		t.Fatalf("NewComponent: %v", err)
	}
	c := disc.(*Component)
	if err := c.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, c.Stop) })

	reply := c.addSource(ctx, AddRequest{
		Source: config.SourceEntry{Type: "git", URL: "https://example.com/x.git", Branch: "main"},
	}, *stubIngestCfg())
	if reply.Error != nil {
		t.Fatalf("addSource: %+v", reply.Error)
	}
	awaitPhase := func(phase string) StatusPayload {
		t.Helper()
		for {
			var status StatusPayload
			requestJSON(t, ctx, tc.Client, reply.StatusSubject, &status)
			if status.Phase == phase {
				return status
			}
			select {
			case <-ctx.Done():
				t.Fatalf("status never reached %q, last %q", phase, status.Phase)
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	awaitPhase(PhaseDegraded) // the seed timeout
	c.handleStatusReport(seedReport("ast-source-repo", SourcePhaseWatching))
	ready := awaitPhase(PhaseReady) // the recovery
	for awaitPhase(PhaseReady).Timestamp.Equal(ready.Timestamp) {
		// a refresh tick has passed once the timestamp moves
	}
	c.dropSourceStatus("ast-source-repo")

	// Stop joins the workers, so no later publish can be missed.
	if err := stopWithin(5*time.Second, c.Stop); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	js, err := tc.Client.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	stream, err := js.Stream(ctx, "GRAPH")
	if err != nil {
		t.Fatal(err)
	}
	info, err := stream.Info(ctx, jetstream.WithSubjectFilter(">"))
	if err != nil {
		t.Fatal(err)
	}
	if info.State.LastSeq != 0 {
		t.Errorf("GRAPH received %d messages from source-manifest (%v), want none", info.State.LastSeq, info.State.Subjects)
	}
}
