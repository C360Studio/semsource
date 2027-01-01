package sourcemanifest

import (
	"encoding/json"
	"maps"
	"testing"
)

// TestStatusCarriesSkippedObjects: the served status shows an object-store
// source's skip counts from a pass that skipped some objects, keeps them while
// a listing fails, and drops the key once a pass skips nothing (#954).
//
// spec: openspec/specs/object-store-source/spec.md#Requirement: Objects the document pipeline cannot parse are skipped loudly
// spec: openspec/specs/object-store-source/spec.md#Requirement: Per-source status is reported on the shared contract
func TestStatusCarriesSkippedObjects(t *testing.T) {
	c := slowSeedComponent(t)
	mixed := map[string]float64{"unsupported_format": 1, "unreadable": 2}
	for _, step := range []struct {
		name, fields string // fields are the wire bytes this step adds to the report
		want         map[string]float64
	}{
		{"mixed pass", `"error_count": 0, "objects_skipped": {"unsupported_format": 1, "unreadable": 2}`, mixed},
		{"failed listing", `"error_count": 1, "objects_skipped": {"unsupported_format": 1, "unreadable": 2},
			"last_error": {"code": "WATCH_FAILED", "message": "access is denied", "timestamp": "2026-12-31T17:05:00Z"}`, mixed},
		{"clean pass", `"error_count": 0`, nil},
	} {
		c.handleStatusReport([]byte(`{"instance_name": "s3-artifacts", "source_type": "s3", "phase": "watching",
			"entity_count": 3, "offered_total": 3, "delivered_total": 3, "lost_total": 0, "seed_lost": 0,
			"timestamp": "2026-12-31T17:05:01Z", ` + step.fields + `}`))

		c.statusMu.RLock()
		served := c.statusData
		c.statusMu.RUnlock()
		var payload struct {
			Sources []struct {
				ErrorCount int                 `json:"error_count"`
				Skipped    *map[string]float64 `json:"objects_skipped"`
			} `json:"sources"`
		}
		if err := json.Unmarshal(served, &payload); err != nil {
			t.Fatalf("%s: decode status: %v", step.name, err)
		}
		if len(payload.Sources) != 1 {
			t.Fatalf("%s: %d sources, want 1: %s", step.name, len(payload.Sources), served)
		}
		got := payload.Sources[0]
		if wantErr := step.name == "failed listing"; (got.ErrorCount > 0) != wantErr {
			t.Errorf("%s: error_count = %d", step.name, got.ErrorCount)
		}
		if step.want == nil {
			if got.Skipped != nil {
				t.Errorf("%s: objects_skipped = %v, want the key absent", step.name, *got.Skipped)
			}
			continue
		}
		if got.Skipped == nil || !maps.Equal(*got.Skipped, step.want) {
			t.Errorf("%s: objects_skipped = %v, want %v: %s", step.name, got.Skipped, step.want, served)
		}
	}
}
