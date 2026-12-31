package sourcemanifest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type surfaces struct {
	status       StatusPayload
	capabilities workbenchCapabilitiesResponse
	health       HealthPayload
}

// readSurfaces feeds the reports through the real aggregation path and reads
// the three HTTP surfaces a consumer polls.
func readSurfaces(t *testing.T, reports ...SourceStatusReport) surfaces {
	t.Helper()
	c := newCapabilityTestComponent(t, PhaseSeeding, true, map[string]capabilityStatusResult{
		structuralReadinessKey: {status: readyIndexStatus(7)},
		semanticReadinessKey:   {status: readyIndexStatus(7)},
	})
	c.aggregator = newStatusAggregator(len(reports))
	for _, report := range reports {
		c.handleStatusReport(mustMarshal(t, report))
	}
	var got surfaces
	for _, surface := range []struct {
		handler http.HandlerFunc
		into    any
	}{
		{c.handleStatus, &got.status},
		{c.handleWorkbenchCapabilities, &got.capabilities},
		{c.handleHealth, &got.health},
	} {
		rec := httptest.NewRecorder()
		surface.handler(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), surface.into); err != nil {
			t.Fatalf("decode: %v", err)
		}
	}
	return got
}

// spec: openspec/specs/source-workbench/spec.md#Requirement: SemSource workbench capability contract
func TestSourceRule_ParseFailureStaysReadyOnEverySurface(t *testing.T) {
	got := readSurfaces(t, SourceStatusReport{
		InstanceName: "ast-source-repo", SourceType: "ast", Phase: SourcePhaseWatching,
		ErrorCount: 1, Timestamp: time.Now(),
	})
	if got.status.Phase != PhaseReady {
		t.Errorf("/status phase = %q, want ready", got.status.Phase)
	}
	if source := got.capabilities.Readiness.Source; !source.Ready || source.State != PhaseReady || source.Reason != nil {
		t.Errorf("/capabilities source = %+v, want ready without a reason", source)
	}
	if got.capabilities.Readiness.Overall != capabilityReady {
		t.Errorf("/capabilities overall = %q, want ready", got.capabilities.Readiness.Overall)
	}
	if !got.health.Healthy || got.health.Status != "healthy" {
		t.Errorf("/health = %+v, want healthy", got.health)
	}
	if got.status.Sources[0].ErrorCount != 1 {
		t.Errorf("/status error_count = %d, want 1", got.status.Sources[0].ErrorCount)
	}
}

// spec: openspec/specs/source-workbench/spec.md#Requirement: SemSource workbench capability contract
func TestSourceRule_InventoryServedWhileSeeding(t *testing.T) {
	got := readSurfaces(t, SourceStatusReport{
		InstanceName: "ast-source-repo", SourceType: "ast", Phase: SourcePhaseIngesting, Timestamp: time.Now(),
	})
	if source := got.capabilities.Readiness.Source; source.Ready || source.State != PhaseSeeding {
		t.Errorf("/capabilities source = %+v, want seeding", source)
	}
	if inventory := got.capabilities.Queries["source_inventory"]; inventory.Availability != capabilityReady {
		t.Errorf("source_inventory = %+v, want ready while seeding", inventory)
	}
}
