//go:build integration

package supersession

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/types"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/natstest"
)

// spec: entity-staleness / Stop ends a running staleness pass
func TestIntegrationLifecycleQueueAfterRestart(t *testing.T) {
	tc := natstest.New(t, natstest.WithJetStream())
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	// graph.query.prefix answers the readiness probe at once, and a pass's
	// listing with an empty page, but only once released.
	entered, release := make(chan struct{}, 16), make(chan struct{})
	prefix, err := tc.Client.SubscribeForRequests(ctx, prefixQuerySubject, func(reqCtx context.Context, raw []byte) ([]byte, error) {
		var req gtypes.PrefixQueryRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		if req.Limit == 1 {
			return []byte(`{"entities":[]}`), nil
		}
		entered <- struct{}{}
		select {
		case <-release:
			return []byte(`{"entities":[]}`), nil
		case <-reqCtx.Done():
			return nil, reqCtx.Err()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		_ = prefix.Drain(context.Background())
	})

	d, err := NewComponent(json.RawMessage(`{}`), component.Dependencies{NATSClient: tc.Client,
		Platform: types.PlatformMeta{Org: "acme", Platform: "test-a1b2c3"}})
	if err != nil {
		t.Fatal(err)
	}
	c := d.(*Component)
	results := make(chan passResult, 16)
	c.onLifecyclePass = func(req graph.LifecycleRunRequest, _ graph.LifecycleRunResponse, err error) {
		results <- passResult{req: req, err: err}
	}
	trigger := func(system string) {
		t.Helper()
		if _, err := graph.PublishLifecycleTrigger(ctx, tc.Client, lifecycleReq(system)); err != nil {
			t.Fatalf("trigger %s: %v", system, err)
		}
	}
	next := func() passResult {
		t.Helper()
		select {
		case res := <-results:
			return res
		case <-ctx.Done():
			t.Fatal("no pass finished")
			return passResult{}
		}
	}
	stop := func() {
		t.Helper()
		stopCtx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if err := c.Stop(stopCtx); err != nil {
			t.Fatalf("Stop: %v", err)
		}
	}

	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	trigger("running")
	<-entered
	trigger("stale") // pending when Stop comes
	stop()
	if res := next(); strings.Join(res.req.Systems, ",") != "running" || res.err == nil {
		t.Fatalf("first run reported %+v, want the running pass cancelled", res)
	}

	if err := c.Start(ctx); err != nil {
		t.Fatalf("restart: %v", err)
	}
	t.Cleanup(stop)
	if n := c.lifecycle.size(); n != 0 {
		t.Fatalf("restart kept %d requests from the stopped run", n)
	}
	close(release)
	// One worker runs the queue in order: a request left from the stopped run,
	// or a second run of one, would show up ahead of the sentinel.
	trigger("after-restart")
	trigger("sentinel")
	for _, want := range []string{"after-restart", "sentinel"} {
		res := next()
		if got := strings.Join(res.req.Systems, ","); got != want || res.err != nil {
			t.Fatalf("pass after restart = %s (err %v), want %s", got, res.err, want)
		}
	}
	select {
	case res := <-results:
		t.Fatalf("an extra pass ran after restart: %+v", res)
	default:
	}
}
