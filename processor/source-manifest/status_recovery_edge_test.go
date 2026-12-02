package sourcemanifest

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

const recoveryLine = "recovered from degraded"

// recoveryProbe captures what handleStatusReport announces: the status phases
// it publishes and the Info lines it logs.
type recoveryProbe struct {
	mu        sync.Mutex
	published []string // phase of each status publication, in order
	logs      bytes.Buffer
}

func (p *recoveryProbe) recoveries() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Count(p.logs.String(), recoveryLine)
}

func (p *recoveryProbe) phases() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.published...)
}

func newRecoveryProbe(t *testing.T, c *Component) *recoveryProbe {
	t.Helper()
	p := &recoveryProbe{}
	c.logger = slog.New(slog.NewTextHandler(&lockedWriter{p: p}, nil))
	c.publishStream = func(_ context.Context, subject string, data []byte) error {
		if subject != statusSubject {
			return nil
		}
		var msg struct {
			Payload StatusPayload `json:"payload"`
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			t.Errorf("decode status publication: %v", err)
			return nil
		}
		p.mu.Lock()
		p.published = append(p.published, msg.Payload.Phase)
		p.mu.Unlock()
		return nil
	}
	return p
}

type lockedWriter struct{ p *recoveryProbe }

func (w *lockedWriter) Write(b []byte) (int, error) {
	w.p.mu.Lock()
	defer w.p.mu.Unlock()
	return w.p.logs.Write(b)
}

func lossReport(instance string, seedLost int64) []byte {
	data, _ := json.Marshal(&SourceStatusReport{
		InstanceName: instance,
		SourceType:   "ast",
		Phase:        SourcePhaseWatching,
		EntityCount:  1,
		SeedLost:     seedLost,
		Timestamp:    time.Now(),
	})
	return data
}

// TestComponent_SeedLossDoesNotAnnounceRecoveryPerReport is #524. While a
// source's last seed pass lost entities the phase stays degraded, so nothing
// has recovered: the old code logged "recovered from degraded" and published a
// degraded "recovery" status on every report (2,930 times in an hour on the
// mini). Expected, derived from the requirement rather than the code: the
// lossy seed publishes once (the seed-complete edge, phase degraded), repeated
// lossy reports publish and log nothing, the clean re-pass announces recovery
// exactly once with phase ready, and later clean reports announce nothing.
//
// spec: runtime-telemetry / Log severity is chosen by consequence, not by volume
func TestComponent_SeedLossDoesNotAnnounceRecoveryPerReport(t *testing.T) {
	c := slowSeedComponent(t)
	p := newRecoveryProbe(t, c)
	ctx := context.Background()

	c.handleStatusReport(ctx, lossReport("ast-source-a", 0))
	c.handleStatusReport(ctx, lossReport("doc-source-b", 7))
	if got := statusPhase(t, c); got != PhaseDegraded {
		t.Fatalf("after lossy seed: phase = %q, want %q", got, PhaseDegraded)
	}
	if got, want := p.phases(), []string{PhaseDegraded}; !equalPhases(got, want) {
		t.Fatalf("after lossy seed: published %v, want %v (one seed-complete edge)", got, want)
	}

	for i := 0; i < 5; i++ {
		c.handleStatusReport(ctx, lossReport("doc-source-b", 7))
		c.handleStatusReport(ctx, lossReport("ast-source-a", 0))
	}
	if got := statusPhase(t, c); got != PhaseDegraded {
		t.Fatalf("while loss persists: phase = %q, want %q", got, PhaseDegraded)
	}
	if n := p.recoveries(); n != 0 {
		t.Errorf("while loss persists: logged %q %d times, want 0 (the phase never left degraded)", recoveryLine, n)
	}
	if got, want := p.phases(), []string{PhaseDegraded}; !equalPhases(got, want) {
		t.Errorf("while loss persists: published %v, want %v (no per-report status)", got, want)
	}

	// The clean re-pass is the one real degraded -> ready transition.
	c.handleStatusReport(ctx, lossReport("doc-source-b", 0))
	if got := statusPhase(t, c); got != PhaseReady {
		t.Fatalf("after clean re-pass: phase = %q, want %q", got, PhaseReady)
	}
	if n := p.recoveries(); n != 1 {
		t.Errorf("after clean re-pass: logged %q %d times, want 1", recoveryLine, n)
	}
	if got, want := p.phases(), []string{PhaseDegraded, PhaseReady}; !equalPhases(got, want) {
		t.Errorf("after clean re-pass: published %v, want %v", got, want)
	}

	for i := 0; i < 3; i++ {
		c.handleStatusReport(ctx, lossReport("doc-source-b", 0))
	}
	if n := p.recoveries(); n != 1 {
		t.Errorf("after further clean reports: logged %q %d times, want 1", recoveryLine, n)
	}
	if got, want := p.phases(), []string{PhaseDegraded, PhaseReady}; !equalPhases(got, want) {
		t.Errorf("after further clean reports: published %v, want %v", got, want)
	}
}

