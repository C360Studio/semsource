package sourcemanifest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/internal/seedsup"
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
	return read(t, reported(t, reports...))
}

// reported is a running component that has received reports from every source
// it expects.
func reported(t *testing.T, reports ...SourceStatusReport) *Component {
	t.Helper()
	c := newCapabilityTestComponent(t, PhaseSeeding, true, map[string]capabilityStatusResult{
		structuralReadinessKey: {status: readyIndexStatus(7)},
		semanticReadinessKey:   {status: readyIndexStatus(7)},
	})
	c.aggregator = newStatusAggregator(len(reports))
	for _, report := range reports {
		c.handleStatusReport(mustMarshal(t, report))
	}
	return c
}

func read(t *testing.T, c *Component) surfaces {
	t.Helper()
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

// spec: ingestion-readiness / Every surface judges sources by the aggregate phase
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
	assertHealth(t, got, true, true)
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
	assertInventoryServed(t, got)
}

// assertHealth checks the envelope's verdict and its Sources row.
func assertHealth(t *testing.T, got surfaces, healthy, sources bool) {
	t.Helper()
	want := "healthy"
	if !healthy {
		want = "degraded"
	}
	if got.health.Healthy != healthy || got.health.Status != want ||
		len(got.health.SubStatuses) != 2 || got.health.SubStatuses[1].Healthy != sources {
		t.Errorf("/health = %+v, want healthy=%v status=%q Sources row healthy=%v", got.health, healthy, want, sources)
	}
}

// assertSource checks that capabilities report the phase status reports, with
// this reason code; empty means no reason.
func assertSource(t *testing.T, got surfaces, phase, reason string) {
	t.Helper()
	source := got.capabilities.Readiness.Source
	code := ""
	if source.Reason != nil {
		code = source.Reason.Code
	}
	if got.status.Phase != phase || source.State != phase || source.Ready != (phase == PhaseReady) || code != reason {
		t.Errorf("status phase %q, capabilities source %+v reason %q; want %q with reason %q",
			got.status.Phase, source, code, phase, reason)
	}
}

func assertInventoryServed(t *testing.T, got surfaces) {
	t.Helper()
	inventory := got.capabilities.Queries["source_inventory"]
	if inventory.Availability != capabilityReady || inventory.Href != "/source-manifest/sources" ||
		len(inventory.Readiness) != 0 || inventory.Reason != nil {
		t.Errorf("source_inventory = %+v, want ready and waiting for nothing", inventory)
	}
}

// spec: ingestion-readiness / Every surface judges sources by the aggregate phase
func TestSourceRule_FailedPollIsFlaggedBesideReady(t *testing.T) {
	for _, sourceType := range []string{"git", "s3", "url", "ast"} {
		t.Run(sourceType, func(t *testing.T) {
			report := SourceStatusReport{InstanceName: "source", SourceType: sourceType, Phase: SourcePhaseWatching,
				ErrorCount: 3, LastError: &seedsup.Error{Code: "WATCH_FAILED", Message: "private detail", Timestamp: time.Now()}}
			c := reported(t, report)
			got := read(t, c)
			assertSource(t, got, PhaseReady, "source_errors_present")
			assertHealth(t, got, true, false)
			if e := got.status.Sources[0].LastError; e == nil || e.Code != WatchFailed {
				t.Errorf("/status last_error = %+v, want WATCH_FAILED", e)
			}
			if text := string(mustMarshal(t, got.capabilities)) + string(mustMarshal(t, got.health)); strings.Contains(text, "private detail") {
				t.Errorf("the error's detail leaked: %s", text)
			}

			report.LastError = nil // the count of a git source stays
			c.handleStatusReport(mustMarshal(t, report))
			got = read(t, c)
			assertSource(t, got, PhaseReady, "")
			assertHealth(t, got, true, true)
		})
	}
}

// spec: ingestion-readiness / Every surface judges sources by the aggregate phase
func TestSourceRule_FailingSeedIsFlaggedBeforeAndAfterTheTimeout(t *testing.T) {
	c := reported(t, SourceStatusReport{InstanceName: "git-source", SourceType: "git", Phase: SourcePhaseIngesting,
		ErrorCount: 1, LastError: &seedsup.Error{Code: "SOURCE_UNREACHABLE", Message: "clone refused", Timestamp: time.Now()}})
	got := read(t, c)
	assertSource(t, got, PhaseSeeding, "source_errors_present")
	assertHealth(t, got, true, false)

	c.updateStatusData(c.aggregator.markDegraded("acme")) // what the seed timeout does
	got = read(t, c)
	assertSource(t, got, PhaseDegraded, "source_errors_present")
	assertHealth(t, got, false, false)
	assertInventoryServed(t, got)
}

// spec: ingestion-readiness / Every surface judges sources by the aggregate phase
func TestSourceRule_SeedLossDegradesEverySurface(t *testing.T) {
	got := readSurfaces(t, SourceStatusReport{InstanceName: "ast-source", SourceType: "ast", Phase: SourcePhaseWatching,
		SeedLost: 2, LostTotal: 2, ErrorCount: 2})
	assertSource(t, got, PhaseDegraded, "source_degraded")
	assertHealth(t, got, false, true)
}
