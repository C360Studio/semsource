package entitypub

import (
	"context"
	"errors"
	"testing"
	"time"
)

// spec: entity-publish-integrity / A cancelled producer stops publishing
func TestSendReturnsWhenItsContextEnds(t *testing.T) {
	for name, tt := range map[string]struct {
		ctx  func() (context.Context, context.CancelFunc)
		want error
		// full leaves the buffer without room, so Send must wait for space.
		full bool
	}{
		"cancelled while waiting for space": {
			// Cancelled on a timer, as the sibling's deadline is, so Send is
			// already parked on the full buffer when it fires.
			ctx: func() (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(context.Background())
				timer := time.AfterFunc(50*time.Millisecond, cancel)
				return ctx, func() { timer.Stop(); cancel() }
			},
			want: context.Canceled, full: true,
		},
		"deadline passes while waiting for space": {
			ctx: func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.Background(), 50*time.Millisecond)
			},
			want: context.DeadlineExceeded, full: true,
		},
		"already cancelled with room to spare": {
			ctx: func() (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx, cancel
			},
			want: context.Canceled,
		},
	} {
		t.Run(name, func(t *testing.T) {
			// Never started, so nothing drains; a send timeout far beyond the
			// test means only the context can end the wait.
			p, _ := newTestPublisher(t, &settlementPublisher{}, WithCapacity(1), WithSendTimeout(time.Hour))
			if tt.full {
				if err := p.Send(context.Background(), payloadN("fill")); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := tt.ctx()
			defer cancel()
			sent := make(chan error, 1)
			go func() { sent <- p.Send(ctx, payloadN("blocked")) }()
			var err error
			select {
			case err = <-sent:
			case <-time.After(10 * time.Second):
				t.Fatal("Send did not return when its context ended")
			}
			if !errors.Is(err, tt.want) {
				t.Fatalf("Send error = %v, want %v", err, tt.want)
			}
			if p.Dropped() != 0 || p.Lost() != 0 {
				t.Fatalf("dropped=%d lost=%d, want a cancelled send not counted as a drop", p.Dropped(), p.Lost())
			}
			wantAccepted := int64(0)
			if tt.full {
				wantAccepted = 1
			}
			if got := p.accepted.Load(); got != wantAccepted {
				t.Fatalf("accepted=%d, want %d: the refused send's admission must be undone", got, wantAccepted)
			}
		})
	}
}

// spec: entity-publish-integrity / A cancelled producer stops publishing
func TestSendTimeoutWithLiveContextStillDrops(t *testing.T) {
	// The fill runs under a bound that cannot expire on a loaded runner: a
	// bound that has already ended refuses even an empty buffer (#651). Only
	// the over-capacity send gets the short bound.
	p, _ := newTestPublisher(t, &settlementPublisher{}, WithCapacity(1), WithSendTimeout(time.Hour))
	if err := p.Send(context.Background(), payloadN("fill")); err != nil {
		t.Fatal(err)
	}
	p.sendTimeout = time.Millisecond
	if err := p.Send(context.Background(), payloadN("over")); err == nil {
		t.Fatal("Send into a full buffer past its timeout returned no error")
	}
	if p.Dropped() != 1 {
		t.Fatalf("dropped=%d, want the timed-out send counted", p.Dropped())
	}
}

// spec: entity-publish-integrity / A stop reports only what its own settlement lost
func TestStopIgnoresLossesBeforeIt(t *testing.T) {
	transport := &settlementPublisher{entered: make(chan context.Context, 1), release: make(chan struct{})}
	close(transport.release)
	// Filled under a bound that cannot expire, then shortened for the drop,
	// as in TestSendTimeoutWithLiveContextStillDrops (#651).
	p, _ := newTestPublisher(t, transport, WithCapacity(1), WithSendTimeout(time.Hour))
	// Not started yet, so the second send finds the buffer full and drops.
	if err := p.Send(context.Background(), payloadN("kept")); err != nil {
		t.Fatal(err)
	}
	p.sendTimeout = time.Millisecond
	if err := p.Send(context.Background(), payloadN("dropped")); err == nil {
		t.Fatal("fixture requires an earlier drop")
	}
	p.Start(context.Background())
	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := p.Stop(stopCtx); err != nil {
		t.Fatalf("Stop error = %v, want none: everything it held was delivered", err)
	}
	if p.Published() != 1 || p.Lost() != 1 {
		t.Fatalf("published=%d lost=%d, want 1 delivered and the earlier drop still counted", p.Published(), p.Lost())
	}
}
