//go:build integration

package governance

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/c360studio/semengine/types"

	semsourcegraph "github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/natstest"
	imagesource "github.com/c360studio/semsource/processor/image-source"
	"github.com/c360studio/semsource/processor/supersession"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// TestIntegration_ImageStaleness proves, over a real graph stack and a real
// image-source, that deleting a watched image marks its entity stale through
// image-source's own trigger and that re-creating it clears the marker.
//
// spec: entity-staleness / Media entities go stale with their file
func TestIntegration_ImageStaleness(t *testing.T) {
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
	// Its log tells the test when the seed's own sweep has finished (#694).
	seedSwept := make(chan struct{})
	slogger := slog.New(&passDone{reason: semsourcegraph.LifecycleReasonPathMissing, done: seedSwept})
	scfg, _ := json.Marshal(map[string]any{"max_entities": 1000})
	sdisc, err := supersession.NewComponent(scfg, component.Dependencies{NATSClient: tc.Client, Platform: platform, Logger: slogger})
	if err != nil {
		t.Fatalf("supersession NewComponent: %v", err)
	}
	scomp := sdisc.(*supersession.Component)
	if err := scomp.Start(ctx); err != nil {
		t.Fatalf("supersession Start: %v", err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, scomp.Stop) })

	root := filepath.Join(t.TempDir(), "photos")
	image := filepath.Join(root, "img", "a.png")
	writeManifest(t, image, "not really a png")

	icfg, _ := json.Marshal(map[string]any{
		"paths": []string{root}, "org": "acme", "watch_enabled": true, "instance_name": "image-source-test",
	})
	idisc, err := imagesource.NewComponent(icfg, component.Dependencies{NATSClient: tc.Client, Platform: platform})
	if err != nil {
		t.Fatalf("image-source NewComponent: %v", err)
	}
	icomp := idisc.(*imagesource.Component)
	if err := icomp.Start(ctx); err != nil {
		t.Fatalf("image-source Start: %v", err)
	}
	t.Cleanup(func() { _ = stopWithin(5*time.Second, icomp.Stop) })

	// The instance is EncodeInstance("img/a.png"): '/' is _2f, '.' is _2e.
	const id = "acme.test-a1b2c3.photos.media.image.img_2fa_2epng"
	waitTriple(t, ctx, tc.Client, id, source.MediaFilePath, "img/a.png", 30*time.Second)

	// The seed's path_missing sweep runs after its trigger is answered, which
	// is after the entity is visible. Deleting before it finishes lets that
	// sweep see the deletion and mark path_missing first, and the watch's
	// file_deleted pass then finds the entity already marked (#694).
	select {
	case <-seedSwept:
	case <-time.After(30 * time.Second):
		t.Fatal("the seed's path_missing sweep never completed")
	}

	// Deleting the watched image marks its entity.
	if err := os.Remove(image); err != nil {
		t.Fatalf("remove img/a.png: %v", err)
	}
	waitTriple(t, ctx, tc.Client, id, source.EntityLifecycleStale, source.LifecycleReasonFileDeleted, 20*time.Second)

	// Re-creating it is a watch create, and image-source's own pass clears
	// the marker.
	writeManifest(t, image, "not really a png")
	waitPredicateAbsent(t, ctx, tc.Client, id, source.EntityLifecycleStale, 20*time.Second)
}

// passDone is a slog handler that closes done the first time the staleness
// service logs a completed lifecycle pass with the given reason. Records are
// otherwise dropped. The component logs from several goroutines.
type passDone struct {
	reason string
	done   chan struct{}
	once   sync.Once
}

func (h *passDone) Enabled(context.Context, slog.Level) bool { return true }

func (h *passDone) Handle(_ context.Context, r slog.Record) error {
	if r.Message != "lifecycle pass complete" {
		return nil
	}
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "reason" && a.Value.String() == h.reason {
			h.once.Do(func() { close(h.done) })
			return false
		}
		return true
	})
	return nil
}

func (h *passDone) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *passDone) WithGroup(string) slog.Handler      { return h }
