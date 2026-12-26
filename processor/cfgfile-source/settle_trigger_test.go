package cfgfilesource

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/entitypub"
)

// gatedClient holds every stream publish until open is closed, so the
// publisher stays unsettled for as long as the test wants.
type gatedClient struct{ open chan struct{} }

func (g *gatedClient) PublishToStream(ctx context.Context, _ string, _ []byte) error {
	select {
	case <-g.open:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g *gatedClient) PublishToStreamWithMsgID(ctx context.Context, subject string, data []byte, _ string) error {
	return g.PublishToStream(ctx, subject, data)
}

// lifecycleLog records the staleness requests a component sends.
type lifecycleLog struct {
	mu   sync.Mutex
	reqs []graph.LifecycleRunRequest
}

func (l *lifecycleLog) send(_ context.Context, req graph.LifecycleRunRequest) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reqs = append(l.reqs, req)
	return nil
}

func (l *lifecycleLog) reasons() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, r := range l.reqs {
		out = append(out, r.Reason)
	}
	return out
}

// A watched modify or create triggers the staleness pass only once the
// publisher has settled the event's publishes; a delete triggers at once,
// and a modify whose parse failed (no states) triggers nothing (#421 D3).
// spec: entity-staleness / Config-file entities go stale with their manifest
func TestCfgfileWatchEditTriggersThePassAfterSettle(t *testing.T) {
	for _, op := range []handler.ChangeOperation{handler.OperationModify, handler.OperationCreate} {
		t.Run(string(op), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				root := t.TempDir()
				path := writeFile(t, root, "go.mod", twoDeps)
				c, gate, log := gatedComponent(t, root)
				states, err := c.handler.IngestEntityStates(context.Background(), &sourceCfg{paths: []string{root}}, c.authority)
				if err != nil || len(states) == 0 {
					t.Fatalf("build states: %d, %v", len(states), err)
				}

				c.handleChangeEvent(context.Background(), handler.ChangeEvent{Path: path, Operation: op, EntityStates: states})
				// The bubble's clock moves only by these virtual sleeps: a
				// minute is past every publisher flush and retry timer.
				time.Sleep(time.Minute)
				synctest.Wait()
				if got := log.reasons(); len(got) != 0 {
					t.Fatalf("sent %v while the publisher held the event's publishes; want nothing yet", got)
				}

				close(gate.open)
				time.Sleep(time.Minute)
				synctest.Wait()
				if got := log.reasons(); len(got) != 1 || got[0] != graph.LifecycleReasonPathMissing {
					t.Errorf("after settle sent %v, want one path_missing pass", got)
				}
			})
		})
	}

	t.Run("a delete triggers at once; a failed parse triggers nothing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			root := t.TempDir()
			path := writeFile(t, root, "go.mod", twoDeps)
			c, gate, log := gatedComponent(t, root)
			defer close(gate.open)

			c.handleChangeEvent(context.Background(), handler.ChangeEvent{Path: path, Operation: handler.OperationModify})
			synctest.Wait()
			if got := log.reasons(); len(got) != 0 {
				t.Fatalf("a modify with no states sent %v, want nothing", got)
			}
			c.handleChangeEvent(context.Background(), handler.ChangeEvent{Path: path, Operation: handler.OperationDelete})
			synctest.Wait()
			if got := log.reasons(); len(got) != 1 || got[0] != graph.LifecycleReasonFileDeleted {
				t.Errorf("a delete sent %v, want one file_deleted pass", got)
			}
		})
	})
}

// An event that arrives while the waiter is held gets a pass of its own after
// the next settle, and a watch that ends while the waiter is held sends
// nothing and lets Stop's join return (#421 D3).
// spec: entity-staleness / Config-file entities go stale with their manifest
func TestCfgfileSettleWaiterLoop(t *testing.T) {
	t.Run("a second event while held gives a second pass", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			root := t.TempDir()
			path := writeFile(t, root, "go.mod", twoDeps)
			c, gate, log := gatedComponent(t, root)
			states, err := c.handler.IngestEntityStates(context.Background(), &sourceCfg{paths: []string{root}}, c.authority)
			if err != nil || len(states) == 0 {
				t.Fatalf("build states: %d, %v", len(states), err)
			}
			ev := handler.ChangeEvent{Path: path, Operation: handler.OperationModify, EntityStates: states}
			c.handleChangeEvent(context.Background(), ev)
			time.Sleep(time.Minute)
			synctest.Wait()
			c.handleChangeEvent(context.Background(), ev)
			time.Sleep(time.Minute)
			synctest.Wait()
			if got := log.reasons(); len(got) != 0 {
				t.Fatalf("sent %v while held; want nothing yet", got)
			}
			close(gate.open)
			time.Sleep(time.Minute)
			synctest.Wait()
			if got := log.reasons(); len(got) != 2 {
				t.Errorf("after settle sent %d passes (%v), want 2: one per event", len(got), got)
			}
		})
	})

	t.Run("a watch that ends while held sends nothing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			root := t.TempDir()
			path := writeFile(t, root, "go.mod", twoDeps)
			c, gate, log := gatedComponent(t, root)
			defer close(gate.open)
			states, err := c.handler.IngestEntityStates(context.Background(), &sourceCfg{paths: []string{root}}, c.authority)
			if err != nil || len(states) == 0 {
				t.Fatalf("build states: %d, %v", len(states), err)
			}
			watchCtx, cancel := context.WithCancel(context.Background())
			c.handleChangeEvent(watchCtx, handler.ChangeEvent{Path: path, Operation: handler.OperationModify, EntityStates: states})
			time.Sleep(time.Minute)
			synctest.Wait()
			cancel()
			if err := c.workers.Wait(context.Background()); err != nil {
				t.Fatalf("join: %v", err)
			}
			if got := log.reasons(); len(got) != 0 {
				t.Errorf("an ended watch sent %v, want nothing", got)
			}
		})
	})
}

// gatedComponent builds a watching cfgfile-source over root whose publisher
// writes through a closed gate and whose staleness requests are logged. It
// must run inside the synctest bubble that owns the publisher's goroutines.
func gatedComponent(t *testing.T, root string) (*Component, *gatedClient, *lifecycleLog) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"paths": []string{root}, "org": "acme"})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	disc, err := NewComponent(raw, component.Dependencies{
		Platform: types.PlatformMeta{Org: "acme", Platform: "test-a1b2c3"},
		Logger:   logger,
	})
	if err != nil {
		t.Fatalf("NewComponent: %v", err)
	}
	c := disc.(*Component)
	gate := &gatedClient{open: make(chan struct{})}
	pub, err := entitypub.New(gate, logger)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	pub.Start(ctx)
	t.Cleanup(func() {
		_ = c.workers.Wait(context.Background())
		cancel()
		_ = pub.Stop(context.Background())
	})
	c.publisher = pub
	log := &lifecycleLog{}
	c.publishLifecycle = log.send
	return c, gate, log
}
