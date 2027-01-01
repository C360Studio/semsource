//go:build integration

package objectstoresource

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"

	"github.com/c360studio/semsource/entityid"
	dochandler "github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/handler/objectstore"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/natstest"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
	"github.com/c360studio/semsource/storage/filestore"
)

// acceptingStream takes every entity the publisher delivers.
type acceptingStream struct{}

func (acceptingStream) PublishToStream(context.Context, string, []byte) error { return nil }
func (acceptingStream) PublishToStreamWithMsgID(context.Context, string, []byte, string) error {
	return nil
}

// TestSeededSourceReachesReady runs the source beside the real source-manifest
// component: /status reads ready once the source has seeded, whether it
// watches or not (#957), and it counts the object the source skipped (#954).
//
// spec: openspec/specs/ingestion-readiness/spec.md#Requirement: Ready means seeded
// spec: openspec/specs/object-store-source/spec.md#Requirement: Per-source status is reported on the shared contract
func TestSeededSourceReachesReady(t *testing.T) {
	for _, tc := range []struct {
		name, phase string
		watch       bool
	}{
		{name: "watching off", watch: false, phase: "idle"},
		{name: "watching on", watch: true, phase: "watching"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			client := natstest.New(t).Client
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))

			made, err := sourcemanifest.NewComponent(
				json.RawMessage(`{"namespace":"acme","sources":[{"type":"s3","url":"s3://artifacts/reports/"}],"expected_source_count":1}`),
				component.Dependencies{NATSClient: client, Logger: logger})
			if err != nil {
				t.Fatal(err)
			}
			manifest := made.(*sourcemanifest.Component)
			if err := manifest.Start(ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = manifest.Stop(context.Background()) })
			mux := http.NewServeMux()
			manifest.RegisterHTTPHandlers("/source-manifest/", mux)

			pub, err := entitypub.New(acceptingStream{}, logger)
			if err != nil {
				t.Fatal(err)
			}
			bodies, err := filestore.New(t.TempDir(), true)
			if err != nil {
				t.Fatal(err)
			}
			store := &memStore{objects: map[string][]byte{}, etags: map[string]string{}}
			store.put("reports/a.md", "# Report\n\nA report.\n")
			store.put("reports/scan.pdf", "%PDF")
			c := &Component{
				logger:     logger,
				natsClient: client,
				publisher:  pub,
				distinct:   entitypub.NewDistinctTracker(),
				handler:    objectstore.New(store, dochandler.New(dochandler.WithBodyStore(bodies, "s3-artifacts")), entityid.Authority{Org: "acme", Platform: "test"}),
				system:     "artifacts",
				sourceCfg:  &sourceCfg{url: objectstore.SourceURL("artifacts", "reports/"), watchEnabled: tc.watch},
			}
			c.config = Config{Bucket: "artifacts", Prefix: "reports/", Org: "acme", InstanceName: "s3-artifacts", WatchEnabled: tc.watch}
			if err := c.Start(ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.Stop(context.Background()) })

			var status sourcemanifest.StatusPayload
			deadline := time.After(10 * time.Second)
			for {
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/source-manifest/status", nil))
				if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
					t.Fatalf("decode /status: %v\n%s", err, rec.Body)
				}
				if status.Phase == "ready" {
					break
				}
				select {
				case <-deadline:
					t.Fatalf("/status never reached ready: %s", rec.Body)
				case <-time.After(20 * time.Millisecond):
				}
			}
			if len(status.Sources) != 1 {
				t.Fatalf("%d sources, want 1", len(status.Sources))
			}
			if status.Sources[0].Phase != tc.phase || status.Sources[0].EntityCount == 0 {
				t.Errorf("sources = %+v, want one %s source with entities", status.Sources, tc.phase)
			}
			if got := status.Sources[0].ObjectsSkipped["unsupported_format"]; got != 1 {
				t.Errorf("/status counts %d unsupported objects, want 1 (#954)", got)
			}
		})
	}
}
