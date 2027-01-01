package objectstoresource

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	dochandler "github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/handler/objectstore"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/statustest"
	"github.com/c360studio/semsource/storage/filestore"
	"github.com/c360studio/semsource/storage/s3store"
	"github.com/minio/minio-go/v7"
)

// gatedStore holds each listing until the test answers it: an error fails it,
// nil lets the wrapped store answer. A listing starts
// only after the poll before it was handled in full, so once awaitListing
// returns, everything the earlier polls record is in place.
type gatedStore struct {
	objectstore.ObjectStore
	listing chan struct{}
	answer  chan error
}

func (s *gatedStore) Objects(ctx context.Context, prefix string) ([]s3store.ObjectInfo, error) {
	select {
	case s.listing <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case err := <-s.answer:
		if err != nil {
			return nil, err
		}
		return s.ObjectStore.Objects(ctx, prefix)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *gatedStore) awaitListing(t *testing.T) {
	t.Helper()
	select {
	case <-s.listing:
	case <-time.After(10 * time.Second):
		t.Fatal("no poll listed the bucket")
	}
}

// startGatedPolling starts the component's real poll loop over a gatedStore
// and returns with the first listing held.
func startGatedPolling(t *testing.T, inner objectstore.ObjectStore) (*Component, *gatedStore, *bytes.Buffer, func()) {
	t.Helper()
	store := &gatedStore{ObjectStore: inner, listing: make(chan struct{}), answer: make(chan error)}
	logs := &bytes.Buffer{}
	pub, _ := statustest.LossyPublisher(t, 1)
	bodies, err := filestore.New(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	c := &Component{
		logger:    slog.New(slog.NewTextHandler(logs, nil)),
		publisher: pub,
		distinct:  entitypub.NewDistinctTracker(),
		handler: objectstore.New(store, dochandler.New(dochandler.WithBodyStore(bodies, "s3-artifacts")), entityid.Authority{Org: "acme", Platform: "test"},
			objectstore.WithPollInterval(time.Millisecond)),
		system:    "artifacts",
		sourceCfg: &sourceCfg{url: objectstore.SourceURL("artifacts", "reports/"), watchEnabled: true},
	}
	c.config.Bucket = "artifacts"
	cancel := c.startPolling(context.Background())
	if cancel == nil {
		t.Fatal("polling did not start")
	}
	stop := func() {
		cancel()
		ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if err := c.workers.Wait(ctx); err != nil {
			t.Errorf("join poll workers: %v", err)
		}
	}
	t.Cleanup(stop)
	store.awaitListing(t)
	return c, store, logs, stop
}

// TestPollFailure_IsReportedUntilAPollSucceeds: credentials that expire while
// the source is watching reach the operator through one WARN, error_count and
// last_error, and the next good poll takes the source out of that state
// (#462). Status health reads any error_count above zero as degraded, so the
// count has to come back down.
//
// spec: openspec/specs/entity-publish-integrity/spec.md#Requirement: Source status reflects delivery truth
// spec: openspec/specs/runtime-telemetry/spec.md#Requirement: Log severity is chosen by consequence, not by volume
func TestPollFailure_IsReportedUntilAPollSucceeds(t *testing.T) {
	c, store, logs, _ := startGatedPolling(t, emptyStore{})
	base := c.buildStatusReport("watching").ErrorCount

	for want := int64(1); want <= 3; want++ {
		store.answer <- minio.ErrorResponse{Code: "ExpiredToken"}
		store.awaitListing(t)

		r := c.buildStatusReport("watching")
		if got := r.ErrorCount - base; got != want {
			t.Errorf("after %d failed polls error_count rose by %d", want, got)
		}
		if got := int64(c.Health().ErrorCount) - base; got != want {
			t.Errorf("after %d failed polls Health().ErrorCount rose by %d", want, got)
		}
		if r.LastError == nil || r.LastError.Code != "WATCH_FAILED" ||
			!strings.Contains(r.LastError.Message, "credentials have expired") || r.LastError.Timestamp.IsZero() {
			t.Errorf("after %d failed polls last_error = %+v, want WATCH_FAILED naming the cause", want, r.LastError)
		}
	}
	if n := strings.Count(logs.String(), "level=WARN"); n != 1 {
		t.Errorf("three failed polls logged %d WARN lines, want 1:\n%s", n, logs)
	}

	for range 2 {
		store.answer <- nil
		store.awaitListing(t)
	}
	r := c.buildStatusReport("watching")
	if r.ErrorCount != base || r.LastError != nil {
		t.Errorf("after recovery error_count = %d, last_error = %+v; want %d and none", r.ErrorCount, r.LastError, base)
	}
	if n := strings.Count(logs.String(), "poll recovered"); n != 1 {
		t.Errorf("recovery logged %d lines, want 1:\n%s", n, logs)
	}

	// A second outage is a new transition, not one already reported.
	store.answer <- errors.New("NoSuchBucket")
	store.awaitListing(t)
	if n := strings.Count(logs.String(), "level=WARN"); n != 2 {
		t.Errorf("a second outage left %d WARN lines, want 2:\n%s", n, logs)
	}
}

// TestPollFailure_StopIsNotAFailure: stopping the source cancels the listing in
// flight, which is no fault of the bucket's.
//
// spec: openspec/specs/runtime-telemetry/spec.md#Requirement: Log severity is chosen by consequence, not by volume
func TestPollFailure_StopIsNotAFailure(t *testing.T) {
	c, _, logs, stop := startGatedPolling(t, emptyStore{})
	base := c.buildStatusReport("watching").ErrorCount

	stop()

	if r := c.buildStatusReport("watching"); r.ErrorCount != base || r.LastError != nil {
		t.Errorf("stopping counted a failure: error_count = %d (was %d), last_error = %+v", r.ErrorCount, base, r.LastError)
	}
	if strings.Contains(logs.String(), "level=WARN") {
		t.Errorf("stopping logged a WARN:\n%s", logs)
	}
}

// Made-up secrets a store's answer or a pasted endpoint can carry.
const (
	markToken    = "MARK-session-token"
	markSigned   = "MARK-signed-url"
	markCode     = "MARK-code"
	markEndpoint = "MARK-endpoint-query"
	markUser     = "MARK-endpoint-user"
)

// denyingStore is the real S3 client against a server that answers every
// listing with the error code in code, or an empty listing when code is "".
// The error's message, and the endpoint the client was given, carry markers.
func denyingStore(t *testing.T) (store *s3store.Store, endpoint string, code *atomic.Value) {
	t.Helper()
	code = &atomic.Value{}
	code.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		if c := code.Load().(string); c != "" {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintf(w, "<Error><Code>%s</Code><Message>token %s url https://x/?sig=%s</Message></Error>", c, markToken, markSigned)
			return
		}
		fmt.Fprint(w, "<ListBucketResult><Name>artifacts</Name><IsTruncated>false</IsTruncated></ListBucketResult>")
	}))
	t.Cleanup(srv.Close)
	t.Setenv(s3store.EnvAccessKeyID, "id")
	t.Setenv(s3store.EnvSecretAccessKey, "secret")
	t.Setenv(s3store.EnvSessionToken, markToken)
	endpoint = strings.Replace(srv.URL, "http://", "http://"+markUser+"@", 1) + "/?sig=" + markEndpoint
	store, err := s3store.New(s3store.Config{Bucket: "artifacts", Endpoint: endpoint, Region: "garage", PathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	return store, endpoint, code
}

// assertSafe fails when a marker reached the serialized status or the log, or
// when either misses the cause an operator needs.
func assertSafe(t *testing.T, c *Component, logs *bytes.Buffer, endpoint, cause string) {
	t.Helper()
	status, err := json.Marshal(c.buildStatusReport("watching"))
	if err != nil {
		t.Fatal(err)
	}
	host := endpoint[strings.Index(endpoint, "@")+1 : strings.Index(endpoint, "/?")]
	for name, out := range map[string]string{"status": string(status), "log": logs.String()} {
		if strings.Contains(out, "MARK-") {
			t.Errorf("%s carries a secret marker:\n%s", name, out)
		}
		for _, want := range []string{"artifacts", host, cause} {
			if !strings.Contains(out, want) {
				t.Errorf("%s does not name %q:\n%s", name, want, out)
			}
		}
	}
}

var deniedListings = []struct{ code, cause string }{
	{"ExpiredToken", "the credentials have expired"},
	{"InvalidAccessKeyId", "the store does not know the access key"},
	{"SignatureDoesNotMatch", "the secret key does not match the access key"},
	{"InvalidToken", "the session token is not valid"},
	{"AccessDenied", "access is denied"},
	{"NoSuchBucket", "the bucket does not exist"},
	{markCode, "the store could not be reached or gave an unexpected answer"},
}

// TestPollFailure_CarriesNoSecret: after a good first ingest, a denied poll
// names a useful cause in status and log, and nothing the store or the
// configured endpoint said.
//
// spec: openspec/specs/runtime-configuration/spec.md#Requirement: Object-store credentials are resolved from the environment, never persisted into configuration
func TestPollFailure_CarriesNoSecret(t *testing.T) {
	for _, tc := range deniedListings {
		t.Run(tc.code, func(t *testing.T) {
			inner, endpoint, code := denyingStore(t)
			c, store, logs, _ := startGatedPolling(t, inner)
			c.config.Endpoint = endpoint
			store.answer <- nil // a good pass before the denials
			store.awaitListing(t)
			if err := c.buildStatusReport("watching").LastError; err != nil {
				t.Fatalf("the good pass reported %+v", err)
			}

			code.Store(tc.code)
			for range 2 {
				store.answer <- nil
				store.awaitListing(t)
			}
			assertSafe(t, c, logs, endpoint, tc.cause)

			code.Store("")
			store.answer <- nil
			store.awaitListing(t)
			if err := c.buildStatusReport("watching").LastError; err != nil {
				t.Errorf("after recovery last_error = %+v", err)
			}
			if w, r := strings.Count(logs.String(), "level=WARN"), strings.Count(logs.String(), "poll recovered"); w != 1 || r != 1 {
				t.Errorf("logged %d warnings and %d recoveries, want one each:\n%s", w, r, logs)
			}
		})
	}
}

// seedLog closes reported once the seed's failure, its last act, is logged.
type seedLog struct {
	*bytes.Buffer
	reported chan struct{}
}

func (l seedLog) Write(p []byte) (int, error) {
	n, err := l.Buffer.Write(p)
	if bytes.Contains(p, []byte("initial seed failed")) {
		close(l.reported)
	}
	return n, err
}

// TestSeedFailure_CarriesNoSecret: a first ingest that is denied reports the
// same safe cause, through the seed's own last_error and warning.
//
// spec: openspec/specs/runtime-configuration/spec.md#Requirement: Object-store credentials are resolved from the environment, never persisted into configuration
// spec: openspec/specs/object-store-source/spec.md#Requirement: An object-store source connects to S3-compatible endpoints, not only AWS
func TestSeedFailure_CarriesNoSecret(t *testing.T) {
	for _, tc := range deniedListings {
		t.Run(tc.code, func(t *testing.T) {
			inner, endpoint, code := denyingStore(t)
			code.Store(tc.code)
			logs, reported := &bytes.Buffer{}, make(chan struct{})
			pub, _ := statustest.LossyPublisher(t, 1)
			c := &Component{
				logger:    slog.New(slog.NewTextHandler(seedLog{logs, reported}, nil)),
				publisher: pub,
				distinct:  entitypub.NewDistinctTracker(),
				handler:   objectstore.New(inner, dochandler.New(), entityid.Authority{Org: "acme", Platform: "test"}),
				sourceCfg: &sourceCfg{url: objectstore.SourceURL("artifacts", "reports/")},
			}
			c.config.Bucket = "artifacts"
			c.config.Endpoint = endpoint

			c.seed.Start(context.Background(), c.logger, c.runSeed)
			select {
			case <-reported:
			case <-time.After(10 * time.Second):
				t.Fatal("the seed failure was not logged")
			}
			assertSafe(t, c, logs, endpoint, tc.cause)
			if c.buildStatusReport("ingesting").LastError.Code != "SOURCE_UNREACHABLE" {
				t.Error("the seed's failure code changed")
			}
		})
	}
}

// TestPoll_SkipCountsAreTheLastCompletedPolls: an object a poll could not read
// shows in the status counts beside a good one from the same poll, a failed
// poll leaves the counts alone, and a poll that reads the object clears it
// (#954).
//
// spec: openspec/specs/object-store-source/spec.md#Requirement: Objects the document pipeline cannot parse are skipped loudly
// spec: openspec/specs/object-store-source/spec.md#Requirement: Per-source status is reported on the shared contract
func TestPoll_SkipCountsAreTheLastCompletedPolls(t *testing.T) {
	const good, bad = "reports/good.md", "reports/bad.md"
	inner := &flakyStore{
		memStore:   &memStore{objects: map[string][]byte{}, etags: map[string]string{}},
		unreadable: map[string]bool{bad: true},
	}
	c, store, logs, _ := startGatedPolling(t, inner)

	poll := func(answer error, wantSkipped map[string]int64, wantTracked int) {
		t.Helper()
		store.answer <- answer
		store.awaitListing(t)
		r := c.buildStatusReport("watching")
		if !maps.Equal(r.ObjectsSkipped, wantSkipped) {
			t.Errorf("objects_skipped = %v, want %v", r.ObjectsSkipped, wantSkipped)
		}
		if got := c.handler.Tracked(); got != wantTracked {
			t.Errorf("%d objects ingested, want %d", got, wantTracked)
		}
		status, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(status)+logs.String(), "access denied") {
			t.Errorf("the store's read error reached status or the log:\n%s\n%s", status, logs)
		}
	}

	poll(nil, nil, 0)
	inner.put(good, "# Good\n\nA report.\n")
	inner.put(bad, "# Bad\n\nA report.\n")
	inner.put("reports/scan.pdf", "%PDF")
	skipped := map[string]int64{"unreadable": 1, "unsupported_format": 1}
	poll(nil, skipped, 1)
	poll(errors.New("listing failed"), skipped, 1)
	inner.setUnreadable(bad, false)
	poll(nil, map[string]int64{"unsupported_format": 1}, 2)
}