// TestComponent_SeedTimeoutRecoveryStillAnnouncedOnce keeps the path the
// recovery branch was written for: the seed timeout marks the aggregate
// degraded, and the late source's arrival is one degraded -> ready transition,
// announced once.
//
// spec: runtime-telemetry / Log severity is chosen by consequence, not by volume
func TestComponent_SeedTimeoutRecoveryStillAnnouncedOnce(t *testing.T) {
	c := slowSeedComponent(t)
	p := newRecoveryProbe(t, c)
	ctx := context.Background()

	c.handleStatusReport(ctx, lossReport("ast-source-a", 0))
	c.statusMu.Lock()
	c.storeStatusLocked(c.aggregator.markDegraded(c.config.Namespace)) // what the seed timeout does
	c.statusMu.Unlock()

	c.handleStatusReport(ctx, lossReport("doc-source-b", 0))
	c.handleStatusReport(ctx, lossReport("doc-source-b", 0))
	if got := statusPhase(t, c); got != PhaseReady {
		t.Fatalf("after late source: phase = %q, want %q", got, PhaseReady)
	}
	if n := p.recoveries(); n != 1 {
		t.Errorf("logged %q %d times, want 1", recoveryLine, n)
	}
	if got, want := p.phases(), []string{PhaseReady}; !equalPhases(got, want) {
		t.Errorf("published %v, want %v (one recovery publication)", got, want)
	}
}

func equalPhases(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// TestComponent_ErroredSourceRecoveryAnnouncedOnce is the review finding on
// #526: an errored source degrades the aggregate without setting the sticky
// loss/timeout flag, so a guard reading only that flag missed the errored ->
// ready edge, and a subscriber that saw a degraded heartbeat had to wait for
// the next heartbeat to see recovery. Expected publications: ready at seed
// complete, degraded from the heartbeat while the source is errored, then one
// ready recovery when it reports watching. The second watching report
// announces nothing.
//
// spec: runtime-telemetry / Log severity is chosen by consequence, not by volume
func TestComponent_ErroredSourceRecoveryAnnouncedOnce(t *testing.T) {
	c := slowSeedComponent(t)
	p := newRecoveryProbe(t, c)
	ctx := context.Background()

	c.handleStatusReport(ctx, seedReport("ast-source-a", SourcePhaseWatching))
	c.handleStatusReport(ctx, seedReport("doc-source-b", SourcePhaseWatching))
	c.handleStatusReport(ctx, seedReport("doc-source-b", SourcePhaseErrored))
	if got := statusPhase(t, c); got != PhaseDegraded {
		t.Fatalf("with an errored source: phase = %q, want %q", got, PhaseDegraded)
	}
	// What one heartbeat tick does.
	if err := c.publishPayload(ctx, StatusType, c.refreshStatus(), statusSubject); err != nil {
		t.Fatalf("heartbeat publish: %v", err)
	}

	c.handleStatusReport(ctx, seedReport("doc-source-b", SourcePhaseWatching))
	c.handleStatusReport(ctx, seedReport("doc-source-b", SourcePhaseWatching))
	if got := statusPhase(t, c); got != PhaseReady {
		t.Fatalf("after the source recovered: phase = %q, want %q", got, PhaseReady)
	}
	if n := p.recoveries(); n != 1 {
		t.Errorf("logged %q %d times, want 1", recoveryLine, n)
	}
	if got, want := p.phases(), []string{PhaseReady, PhaseDegraded, PhaseReady}; !equalPhases(got, want) {
		t.Errorf("published %v, want %v", got, want)
	}
}
