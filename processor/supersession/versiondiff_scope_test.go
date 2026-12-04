package supersession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semsource/entityid"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// patternServer answers graph.query.prefix as graph-ingest does for a
// six-position pattern: it refuses an invalid pattern, then returns the matching stored entities in ID order, at most
// Limit per page (0 means all here), with an opaque cursor for the rest. It
// records each request and refuses a prefix, so a whole-graph listing fails
// the test instead of passing silently.
type patternServer struct {
	store    []gtypes.EntityState
	requests []gtypes.PrefixQueryRequest
	pageCap  int // when set, a page holds at most this many, as a payload ceiling cuts one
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
	// graph-ingest validates the pattern before listing a key
	// (processor/graph-ingest/query.go:301-305 at the pinned SemEngine).
	if err := semtypes.ValidateEntityIDPattern(req.Pattern); err != nil {
		return nil, err
	}
	var matched []gtypes.EntityState
	for _, e := range s.store {
		ok, err := semtypes.MatchEntityIDPattern(req.Pattern, e.ID)
		if err != nil {
			return nil, err
		}
		if ok && e.ID > req.Cursor {
			matched = append(matched, e)
		}
	}
	slices.SortFunc(matched, func(a, b gtypes.EntityState) int { return strings.Compare(a.ID, b.ID) })
	resp := gtypes.PrefixQueryResponse{Entities: matched}
	page := req.Limit
	if s.pageCap > 0 && (page <= 0 || s.pageCap < page) {
		page = s.pageCap
	}
	if page > 0 && len(matched) > page {
		resp.Entities = matched[:page]
		resp.NextCursor = matched[page-1].ID
	}
	if resp.Entities == nil {
		resp.Entities = []gtypes.EntityState{}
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

// boundaryProject is a project whose version-scoped system reaches the
// length cap with the cut on a hyphen, where the producer's second
// SystemSlug pass (source/ast/entities.go:125) changes the spelling.
var boundaryProject = strings.Repeat("a", 72) + "-service"

// The systems ast-source stores for boundaryProject, read off IDs
// ast.NewCodeEntity built; entityid.ScopedSystemSlug alone gives "--6635c3"
// and "--e22f81".
const (
	boundaryV1 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-6635c3"
	boundaryV2 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-e22f81"
)

// producedFunc is a Go function at version as ast-source publishes it: the ID
// from ast.NewCodeEntity with the component's scoped system as its project.
func producedFunc(project, version, name, body string) gtypes.EntityState {
	id := semsourceast.NewCodeEntity(entityid.Authority{Org: "acme", Platform: "semsource"}, "golang",
		entityid.ScopedSystemSlug(project, version), semsourceast.TypeFunction, name, "cmd/run.go").ID
	e := goFunc(id, version, name, body)
	e.Triples[0].Object = project
	return e
}

// Literal prefixes that fix the system to svc-v1, padded in their last
// segment by prefixOfLength.
const (
	fiveSegs = "acme.semsource.svc-v1.golang." // the type segment is padded
	fourSegs = "acme.semsource.svc-v1."        // the domain segment is padded
)

// prefixOfLength pads base with x to exactly n bytes, and checks that
// SemEngine's literal-prefix validator accepts it, so a test that skips the
// listing proves the byte cap, not a malformed prefix.
func prefixOfLength(t *testing.T, base string, n int) string {
	t.Helper()
	p := base + strings.Repeat("x", n-len(base))
	if len(p) != n {
		t.Fatalf("fixture: prefix is %d bytes, want %d", len(p), n)
	}
	if err := semtypes.ValidateEntityIDPrefix(p); err != nil {
		t.Fatalf("fixture: %d-byte prefix refused: %v", n, err)
	}
	return p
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
		omit         []string // stored, but the listing leaves these out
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
			name:         "a miss behind a spent budget is qualified and keeps the hint",
			store:        []gtypes.EntityState{versionedEntity(getAV1, "v1", "cmd/run.go", "Get", "method", "main", "a"), versionedEntity(tRunV1, "v1", "cmd/run.go", "Run", "method", "main", "r")},
			prefix:       "acme.semsource",
			maxEntities:  2,
			configured:   map[string][]string{"svc": {"v1", "v2"}},
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{"acme.semsource.svc-v1.*.*.*"},
			wantMissing:  true,
			wantReads:    2,
			wantNote: maxEntsNote + "; " + wantCaveat + `; 2 added/removed entries unconfirmed by exact read; no indexed entities for project "svc" at version "v2" (to); ` +
				`max_entities stopped the listing of version "v2" before it completed, so it may hold entities; configured versions for project "svc": v1, v2; ` + hintSuffix,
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
			name:         "a completed empty side keeps its hint when the other side truncates",
			store:        []gtypes.EntityState{goFunc(runV2, "v2", "Run", "b"), goFunc(stableV2, "v2", "Stable", "s")},
			prefix:       "acme.semsource",
			maxEntities:  1,
			configured:   map[string][]string{"svc": {"v1", "v2"}},
			req:          VersionDiffRequest{Project: "svc", From: "v9", To: "v2"},
			wantPatterns: []string{"acme.semsource.svc-v9.*.*.*", "acme.semsource.svc-v2.*.*.*"},
			wantMissing:  true,
			wantReads:    1, // runV2's v9 counterpart; it is a miss that confirms the addition
			wantNote: maxEntsNote + "; " + wantCaveat + `; no indexed entities for project "svc" at version "v9" (from); ` +
				`max_entities stopped the listing of version "v2" before it completed, so it may hold entities; configured versions for project "svc": v1, v2; ` + hintSuffix,
		},
		{
			name:         "the same miss in the other order names both unchecked sides",
			store:        []gtypes.EntityState{goFunc(runV2, "v2", "Run", "b"), goFunc(stableV2, "v2", "Stable", "s")},
			prefix:       "acme.semsource",
			maxEntities:  1,
			configured:   map[string][]string{"svc": {"v1", "v2"}},
			req:          VersionDiffRequest{Project: "svc", From: "v2", To: "v9"},
			wantPatterns: []string{"acme.semsource.svc-v2.*.*.*"},
			wantMissing:  true,
			wantReads:    1,
			wantNote: maxEntsNote + "; " + wantCaveat + `; no indexed entities for project "svc" at version "v9" (to); ` +
				`max_entities stopped the listing of version "v2" before it completed, so it may hold entities; ` +
				`max_entities stopped the listing of version "v9" before it completed, so it may hold entities; configured versions for project "svc": v1, v2; ` + hintSuffix,
		},
		{
			name:         "a project at the slug length cap is listed by its stored system",
			store:        []gtypes.EntityState{producedFunc(boundaryProject, "v1", "Run", "a"), producedFunc(boundaryProject, "v2", "Run", "b")},
			prefix:       "acme.semsource",
			req:          VersionDiffRequest{Project: boundaryProject, From: "v1", To: "v2"},
			wantPatterns: []string{"acme.semsource." + boundaryV1 + ".*.*.*", "acme.semsource." + boundaryV2 + ".*.*.*"},
			wantCounts:   DiffCounts{Changed: 1},
			wantNote:     wantCaveat,
		},
		{
			name:         "an omitted counterpart at the length cap is recovered by exact read",
			store:        []gtypes.EntityState{producedFunc(boundaryProject, "v1", "Run", "a"), producedFunc(boundaryProject, "v2", "Run", "b")},
			omit:         []string{producedFunc(boundaryProject, "v2", "Run", "b").ID},
			prefix:       "acme.semsource",
			req:          VersionDiffRequest{Project: boundaryProject, From: "v1", To: "v2"},
			wantPatterns: []string{"acme.semsource." + boundaryV1 + ".*.*.*", "acme.semsource." + boundaryV2 + ".*.*.*"},
			wantCounts:   DiffCounts{Changed: 1},
			wantReads:    1,
			wantNote:     wantCaveat,
		},
		{
			name:         "a removal at the length cap is confirmed by its exact-read miss",
			store:        []gtypes.EntityState{producedFunc(boundaryProject, "v1", "Run", "a"), producedFunc(boundaryProject, "v1", "Gone", "g"), producedFunc(boundaryProject, "v2", "Run", "a")},
			prefix:       "acme.semsource",
			req:          VersionDiffRequest{Project: boundaryProject, From: "v1", To: "v2"},
			wantPatterns: []string{"acme.semsource." + boundaryV1 + ".*.*.*", "acme.semsource." + boundaryV2 + ".*.*.*"},
			wantCounts:   DiffCounts{Removed: 1, Unchanged: 1},
			wantReads:    1,
			wantNote:     wantCaveat, // no unconfirmed entry
		},
		{
			name:         "a five-segment prefix of 254 bytes is listed: a 256-byte pattern",
			prefix:       prefixOfLength(t, fiveSegs, 254),
			configured:   map[string][]string{"svc": {"v1", "v2"}},
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{prefixOfLength(t, fiveSegs, 254) + ".*"},
			wantMissing:  true,
			wantNote:     wantCaveat + `; no indexed entities for project "svc" at either version "v1" or "v2"; configured versions for project "svc": v1, v2; ` + hintSuffix,
		},
		{
			name:         "a five-segment prefix of 255 bytes is an empty intersection",
			prefix:       prefixOfLength(t, fiveSegs, 255),
			configured:   map[string][]string{"svc": {"v1", "v2"}},
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{},
			wantMissing:  true,
			wantNote:     wantCaveat + `; no indexed entities for project "svc" at either version "v1" or "v2"; configured versions for project "svc": v1, v2; ` + hintSuffix,
		},
		{
			name:         "a five-segment prefix of 256 bytes is an empty intersection",
			prefix:       prefixOfLength(t, fiveSegs, 256),
			configured:   map[string][]string{"svc": {"v1", "v2"}},
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{},
			wantMissing:  true,
			wantNote:     wantCaveat + `; no indexed entities for project "svc" at either version "v1" or "v2"; configured versions for project "svc": v1, v2; ` + hintSuffix,
		},
		{
			name:         "a four-segment prefix of 252 bytes is listed: two open positions, 256 bytes",
			prefix:       prefixOfLength(t, fourSegs, 252),
			configured:   map[string][]string{"svc": {"v1", "v2"}},
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{prefixOfLength(t, fourSegs, 252) + ".*.*"},
			wantMissing:  true,
			wantNote:     wantCaveat + `; no indexed entities for project "svc" at either version "v1" or "v2"; configured versions for project "svc": v1, v2; ` + hintSuffix,
		},
		{
			name:         "a four-segment prefix of 253 bytes is an empty intersection",
			prefix:       prefixOfLength(t, fourSegs, 253),
			configured:   map[string][]string{"svc": {"v1", "v2"}},
			req:          VersionDiffRequest{Project: "svc", From: "v1", To: "v2"},
			wantPatterns: []string{},
			wantMissing:  true,
			wantNote:     wantCaveat + `; no indexed entities for project "svc" at either version "v1" or "v2"; configured versions for project "svc": v1, v2; ` + hintSuffix,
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
			var listed []gtypes.EntityState
			for _, e := range tt.store {
				if !slices.Contains(tt.omit, e.ID) {
					listed = append(listed, e)
				}
			}
			server := &patternServer{store: listed}
			byID := make(map[string]gtypes.EntityState, len(tt.store))
			for _, e := range tt.store {
				byID[e.ID] = e
			}
			reader := &storeReader{store: byID}
			cfg := Config{Prefix: tt.prefix, MaxEntities: tt.maxEntities}

			resp, pairs, err := scopedDiff(context.Background(), prefixQuerier{client: server}, reader, tt.req, cfg, tt.configured, "")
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
	store := []gtypes.EntityState{
		goFunc(runV1, "v1", "Run", "a"), goFunc(stableV1, "v1", "Stable", "s"),
		goFunc(runV2, "v2", "Run", "b"), goFunc(stableV2, "v2", "Stable", "s"),
	}
	req := VersionDiffRequest{Project: "svc", From: "v1", To: "v2"}
	for _, tt := range []struct {
		max           int
		pageCap       int
		wantIDs       []string
		wantLimits    []int // the Limit each wire request carried
		wantUnchecked []string
	}{
		// Pages cut at one entity: each continuation asks only for what is left.
		{max: 3, pageCap: 1, wantIDs: []string{runV1, stableV1, runV2}, wantLimits: []int{3, 2, 1}, wantUnchecked: []string{"v2"}},
		{max: 3, wantIDs: []string{runV1, stableV1, runV2}, wantLimits: []int{3, 1}, wantUnchecked: []string{"v2"}},
		{max: 2, wantIDs: []string{runV1, stableV1}, wantLimits: []int{2}, wantUnchecked: []string{"v2"}},
		{max: 1, wantIDs: []string{runV1}, wantLimits: []int{1}, wantUnchecked: []string{"v1", "v2"}},
		{max: 4, wantIDs: []string{runV1, stableV1, runV2, stableV2}, wantLimits: []int{4, 2}},
	} {
		server := &patternServer{store: store, pageCap: tt.pageCap}
		got, unchecked, err := listVersions(context.Background(), prefixQuerier{client: server}, "acme.semsource", req, tt.max)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(got))
		for _, e := range got {
			ids = append(ids, e.ID)
		}
		limits := make([]int, 0, len(server.requests))
		for _, r := range server.requests {
			limits = append(limits, r.Limit)
		}
		if !slices.Equal(ids, tt.wantIDs) || !slices.Equal(limits, tt.wantLimits) || !slices.Equal(unchecked, tt.wantUnchecked) {
			t.Errorf("max %d: ids=%q limits=%v unchecked=%q; want %q %v %q", tt.max, ids, limits, unchecked, tt.wantIDs, tt.wantLimits, tt.wantUnchecked)
		}
	}
}

// spec: version-change-detection / Version diff reads only the requested versions and names the versions to try
func TestVersionPattern(t *testing.T) {
	for _, tt := range []struct {
		prefix, project, version, want string
		ok, wantErr                    bool
	}{
		{prefix: "", project: "svc", version: "v1", want: "*.*.svc-v1.*.*.*", ok: true},
		{prefix: "acme", project: "svc", version: "v1", want: "acme.*.svc-v1.*.*.*", ok: true},
		{prefix: "acme.semsource.", project: "Core/API", version: "v1.2", want: "acme.semsource.Core-API-v1-2.*.*.*", ok: true},
		{prefix: "acme.semsource.svc-v1", project: "svc", version: "v1", want: "acme.semsource.svc-v1.*.*.*", ok: true},
		{prefix: "acme.semsource.svc-v1.golang", project: "svc", version: "v1", want: "acme.semsource.svc-v1.golang.*.*", ok: true},
		{prefix: "acme.semsource", project: boundaryProject, version: "v1", want: "acme.semsource." + boundaryV1 + ".*.*.*", ok: true},
		{prefix: "acme.semsource.svc-v2", project: "svc", version: "v1"},
		{prefix: "acme.semsource.*", project: "svc", version: "v1", wantErr: true},
		{prefix: "acme.semsource.svc-v1.*", project: "svc", version: "v1", wantErr: true},
		{prefix: "acme.semsource.svc-v1.golang.function.Run.extra", project: "svc", version: "v1", wantErr: true},
		{prefix: "acme.semsource.bad seg", project: "svc", version: "v1", wantErr: true},
	} {
		got, ok, err := versionPattern(tt.prefix, tt.project, tt.version)
		if got != tt.want || ok != tt.ok || (err != nil) != tt.wantErr {
			t.Errorf("versionPattern(%q, %q, %q) = %q, %v, %v; want %q, %v, error %v", tt.prefix, tt.project, tt.version, got, ok, err, tt.want, tt.ok, tt.wantErr)
		}
	}
}

// spec: version-change-detection / Version diff reads only the requested versions and names the versions to try
func TestScopedDiffRefusesANonLiteralPrefix(t *testing.T) {
	server := &patternServer{store: []gtypes.EntityState{goFunc(runV1, "v1", "Run", "a")}}
	req := VersionDiffRequest{Project: "svc", From: "v1", To: "v2"}
	_, _, err := scopedDiff(context.Background(), prefixQuerier{client: server}, &storeReader{}, req, Config{Prefix: "acme.semsource.*"}, nil, "")
	if err == nil || !strings.Contains(err.Error(), `configured prefix "acme.semsource.*"`) {
		t.Fatalf("err = %v; want the configured prefix refused", err)
	}
	if len(server.requests) != 0 {
		t.Fatalf("requests = %d; want none", len(server.requests))
	}
}
