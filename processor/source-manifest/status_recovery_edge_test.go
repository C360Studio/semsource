package sourcemanifest

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	recoveryLine     = "recovered from degraded"
	seedCompleteLine = "seed complete"
)

// recoveryProbe captures the lines handleStatusReport logs.
type recoveryProbe struct {
	mu   sync.Mutex
	logs bytes.Buffer
}

func (p *recoveryProbe) lines(want string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Count(p.logs.String(), want)
}

func (p *recoveryProbe) recoveries() int { return p.lines(recoveryLine) }

func newRecoveryProbe(t *testing.T, c *Component) *recoveryProbe {
	t.Helper()
	p := &recoveryProbe{}
	c.logger = slog.New(slog.NewTextHandler(&lockedWriter{p: p}, nil))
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
// has recovered: the old code logged "recovered from degraded" on every report
// (2,930 times in an hour on the mini). Expected, derived from the requirement
// rather than the code: the lossy seed logs its one seed-complete edge, repeated
// lossy reports log nothing, the clean re-pass announces recovery exactly once
// with phase ready, and later clean reports announce nothing.
//
// spec: runtime-telemetry / Log severity is chosen by consequence, not by volume
func TestComponent_SeedLossDoesNotAnnounceRecoveryPerReport(t *testing.T) {
	c := slowSeedComponent(t)
	p := newRecoveryProbe(t, c)

	c.handleStatusReport(lossReport("ast-source-a", 0))
	c.handleStatusReport(lossReport("doc-source-b", 7))
	if got := statusPhase(t, c); got != PhaseDegraded {
		t.Fatalf("after lossy seed: phase = %q, want %q", got, PhaseDegraded)
	}
	if n := p.lines(seedCompleteLine); n != 1 {
		t.Fatalf("after lossy seed: logged %q %d times, want 1 (one seed-complete edge)", seedCompleteLine, n)
	}

	for i := 0; i < 5; i++ {
		c.handleStatusReport(lossReport("doc-source-b", 7))
		c.handleStatusReport(lossReport("ast-source-a", 0))
	}
	if got := statusPhase(t, c); got != PhaseDegraded {
		t.Fatalf("while loss persists: phase = %q, want %q", got, PhaseDegraded)
	}
	if n := p.recoveries(); n != 0 {
		t.Errorf("while loss persists: logged %q %d times, want 0 (the phase never left degraded)", recoveryLine, n)
	}
	if n := p.lines(seedCompleteLine); n != 1 {
		t.Errorf("while loss persists: logged %q %d times, want 1 (no per-report line)", seedCompleteLine, n)
	}

	// The clean re-pass is the one real degraded -> ready transition.
	c.handleStatusReport(lossReport("doc-source-b", 0))
	if got := statusPhase(t, c); got != PhaseReady {
		t.Fatalf("after clean re-pass: phase = %q, want %q", got, PhaseReady)
	}
	if n := p.recoveries(); n != 1 {
		t.Errorf("after clean re-pass: logged %q %d times, want 1", recoveryLine, n)
	}

	for i := 0; i < 3; i++ {
		c.handleStatusReport(lossReport("doc-source-b", 0))
	}
	if n := p.recoveries(); n != 1 {
		t.Errorf("after further clean reports: logged %q %d times, want 1", recoveryLine, n)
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

	c.handleStatusReport(lossReport("ast-source-a", 0))
	c.statusMu.Lock()
	c.storeStatusLocked(c.aggregator.markDegraded(c.config.Namespace)) // what the seed timeout does
	c.statusMu.Unlock()

	c.handleStatusReport(lossReport("doc-source-b", 0))
	c.handleStatusReport(lossReport("doc-source-b", 0))
	if got := statusPhase(t, c); got != PhaseReady {
		t.Fatalf("after late source: phase = %q, want %q", got, PhaseReady)
	}
	if n := p.recoveries(); n != 1 {
		t.Errorf("logged %q %d times, want 1", recoveryLine, n)
	}
}

// TestComponent_ErroredSourceRecoveryAnnouncedOnce is the review finding on
// #526: an errored source degrades the aggregate without setting the sticky
// loss/timeout flag, so a guard reading only that flag missed the errored ->
// ready edge. Expected: one recovery line when the source reports watching
// again, also after a refresh tick rebuilt the status in between. The second
// watching report announces nothing.
//
// spec: runtime-telemetry / Log severity is chosen by consequence, not by volume
func TestComponent_ErroredSourceRecoveryAnnouncedOnce(t *testing.T) {
	c := slowSeedComponent(t)
	p := newRecoveryProbe(t, c)

	c.handleStatusReport(seedReport("ast-source-a", SourcePhaseWatching))
	c.handleStatusReport(seedReport("doc-source-b", SourcePhaseWatching))
	c.handleStatusReport(seedReport("doc-source-b", SourcePhaseErrored))
	if got := statusPhase(t, c); got != PhaseDegraded {
		t.Fatalf("with an errored source: phase = %q, want %q", got, PhaseDegraded)
	}
	c.refreshStatus() // what one refresh tick does

	c.handleStatusReport(seedReport("doc-source-b", SourcePhaseWatching))
	c.handleStatusReport(seedReport("doc-source-b", SourcePhaseWatching))
	if got := statusPhase(t, c); got != PhaseReady {
		t.Fatalf("after the source recovered: phase = %q, want %q", got, PhaseReady)
	}
	if n := p.recoveries(); n != 1 {
		t.Errorf("logged %q %d times, want 1", recoveryLine, n)
	}
}
