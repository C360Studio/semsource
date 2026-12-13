//go:build integration

package linkvistest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/c360studio/semsource/internal/natstest"
)

// recordingTB records Error and Errorf instead of failing the test, so a test
// can assert whether StreamGraph reported a read error to the test.
type recordingTB struct {
	testing.TB
	mu   sync.Mutex
	errs []string
}

func (r *recordingTB) Error(args ...any) {
	r.mu.Lock()
	r.errs = append(r.errs, fmt.Sprint(args...))
	r.mu.Unlock()
}

func (r *recordingTB) Errorf(format string, args ...any) {
	r.Error(fmt.Sprintf(format, args...))
}

func (r *recordingTB) recorded() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.errs...)
}

func graphStream(t *testing.T) *natstest.Server {
	return natstest.New(t, natstest.WithStreams(natstest.Stream{
		Name: "GRAPH", Subjects: []string{"graph.ingest.entity", "graph.ingest.batch"},
	}))
}

// TestStreamGraphReturnsACancelledReadToItsCaller: a component cancels its
// graph reads when it stops (its lifetime context ends in t.Cleanup), so a
// read in flight then is the caller's to handle, as a real graph.query.prefix
// failure is. StreamGraph returns it as an error and never fails the test
// (#700: linkvistest.go:78 "context canceled" failed
// TestIntegration_ParallelOneShotSeedsLinkAcrossRepositories with no other
// assertion).
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestStreamGraphReturnsACancelledReadToItsCaller(t *testing.T) {
	tc := graphStream(t)
	rec := &recordingTB{TB: t}
	g := &StreamGraph{T: rec, Client: tc.Client}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := g.RequestClassified(ctx, "graph.query.prefix", []byte(`{"prefix":"acme"}`), 0)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("RequestClassified error = %v, want one wrapping context.Canceled", err)
	}
	if got := rec.recorded(); len(got) != 0 {
		t.Errorf("StreamGraph failed the test on its caller's cancelled read: %q", got)
	}
}

// TestStreamStatesFailsTheTestOnItsOwnError: the test-facing read keeps
// reporting its own failure, so a test's final read of the stream cannot
// silently come back empty.
// spec: code-call-graph / A Go path indexed once re-links when another path's first view arrives after its peer read
func TestStreamStatesFailsTheTestOnItsOwnError(t *testing.T) {
	tc := graphStream(t)
	rec := &recordingTB{TB: t}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if states := StreamStates(ctx, rec, tc.Client); states != nil {
		t.Errorf("StreamStates = %v on a cancelled read, want nil", states)
	}
	if got := rec.recorded(); len(got) != 1 {
		t.Errorf("recorded errors = %q, want exactly one", got)
	}
}
