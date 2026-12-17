package sourcemanifest

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func deliveredReport(t *testing.T, delivered int64) []byte {
	t.Helper()
	report, err := json.Marshal(&SourceStatusReport{
		InstanceName:   "ast-a",
		SourceType:     "ast",
		Phase:          "watching",
		OfferedTotal:   delivered,
		DeliveredTotal: delivered,
		Timestamp:      time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func servedDelivered(t *testing.T, c *Component) int64 {
	t.Helper()
	c.statusMu.RLock()
	data := c.statusData
	c.statusMu.RUnlock()
	var served StatusPayload
	if err := json.Unmarshal(data, &served); err != nil {
		t.Fatalf("unmarshal served status: %v", err)
	}
	if len(served.Sources) != 1 {
		t.Fatalf("served status has %d sources, want 1", len(served.Sources))
	}
	return served.Sources[0].DeliveredTotal
}

// TestComponent_RefreshSnapshotCannotOverwriteNewerReport covers #268: the
// periodic refresh and a source's periodic report tick together, and the refresh's
// snapshot, built before the report and stored after it, was served for a full
// interval. The seam sits exactly between build and store. If a report can be
// handled there, it is, which is the losing order; if it cannot, because the
// lock is held across both, it is handled straight after. Either way the
// served status must carry the report's figures.
//
// spec: openspec/specs/entity-publish-integrity/spec.md#Requirement: Source status reflects delivery truth
func TestComponent_RefreshSnapshotCannotOverwriteNewerReport(t *testing.T) {
	c := slowSeedComponent(t)
	c.handleStatusReport(deliveredReport(t, 1))

	const newer = 9
	handledInside := false
	c.statusBuilt = func() {
		if !c.statusMu.TryRLock() {
			return
		}
		c.statusMu.RUnlock()
		c.handleStatusReport(deliveredReport(t, newer))
		handledInside = true
	}
	c.refreshStatus()
	if !handledInside {
		c.handleStatusReport(deliveredReport(t, newer))
	}

	if got := servedDelivered(t, c); got != newer {
		t.Fatalf("served delivered_total = %d after a report of %d was handled (handled between build and store: %t)",
			got, newer, handledInside)
	}
}

// TestComponent_ServedStatusNeverOlderThanLastReport is the supplemental stress
// case for the same property: it depends on the scheduler to interleave, so a
// pass proves less than the deterministic test above.
//
// spec: openspec/specs/entity-publish-integrity/spec.md#Requirement: Source status reflects delivery truth
func TestComponent_ServedStatusNeverOlderThanLastReport(t *testing.T) {
	c := slowSeedComponent(t)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				c.refreshStatus()
			}
		}
	}()
	defer func() { close(stop); wg.Wait() }()

	for delivered := int64(1); delivered <= 5000; delivered++ {
		c.handleStatusReport(deliveredReport(t, delivered))
		if got := servedDelivered(t, c); got != delivered {
			t.Fatalf("served delivered_total = %d after a report of %d was handled", got, delivered)
		}
	}
}

// TestComponent_RefreshKeepsTheServedTimestampMoving: with every source seeded
// and silent, only the refresh loop can move the served timestamp. The seam
// signals each build; the second signal proves the first snapshot was stored.
//
// spec: ingestion-readiness / A full ingest transport stream SHALL NOT stop SemSource from starting
func TestComponent_RefreshKeepsTheServedTimestampMoving(t *testing.T) {
	c := slowSeedComponent(t)
	c.config.HeartbeatInterval = "1ms"
	c.handleStatusReport(seedReport("ast-source-a", SourcePhaseWatching))
	c.handleStatusReport(seedReport("doc-source-b", SourcePhaseWatching))
	before := servedStatus(t, c)

	built := make(chan struct{})
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	c.statusBuilt = func() {
		select {
		case built <- struct{}{}:
		case <-ctx.Done():
		}
	}
	cancel := c.startStatusRefresh(ctx)
	for range 2 {
		select {
		case <-built:
		case <-ctx.Done():
			t.Fatal("the status was never refreshed")
		}
	}
	cancel()
	stop()
	if err := c.workers.Wait(context.Background()); err != nil {
		t.Fatalf("join refresh loop: %v", err)
	}

	after := servedStatus(t, c)
	if !after.Timestamp.After(before.Timestamp) {
		t.Errorf("served timestamp = %v after a refresh, want later than %v", after.Timestamp, before.Timestamp)
	}
	if after.Phase != PhaseReady || len(after.Sources) != 2 {
		t.Errorf("refreshed status = phase %q with %d sources, want ready with 2", after.Phase, len(after.Sources))
	}
}

func servedStatus(t *testing.T, c *Component) StatusPayload {
	t.Helper()
	c.statusMu.RLock()
	defer c.statusMu.RUnlock()
	var served StatusPayload
	if err := json.Unmarshal(c.statusData, &served); err != nil {
		t.Fatalf("unmarshal served status: %v", err)
	}
	return served
}
