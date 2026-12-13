package linkvis

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/degraded"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// stateWaiter is a Waiter whose sends succeed and whose clock jumps to the
// bound after its first reading when past is set; changed counts Changed.
func stateWaiter(f *Facts, g *graphStub, past bool, changed *int) Waiter {
	calls := 0
	return Waiter{Facts: f, Client: g, Org: "acme", Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Failing: &degraded.Condition{},
		Send:    func(context.Context, graph.LifecycleRunRequest) error { return nil },
		Now: func() time.Time {
			calls++
			if past && calls > 1 {
				return time.Unix(0, int64(Bound))
			}
			return time.Unix(0, 0)
		},
		Changed: func() { *changed++ },
	}
}

// TestASourceReportsItsLinksRequest: a source indexed once reports awaiting
// until its request is accepted, then requested, and its status is pushed
// once at the change; a watched source (nil facts) reports nothing.
// spec: ingestion-readiness / Status reports whether doc-to-code links have landed
func TestASourceReportsItsLinksRequest(t *testing.T) {
	var watched *Facts
	if got := watched.State(); got != "" {
		t.Fatalf("watched source state = %q, want empty", got)
	}
	f := seededFacts()
	if got := f.State(); got != "awaiting" {
		t.Fatalf("before the request: %q, want awaiting", got)
	}
	g := newGraphStub()
	g.set(passage, tr(passage, source.DocMention, "id//Client.Close", seedAt))
	changed := 0
	stateWaiter(f, g, false, &changed).Run(context.Background())
	if got := f.State(); got != "requested" || changed != 1 {
		t.Fatalf("after the request: %q, %d pushes; want requested, 1", got, changed)
	}
}

// TestASourceThatRunsOutReportsGaveUp: the passage is never visible before
// the bound, so the source reports gave_up, pushed once.
// spec: ingestion-readiness / Status reports whether doc-to-code links have landed
func TestASourceThatRunsOutReportsGaveUp(t *testing.T) {
	f := seededFacts()
	changed := 0
	stateWaiter(f, newGraphStub(), true, &changed).Run(context.Background())
	if got := f.State(); got != "gave_up" || changed != 1 {
		t.Fatalf("past the bound: %q, %d pushes; want gave_up, 1", got, changed)
	}
}

// TestAFailedSettlementReportsGaveUp: when settlement fails the source sends
// nothing and reports gave_up; when Stop ends it, the source still reports
// awaiting and pushes nothing.
// spec: ingestion-readiness / Status reports whether doc-to-code links have landed
func TestAFailedSettlementReportsGaveUp(t *testing.T) {
	f := seededFacts()
	changed := 0
	w := stateWaiter(f, newGraphStub(), false, &changed)
	sent := 0
	w.Send = func(context.Context, graph.LifecycleRunRequest) error { sent++; return nil }
	w.AfterSettled(context.Background(), func(context.Context) error { return errors.New("publisher failed") })
	if got := f.State(); got != "gave_up" || changed != 1 || sent != 0 {
		t.Fatalf("failed settlement: %q, %d pushes, %d sent; want gave_up, 1, 0", got, changed, sent)
	}

	f2 := seededFacts()
	changed = 0
	w = stateWaiter(f2, newGraphStub(), false, &changed)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w.AfterSettled(ctx, func(ctx context.Context) error { return ctx.Err() })
	if got := f2.State(); got != "awaiting" || changed != 0 {
		t.Fatalf("stopped: %q, %d pushes; want awaiting, 0", got, changed)
	}
}
