package sourcemanifest

import (
	"context"
	"encoding/json"
	"testing"
)

// TestStatusCarriesGitFreshness pins that a git source's head_commit and
// last_fetch_at survive the strict decode of the shared report and reach the
// served per-source status verbatim, and that a source which reports neither
// (a path source's fetch time, any non-git source) is served without the keys
// rather than with zero values a caller could misread as "fetched in year 1".
//
// spec: ingestion-readiness / A git source reports the commit and fetch its graph rests on
func TestStatusCarriesGitFreshness(t *testing.T) {
	c := slowSeedComponent(t)
	ctx := context.Background()

	// Wire bytes, not a marshalled struct: the producer's JSON names are the
	// contract a remote caller reads.
	c.handleStatusReport(ctx, []byte(`{
		"instance_name": "git-source-semengine",
		"source_type": "git",
		"phase": "watching",
		"entity_count": 3,
		"offered_total": 3,
		"delivered_total": 3,
		"lost_total": 0,
		"seed_lost": 0,
		"error_count": 0,
		"head_commit": "4f67d2490c1b8e5a3d7f6e2b9a0c4d1e8f7a6b5c",
		"last_fetch_at": "2026-12-03T17:05:00Z",
		"timestamp": "2026-12-03T17:05:01Z"
	}`))
	c.handleStatusReport(ctx, []byte(`{
		"instance_name": "ast-source-semengine",
		"source_type": "ast",
		"phase": "watching",
		"entity_count": 9,
		"offered_total": 9,
		"delivered_total": 9,
		"lost_total": 0,
		"seed_lost": 0,
		"error_count": 0,
		"timestamp": "2026-12-03T17:05:01Z"
	}`))

	c.statusMu.RLock()
	served := append([]byte(nil), c.statusData...)
	c.statusMu.RUnlock()

	var payload struct {
		Sources []map[string]any `json:"sources"`
	}
	if err := json.Unmarshal(served, &payload); err != nil {
		t.Fatalf("unmarshal status: %v", err)
	}
	byName := map[string]map[string]any{}
	for _, s := range payload.Sources {
		name, _ := s["instance_name"].(string)
		byName[name] = s
	}

	git, ok := byName["git-source-semengine"]
	if !ok {
		t.Fatalf("git source missing from served status: %s", served)
	}
	if got := git["head_commit"]; got != "4f67d2490c1b8e5a3d7f6e2b9a0c4d1e8f7a6b5c" {
		t.Errorf("head_commit = %v, want the reported full SHA", got)
	}
	if got := git["last_fetch_at"]; got != "2026-12-03T17:05:00Z" {
		t.Errorf("last_fetch_at = %v, want 2026-12-03T17:05:00Z", got)
	}

	ast, ok := byName["ast-source-semengine"]
	if !ok {
		t.Fatalf("ast source missing from served status: %s", served)
	}
	for _, key := range []string{"head_commit", "last_fetch_at"} {
		if v, present := ast[key]; present {
			t.Errorf("%s = %v on a source that reported none, want the key absent", key, v)
		}
	}
}
