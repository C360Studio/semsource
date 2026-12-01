package entitypub

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/natsclient"
)

// refusingPublisher refuses every publish with a retryable error, as a GRAPH
// stream that is refusing writes does.
type refusingPublisher struct{ entered chan struct{} }

func (r *refusingPublisher) PublishToStream(ctx context.Context, subject string, data []byte) error {
	return r.PublishToStreamWithMsgID(ctx, subject, data, "")
}
func (r *refusingPublisher) PublishToStreamWithMsgID(context.Context, string, []byte, string) error {
	select {
	case r.entered <- struct{}{}:
	default:
	}
	return natsclient.ErrNotConnected
}

// spec: entity-publish-integrity / A stop flush leaves the shared stop deadline to later components
func TestStopFlushSharesOneCutoff(t *testing.T) {
	const (
		total       = defaultBatchSize + 2 // one batch in flight, the rest left for the flush
		publishers  = 4
		cutoffAfter = time.Second
		// The last publisher must return by the cutoff plus this margin. The
		// halving rule this replaces ended the fourth flush at 15/16 of the
		// deadline, far outside it.
		margin = 3 * time.Second
	)
	for name, tt := range map[string]struct {
		transport func() (NATSPublisher, chan struct{})
	}{
		"publishes never ack": {func() (NATSPublisher, chan struct{}) {
			p := &settlementPublisher{entered: make(chan context.Context, 1), release: make(chan struct{})}
			entered := make(chan struct{})
			go func() { <-p.entered; close(entered) }()
			return p, entered
		}},
		"publishes are refused": {func() (NATSPublisher, chan struct{}) {
			p := &refusingPublisher{entered: make(chan struct{}, 1)}
			return p, p.entered
		}},
	} {
		t.Run(name, func(t *testing.T) {
			pubs := make([]*Publisher, publishers)
			for i := range pubs {
				transport, entered := tt.transport()
				// The default backoff keeps a refused entity retrying, not failed, until
				// the cutoff: every loss here is the flush's.
				p, _ := newTestPublisher(t, transport, WithCapacity(total))
				for j := 0; j < total; j++ {
					if err := p.Send(context.Background(), payloadN(strconv.Itoa(j))); err != nil {
						t.Fatal(err)
					}
				}
				p.Start(context.Background())
				<-entered
				pubs[i] = p
			}

			stopCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cutoff := time.Now().Add(cutoffAfter)
			stopCtx = WithFlushCutoff(stopCtx, cutoff)
			for i, p := range pubs {
				err := p.Stop(stopCtx)
				want := fmt.Sprintf("stopped with %d undelivered entities", total)
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("publisher %d: Stop error = %v, want %q", i, err, want)
				}
				if p.Lost() != total || p.Pending() != 0 {
					t.Fatalf("publisher %d: lost=%d pending=%d, want %d lost and none pending", i, p.Lost(), p.Pending(), total)
				}
			}
			if late := time.Since(cutoff); late > margin {
				t.Fatalf("the last of %d publishers returned %s after the shared cutoff", publishers, late)
			}
			if stopCtx.Err() != nil {
				t.Fatal("the flushes spent the stop deadline left to later components")
			}
		})
	}
}

// spec: entity-publish-integrity / A stop flush leaves the shared stop deadline to later components
func TestStopPastItsCutoffDoesNotFlush(t *testing.T) {
	transport := &settlementPublisher{entered: make(chan context.Context, 1), release: make(chan struct{})}
	p, _ := newTestPublisher(t, transport, WithCapacity(4))
	for _, id := range []string{"a", "b", "c"} {
		if err := p.Send(context.Background(), payloadN(id)); err != nil {
			t.Fatal(err)
		}
	}
	p.Start(context.Background())
	<-transport.entered

	// No deadline: only the passed cutoff can end this flush.
	err := p.Stop(WithFlushCutoff(context.Background(), time.Now().Add(-time.Second)))
	if err == nil || !strings.Contains(err.Error(), "stopped with 3 undelivered entities") {
		t.Fatalf("Stop error = %v, want the 3 entities named undelivered", err)
	}
	if p.Published() != 0 || p.Lost() != 3 {
		t.Fatalf("published=%d lost=%d, want 0 and 3", p.Published(), p.Lost())
	}
}
