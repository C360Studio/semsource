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
func TestStopFlushLeavesHalfTheDeadline(t *testing.T) {
	const total = defaultBatchSize + 2 // one batch in flight, the rest left for the flush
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
			transport, entered := tt.transport()
			p, _ := newTestPublisher(t, transport, WithCapacity(total), WithRetryBackoff(time.Millisecond, 5*time.Millisecond))
			for i := 0; i < total; i++ {
				if err := p.Send(payloadN(strconv.Itoa(i))); err != nil {
					t.Fatal(err)
				}
			}
			p.Start(context.Background())
			<-entered

			stopCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			start := time.Now()
			err := p.Stop(stopCtx)
			if stopCtx.Err() != nil {
				t.Fatalf("Stop used its whole deadline: %v", err)
			}
			// Half of the 4s is 2s; the second above it is slack for a loaded
			// -race runner, and still leaves the deadline the components after
			// this one share.
			if elapsed := time.Since(start); elapsed > 3*time.Second {
				t.Fatalf("Stop took %s, want about half of its 4s deadline", elapsed)
			}
			want := fmt.Sprintf("stopped with %d undelivered entities", total)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("Stop error = %v, want %q", err, want)
			}
			if p.Lost() != total || p.Pending() != 0 {
				t.Fatalf("lost=%d pending=%d, want %d lost and none pending", p.Lost(), p.Pending(), total)
			}
		})
	}
}
