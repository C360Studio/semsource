package supersession

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
)

// blockingRequester answers graph.query.prefix with an empty page, but only
// once release is closed; until then every query blocks on it or on ctx. Each
// query that starts announces itself on entered.
type blockingRequester struct {
	entered chan struct{}
	release chan struct{}
}

func newBlockingRequester() *blockingRequester {
	return &blockingRequester{entered: make(chan struct{}, 512), release: make(chan struct{})}
}

func (r *blockingRequester) RequestClassified(ctx context.Context, _ string, _ []byte, _ time.Duration) ([]byte, error) {
	r.entered <- struct{}{}
	select {
	case <-r.release:
		return []byte(`{"entities":[]}`), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type passResult struct {
	req graph.LifecycleRunRequest
	err error
}

// queueComponent is a supersession component whose lifecycle worker runs on a
// context the test owns, reporting every finished pass on the returned channel.
func queueComponent(t *testing.T, r *blockingRequester) (*Component, chan passResult) {
	t.Helper()
	results := make(chan passResult, 512)
	runCtx, cancel := context.WithCancel(context.Background())
	c := &Component{
		authority: entityid.Authority{Org: "acme", Platform: "semsource"}, running: true, config: DefaultConfig(),
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		queryClient: &prefixQuerier{client: r}, mutClient: &replayMutator{},
		cancel: cancel,
	}
	c.onLifecyclePass = func(req graph.LifecycleRunRequest, _ graph.LifecycleRunResponse, err error) {
		results <- passResult{req: req, err: err}
	}
	c.workers.Go(func() { c.runLifecycleQueue(runCtx) })
	t.Cleanup(func() {
		cancel()
		ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := c.workers.Wait(ctx); err != nil {
			t.Errorf("lifecycle worker not joined: %v", err)
		}
	})
	return c, results
}

func lifecycleReq(systems ...string) graph.LifecycleRunRequest {
	return graph.LifecycleRunRequest{Org: "acme", Systems: systems, Reason: graph.LifecycleReasonFileDeleted,
		Owner: "owner-a", RootPath: "/repo"}
}

func send(t *testing.T, c *Component, req graph.LifecycleRunRequest) (graph.LifecycleRunResponse, error) {
	t.Helper()
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	reply, err := c.handleLifecycleRun(context.Background(), data)
	if err != nil {
		return graph.LifecycleRunResponse{}, err
	}
	var resp graph.LifecycleRunResponse
	if err := json.Unmarshal(reply, &resp); err != nil {
		t.Fatal(err)
	}
	return resp, nil
}

func waitEntered(t *testing.T, r *blockingRequester) {
	t.Helper()
	select {
	case <-r.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the queued pass never started")
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestLifecycleRequestIsAcceptedWhileItsPassBlocks(t *testing.T) {
	r := newBlockingRequester()
	c, results := queueComponent(t, r)

	resp, err := send(t, c, lifecycleReq("docs"))
	if err != nil {
		t.Fatalf("valid request refused: %v", err)
	}
	if !resp.Accepted {
		t.Fatalf("reply = %+v, want accepted", resp)
	}
	// The reply is already in hand; the pass it queued starts and cannot finish
	// until the test releases it.
	waitEntered(t, r)
	select {
	case res := <-results:
		t.Fatalf("pass finished before release: %+v", res)
	default:
	}
	close(r.release)
	select {
	case res := <-results:
		if res.err != nil {
			t.Fatalf("released pass failed: %v", res.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("released pass never finished")
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestInvalidLifecycleRequestIsRefusedAndNotQueued(t *testing.T) {
	r := newBlockingRequester()
	c, _ := queueComponent(t, r)
	noReason := lifecycleReq("docs")
	noReason.Reason = ""
	otherOrg := lifecycleReq("docs")
	otherOrg.Org = "other"
	removed := lifecycleReq("docs")
	removed.Reason, removed.RootPath, removed.Owner = graph.LifecycleReasonSourceRemoved, "", ""
	noSystems := lifecycleReq()
	bothOracles := lifecycleReq("docs")
	bothOracles.Absent = []string{"a.md"}
	noOwner := lifecycleReq("docs")
	noOwner.Owner = ""

	for name, tt := range map[string]struct {
		req  graph.LifecycleRunRequest
		want string
	}{
		"no reason":      {noReason, "reason is required"},
		"another org":    {otherOrg, "differs from deployment authority"},
		"source removed": {removed, "SOURCE_LIFECYCLE_UNAVAILABLE"},
		"no systems":     {noSystems, "org and systems are required"},
		"two oracles":    {bothOracles, "mutually exclusive"},
		"no owner":       {noOwner, "owner is required"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := send(t, c, tt.req); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want one containing %q", err, tt.want)
			}
			if n := c.lifecycle.size(); n != 0 {
				t.Fatalf("refused request left %d pending", n)
			}
		})
	}
	if _, err := c.handleLifecycleRun(context.Background(), []byte("{")); err == nil {
		t.Fatal("undecodable request accepted")
	}
	select {
	case <-r.entered:
		t.Fatal("a refused request started a pass")
	default:
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestIdenticalPendingLifecycleRequestsMerge(t *testing.T) {
	r := newBlockingRequester()
	c, results := queueComponent(t, r)

	if _, err := send(t, c, lifecycleReq("a", "b")); err != nil {
		t.Fatal(err)
	}
	waitEntered(t, r) // the first request is now running, not pending
	// Identical to the running pass: queued, since that pass may already have
	// read the state this request is about.
	for _, req := range []graph.LifecycleRunRequest{lifecycleReq("a", "b"), lifecycleReq("b", "a"), lifecycleReq("a", "b"), lifecycleReq("c")} {
		resp, err := send(t, c, req)
		if err != nil || !resp.Accepted {
			t.Fatalf("send %v: resp=%+v err=%v", req.Systems, resp, err)
		}
	}
	if n := c.lifecycle.size(); n != 2 {
		t.Fatalf("pending = %d, want 2 (identical requests merged, a different one kept)", n)
	}
	close(r.release)
	var ran []string
	for i := 0; i < 3; i++ {
		select {
		case res := <-results:
			if res.err != nil {
				t.Fatalf("pass %d failed: %v", i, res.err)
			}
			ran = append(ran, strings.Join(res.req.Systems, ","))
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d passes finished: %v", i, ran)
		}
	}
	// The hook runs before the worker takes its next request, so a merged
	// duplicate would still be pending here.
	if n := c.lifecycle.size(); n != 0 {
		t.Fatalf("passes %v ran, %d still pending", ran, n)
	}
	if want := "a,b a,b c"; strings.Join(ran, " ") != want {
		t.Fatalf("passes ran %q, want %q", strings.Join(ran, " "), want)
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestFullLifecycleQueueRefusesRequest(t *testing.T) {
	r := newBlockingRequester()
	c, _ := queueComponent(t, r)
	if _, err := send(t, c, lifecycleReq("running")); err != nil {
		t.Fatal(err)
	}
	waitEntered(t, r)
	for i := 0; i < lifecycleQueueLimit; i++ {
		if _, err := send(t, c, lifecycleReq(fmt.Sprintf("s%d", i))); err != nil {
			t.Fatalf("request %d refused below the bound: %v", i, err)
		}
	}
	if _, err := send(t, c, lifecycleReq("one-too-many")); err == nil || !strings.Contains(err.Error(), "lifecycle queue full") {
		t.Fatalf("err = %v, want lifecycle queue full", err)
	}
	if n := c.lifecycle.size(); n != lifecycleQueueLimit {
		t.Fatalf("pending = %d, want %d", n, lifecycleQueueLimit)
	}
}

// spec: entity-staleness / Stop ends a running staleness pass
func TestStopEndsRunningLifecyclePass(t *testing.T) {
	r := newBlockingRequester() // never released: only cancellation ends the pass
	c, results := queueComponent(t, r)
	if _, err := send(t, c, lifecycleReq("running")); err != nil {
		t.Fatal(err)
	}
	waitEntered(t, r)
	if _, err := send(t, c, lifecycleReq("queued")); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Stop(ctx); err != nil {
		t.Fatalf("Stop during a blocked pass: %v", err)
	}
	if ctx.Err() != nil {
		t.Fatal("Stop returned only after its context ended")
	}
	// Stop joined the worker, so the cancelled pass has already reported.
	select {
	case res := <-results:
		if res.err == nil || strings.Join(res.req.Systems, ",") != "running" {
			t.Fatalf("running pass reported %+v, want a cancellation error", res)
		}
	default:
		t.Fatal("Stop returned without the running pass ending")
	}
	select {
	case res := <-results:
		t.Fatalf("a queued pass ran after Stop: %+v", res)
	default:
	}
	if n := c.lifecycle.size(); n != 0 {
		t.Fatalf("Stop left %d pending requests", n)
	}
}

// spec: entity-staleness / A lifecycle request is accepted and queued, not run inside the request
func TestIdenticalAbsentRequestsDoNotMerge(t *testing.T) {
	r := newBlockingRequester()
	c, results := queueComponent(t, r)
	absent := func(paths ...string) graph.LifecycleRunRequest {
		req := lifecycleReq("bucket")
		req.RootPath, req.Absent = "", paths
		return req
	}

	if _, err := send(t, c, lifecycleReq("running")); err != nil {
		t.Fatal(err)
	}
	waitEntered(t, r)
	// Each Absent set is the bucket as the source saw it when sending. Were the
	// third merged into the first, the second would run last and clear x.
	order := []graph.LifecycleRunRequest{absent("x"), absent("y"), absent("x")}
	for _, req := range order {
		if resp, err := send(t, c, req); err != nil || !resp.Accepted {
			t.Fatalf("send absent %v: resp=%+v err=%v", req.Absent, resp, err)
		}
	}
	if n := c.lifecycle.size(); n != len(order) {
		t.Fatalf("pending = %d, want %d (Absent requests never merge)", n, len(order))
	}
	close(r.release)
	var ran []string
	for i := 0; i < 1+len(order); i++ {
		select {
		case res := <-results:
			if res.err != nil {
				t.Fatalf("pass %d failed: %v", i, res.err)
			}
			ran = append(ran, strings.Join(res.req.Systems, ",")+":"+strings.Join(res.req.Absent, ","))
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d passes finished: %v", i, ran)
		}
	}
	if want := "running: bucket:x bucket:y bucket:x"; strings.Join(ran, " ") != want {
		t.Fatalf("passes ran %q, want %q", strings.Join(ran, " "), want)
	}
}

// spec: entity-staleness / Stop ends a running staleness pass
func TestLifecycleRequestDuringStopIsRefused(t *testing.T) {
	r := newBlockingRequester()
	c, _ := queueComponent(t, r)
	// Stop sets this first, before it cancels the worker and drains the
	// subscription that can still deliver requests.
	c.mu.Lock()
	c.stopping = true
	c.mu.Unlock()
	if _, err := send(t, c, lifecycleReq("docs")); err == nil || !strings.Contains(err.Error(), "supersession stopping") {
		t.Fatalf("err = %v, want supersession stopping", err)
	}
	if n := c.lifecycle.size(); n != 0 {
		t.Fatalf("a request refused during Stop left %d pending", n)
	}
}
