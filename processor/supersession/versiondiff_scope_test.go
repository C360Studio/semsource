package supersession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	semtypes "github.com/c360studio/semengine/pkg/types"
)

// patternServer answers graph.query.prefix as graph-ingest does for a
// six-position pattern: every stored entity the pattern matches, in one page.
// It records each request and refuses a prefix, so a whole-graph listing fails
// the test instead of passing silently.
type patternServer struct {
	store    []gtypes.EntityState
	requests []gtypes.PrefixQueryRequest
}

func (s *patternServer) RequestClassified(_ context.Context, _ string, raw []byte, _ time.Duration) ([]byte, error) {
	var req gtypes.PrefixQueryRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	s.requests = append(s.requests, req)
	if req.Pattern == "" {
		return nil, errors.New("listing without a pattern")
	}
	resp := gtypes.PrefixQueryResponse{Entities: []gtypes.EntityState{}}
	for _, e := range s.store {
		ok, err := semtypes.MatchEntityIDPattern(req.Pattern, e.ID)
		if err != nil {
			return nil, err
		}
		if ok {
			resp.Entities = append(resp.Entities, e)
		}
	}
	return json.Marshal(resp)
}

func (s *patternServer) patterns() []string {
	out := make([]string, 0, len(s.requests))
	for _, r := range s.requests {
		out = append(out, r.Pattern)
	}
	return out
}

// unrelated is n code entities of another versioned source in the same
// deployment, which a whole-graph listing would also return.
func unrelated(n int) []gtypes.EntityState {
	out := make([]gtypes.EntityState, 0, n)
	for i := range n {
		id := fmt.Sprintf("acme.semsource.other-v1.golang.function.cmd-x-go-F%d", i)
		e := goFunc(id, "v1", fmt.Sprintf("F%d", i), "x")
		e.Triples[0].Object = "other"
		out = append(out, e)
	}
	return out
}

// Hand-written retry guidance, not built by the code under test.
const (
	hintSuffix  = `versions are the source's "version" setting; git tags and commit IDs have no automatic meaning here`
	maxEntsNote = "enumeration hit max_entities; result may be incomplete"
)

// spec: version-change-detection / Version diff reads only the requested versions and names the versions to try
func TestScopedDiff(t *testing.T) {
	twoVersions := []gtypes.EntityState{
		goFunc(runV1, "v1", "Run", "a"), goFunc(runV2, "v2", "Run", "b"),
		goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s"),
	}
	dotted := goFunc("acme.semsource.svc-v1-0.golang.function.cmd-run-go-Run", "v1.0", "Run", "a")

	tests := []struct {
		name         string
		store        []gtypes.EntityState
		prefix       string
		maxEntities  int
		configured   map[string][]string
		req          VersionDiffRequest
		wantPatterns []string
		wantCounts   DiffCounts
		wantMissing  bool
		wantNote     string // the whole note
		wantReads    int
	}{
		{
			name:         "lists only the two versions",
			store:        append(slices.Clone(twoVersions), unrelated(1000)...),
			prefix:       "acme.semsource",
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{"acme.semsource.svc-v1.*.*.*", "acme.semsource.svc-v2.*.*.*"},
			wantCounts:   DiffCounts{Changed: 1, Unchanged: 1},
			wantNote:     wantCaveat,
		},
		{
			name:         "an empty prefix leaves org and platform open",
			store:        twoVersions,
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{"*.*.svc-v1.*.*.*", "*.*.svc-v2.*.*.*"},
			wantCounts:   DiffCounts{Changed: 1, Unchanged: 1},
			wantNote:     wantCaveat,
		},
		{
			name:         "a prefix fixing another system lists nothing",
			store:        twoVersions,
			prefix:       "acme.semsource.other-v1",
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{},
			wantMissing:  true,
			wantNote:     wantCaveat + `; no indexed entities for project "svc" at either version "v1" or "v2"; no source declares a version; ` + hintSuffix,
		},
		{
			name:         "versions sharing a system are listed once",
			store:        []gtypes.EntityState{dotted},
			prefix:       "acme.semsource",
			configured:   map[string][]string{"svc": {"v1.0"}},
			req:          VersionDiffRequest{Project: "svc", From: "v1.0", To: "v1-0"},
			wantPatterns: []string{"acme.semsource.svc-v1-0.*.*.*"},
			wantMissing:  true,
			// The other side's ID is the listed entity itself, so nothing is read.
			wantNote: wantCaveat + `; 1 added/removed entries unconfirmed by exact read; no indexed entities for project "svc" at version "v1-0" (to); configured versions for project "svc": v1.0; ` + hintSuffix,
		},
		{
			name:         "the listings share one budget and say when it ran out",
			store:        twoVersions,
			prefix:       "acme.semsource",
			maxEntities:  3,
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{"acme.semsource.svc-v1.*.*.*", "acme.semsource.svc-v2.*.*.*"},
			// Stable at v2 was cut by the budget, then recovered by exact read.
			wantCounts: DiffCounts{Changed: 1, Unchanged: 1},
			wantReads:  1,
			wantNote:   maxEntsNote + "; " + wantCaveat,
		},
		{
			name:         "a version the budget left unlisted gets no retry hint",
			store:        twoVersions,
			prefix:       "acme.semsource",
			maxEntities:  2,
			configured:   map[string][]string{"svc": {"v1", "v2"}},
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{"acme.semsource.svc-v1.*.*.*"},
			// Both v1 entities fill the budget; v2 is never listed, then
			// recovered by exact read, so the answer is the diff.
			wantCounts: DiffCounts{Changed: 1, Unchanged: 1},
			wantReads:  2,
			wantNote:   maxEntsNote + "; " + wantCaveat,
		},
		{
			name:         "a miss behind a spent budget names no versions to try",
			store:        []gtypes.EntityState{versionedEntity(getAV1, "v1", "cmd/run.go", "Get", "method", "main", "a"), versionedEntity(tRunV1, "v1", "cmd/run.go", "Run", "method", "main", "r")},
			prefix:       "acme.semsource",
			maxEntities:  2,
			configured:   map[string][]string{"svc": {"v1", "v2"}},
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{"acme.semsource.svc-v1.*.*.*"},
			wantMissing:  true,
			wantReads:    2,
			wantNote:     maxEntsNote + "; " + wantCaveat + `; 2 added/removed entries unconfirmed by exact read; no indexed entities for project "svc" at version "v2" (to)`,
		},
		{
			name:         "an unknown project costs two listings and no exact read",
			store:        append(slices.Clone(twoVersions), unrelated(10)...),
			prefix:       "acme.semsource",
			configured:   map[string][]string{"svc": {"v1", "v2"}, "a": {"v1"}},
			req:          VersionDiffRequest{Project: "semengine", From: "v0.1.0-alpha.8", To: "v0.1.0-alpha.9"},
			wantPatterns: []string{"acme.semsource.semengine-v0-1-0-alpha-8.*.*.*", "acme.semsource.semengine-v0-1-0-alpha-9.*.*.*"},
			wantMissing:  true,
			wantNote:     wantCaveat + `; no indexed entities for project "semengine" at either version "v0.1.0-alpha.8" or "v0.1.0-alpha.9"; project "semengine" has no configured version; projects with configured versions: a, svc; ` + hintSuffix,
		},
		{
			name:         "a miss on a known project names its versions",
			store:        twoVersions,
			prefix:       "acme.semsource",
			configured:   map[string][]string{"svc": {"v1", "v2"}},
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v9"},
			wantPatterns: []string{"acme.semsource.svc-v1.*.*.*", "acme.semsource.svc-v9.*.*.*"},
			wantMissing:  true,
			wantReads:    2, // both misses confirm the removals: Go functions
			wantNote:     wantCaveat + `; no indexed entities for project "svc" at version "v9" (to); configured versions for project "svc": v1, v2; ` + hintSuffix,
		},
		{
			name:         "the configured list never vetoes a diff",
			store:        twoVersions,
			prefix:       "acme.semsource",
			configured:   map[string][]string{"a": {"v1"}},
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{"acme.semsource.svc-v1.*.*.*", "acme.semsource.svc-v2.*.*.*"},
			wantCounts:   DiffCounts{Changed: 1, Unchanged: 1},
			wantNote:     wantCaveat,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := &patternServer{store: tt.store}
			byID := make(map[string]gtypes.EntityState, len(tt.store))
			for _, e := range tt.store {
				byID[e.ID] = e
			}
			reader := &storeReader{store: byID}
			cfg := Config{Prefix: tt.prefix, MaxEntities: tt.maxEntities, ConfiguredVersions: tt.configured}

			resp, pairs, err := scopedDiff(context.Background(), prefixQuerier{client: server}, reader, tt.req, cfg, "")
			if err != nil {
				t.Fatal(err)
			}
			if got := server.patterns(); !slices.Equal(got, tt.wantPatterns) {
				t.Errorf("patterns = %q; want %q", got, tt.wantPatterns)
			}
			if (pairs == nil) != tt.wantMissing {
				t.Errorf("missing-version answer = %v; want %v", pairs == nil, tt.wantMissing)
			}
			if resp.Counts != tt.wantCounts {
				t.Errorf("counts = %+v; want %+v", resp.Counts, tt.wantCounts)
			}
			if resp.Note != tt.wantNote {
				t.Errorf("note =\n  %s\nwant\n  %s", resp.Note, tt.wantNote)
			}
			if len(reader.reads) != tt.wantReads {
				t.Errorf("exact reads = %q; want %d", reader.reads, tt.wantReads)
			}
		})
	}
}

// spec: version-change-detection / Version diff reads only the requested versions and names the versions to try
func TestListVersionsSharesOneBudget(t *testing.T) {
	server := &patternServer{store: []gtypes.EntityState{
		goFunc(runV1, "v1", "Run", "a"), goFunc(stableV1, "v1", "Stable", "s"),
		goFunc(runV2, "v2", "Run", "b"), goFunc(stableV2, "v2", "Stable", "s"),
	}}
	req := VersionDiffRequest{Project: "svc", From: "v1", To: "v2"}
	for _, tt := range []struct {
		max           int
		wantIDs       []string
		wantTruncated bool
	}{
		{max: 3, wantIDs: []string{runV1, stableV1, runV2}, wantTruncated: true},
		{max: 2, wantIDs: []string{runV1, stableV1}, wantTruncated: true},
		{max: 4, wantIDs: []string{runV1, stableV1, runV2, stableV2}},
	} {
		got, truncated, err := listVersions(context.Background(), prefixQuerier{client: server}, "acme.semsource", req, tt.max)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(got))
		for _, e := range got {
			ids = append(ids, e.ID)
		}
		if !slices.Equal(ids, tt.wantIDs) || truncated != tt.wantTruncated {
			t.Errorf("max %d: ids=%q truncated=%v; want %q %v", tt.max, ids, truncated, tt.wantIDs, tt.wantTruncated)
		}
	}
}

// spec: version-change-detection / Version diff reads only the requested versions and names the versions to try
func TestVersionPattern(t *testing.T) {
	for _, tt := range []struct {
		prefix, project, version, want string
		ok                             bool
	}{
		{"", "svc", "v1", "*.*.svc-v1.*.*.*", true},
		{"acme", "svc", "v1", "acme.*.svc-v1.*.*.*", true},
		{"acme.semsource.", "Core/API", "v1.2", "acme.semsource.Core-API-v1-2.*.*.*", true},
		{"acme.semsource.svc-v1", "svc", "v1", "acme.semsource.svc-v1.*.*.*", true},
		{"acme.semsource.svc-v1.golang", "svc", "v1", "acme.semsource.svc-v1.golang.*.*", true},
		{"acme.semsource.svc-v2", "svc", "v1", "", false},
	} {
		got, ok := versionPattern(tt.prefix, tt.project, tt.version)
		if got != tt.want || ok != tt.ok {
			t.Errorf("versionPattern(%q, %q, %q) = %q, %v; want %q, %v", tt.prefix, tt.project, tt.version, got, ok, tt.want, tt.ok)
		}
	}
}
