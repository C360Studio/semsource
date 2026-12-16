package supersession

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semsource/entityid"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// Literal IDs as the Go parser builds them for project "svc": system
// ScopedSystemSlug("svc", version), domain golang, instance path-slug + name
// (+ receiver for methods). Hand-derived, not computed by the code under test.
const (
	runV1     = "acme.semsource.svc-v1.golang.function.cmd-run-go-Run"
	runV2     = "acme.semsource.svc-v2.golang.function.cmd-run-go-Run"
	stableV1  = "acme.semsource.svc-v1.golang.function.cmd-run-go-Stable"
	stableV2  = "acme.semsource.svc-v2.golang.function.cmd-run-go-Stable"
	goneV1    = "acme.semsource.svc-v1.golang.function.cmd-run-go-Gone"
	goneV2    = "acme.semsource.svc-v2.golang.function.cmd-run-go-Gone"
	lostV1    = "acme.semsource.svc-v1.golang.function.cmd-run-go-Lost"
	getAV1    = "acme.semsource.svc-v1.golang.method.cmd-run-go-A-Get"
	getAV2    = "acme.semsource.svc-v2.golang.method.cmd-run-go-A-Get"
	getBV2    = "acme.semsource.svc-v2.golang.method.cmd-run-go-B-Get"
	getV1     = "acme.semsource.svc-v1.golang.method.cmd-run-go-Get" // a method whose receiver gave no scope
	getV2     = "acme.semsource.svc-v2.golang.method.cmd-run-go-Get"
	tRunV1    = "acme.semsource.svc-v1.golang.method.cmd-run-go-T-Run"
	tRunV2    = "acme.semsource.svc-v2.golang.method.cmd-run-go-T-Run"
	tsRunV1   = "acme.semsource.svc-v1.typescript.function.src-run-ts-run"
	tsRunV2   = "acme.semsource.svc-v2.typescript.function.src-run-ts-run"
	newV2     = "acme.semsource.svc-v2.golang.function.cmd-run-go-New"
	unconfirm = " added/removed entries unconfirmed by exact read"

	// wantCaveat leads every listing-derived diff note while the listing
	// can omit an overwritten entity (C360Studio/semengine#821).
	wantCaveat = "entity listing may omit entities overwritten while it runs (C360Studio/semengine#821); diff may be incomplete"
)

// versionedEntity is a versioned code entity as ast-source publishes it.
func versionedEntity(id, version, path, name, ctype, pkg, body string) gtypes.EntityState {
	t := func(p, o string) message.Triple { return message.Triple{Subject: id, Predicate: p, Object: o} }
	return gtypes.EntityState{ID: id, Triples: []message.Triple{
		t(semsourceast.CodeProject, "svc"), t(semsourceast.CodeVersion, version),
		t(semsourceast.CodePath, path), t(semsourceast.DcTitle, name),
		t(semsourceast.CodeType, ctype), t(semsourceast.CodePackage, pkg),
		t(semsourceast.CodeBodyKey, "code:"+body),
	}}
}

func goFunc(id, version, name, body string) gtypes.EntityState {
	return versionedEntity(id, version, "cmd/run.go", name, "function", "main", body)
}

// storeReader answers exact reads from a store, as graph-ingest's entity verb
// does: a missing ID is entity_not_found; err, when set, fails every read.
type storeReader struct {
	store map[string]gtypes.EntityState
	err   error
	reads []string
}

func (r *storeReader) ReadAuthoritative(_ context.Context, id string) (*gtypes.ExactEntity, error) {
	r.reads = append(r.reads, id)
	if r.err != nil {
		return nil, r.err
	}
	e, ok := r.store[id]
	if !ok {
		m := &exactReadMutator{replayMutator: &replayMutator{entities: map[string]gtypes.EntityState{}}}
		return m.ReadAuthoritative(context.Background(), id)
	}
	return &gtypes.ExactEntity{Entity: &e, KVRevision: 1}, nil
}

// spec: version-change-detection / Version changeset query
func TestVersionDiffConfirmsOneSidedEntriesByExactRead(t *testing.T) {
	// longPath makes entityid.Build shorten the instance. The cut lands on a run
	// of separators that boundInstance trims, so the shortened ID ends below the
	// cap: a length check on the stored ID cannot tell it was shortened.
	longPath := strings.Repeat("a", 150) + strings.Repeat("/", 120) + "x.go"
	longV1 := entityid.Build("acme", "semsource", "svc-v1", "golang", "function",
		semsourceast.BuildInstanceID(longPath, "Long", semsourceast.TypeFunction))
	if len(longV1) >= semtypes.MaxEntityIDBytes || !strings.Contains(longV1, "aaaa-") {
		t.Fatalf("fixture: want a shortened ID below the cap, got %d bytes %q", len(longV1), longV1)
	}

	tests := []struct {
		name        string
		store       []gtypes.EntityState // every entity that exists
		omit        []string             // the listing leaves these out
		readErr     error
		budget      int
		prefix      string // the configured enumeration prefix; "" is the whole bucket
		wantCounts  DiffCounts
		wantStatus  map[string]string // change name -> status (listed changes)
		wantNote    string            // note fragments after the standing listing caveat
		wantReads   []string
		wantMissing bool // the response is the missing-version answer
	}{
		{
			name:       "to side omitted: recovered and compared, not removed",
			store:      []gtypes.EntityState{goFunc(runV1, "v1", "Run", "a"), goFunc(runV2, "v2", "Run", "b"), goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s")},
			omit:       []string{runV2},
			wantCounts: DiffCounts{Changed: 1, Unchanged: 1},
			wantStatus: map[string]string{"Run": statusChanged},
			wantReads:  []string{runV2},
		},
		{
			name:       "from side omitted: recovered and compared, not added",
			store:      []gtypes.EntityState{goFunc(runV1, "v1", "Run", "a"), goFunc(runV2, "v2", "Run", "b"), goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s")},
			omit:       []string{runV1},
			wantCounts: DiffCounts{Changed: 1, Unchanged: 1},
			wantStatus: map[string]string{"Run": statusChanged},
			wantReads:  []string{runV1},
		},
		{
			name:       "a miss on a Go function confirms the removal",
			store:      []gtypes.EntityState{goFunc(goneV1, "v1", "Gone", "g"), goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s")},
			wantCounts: DiffCounts{Removed: 1, Unchanged: 1},
			wantStatus: map[string]string{"Gone": statusRemoved},
			wantReads:  []string{goneV2},
		},
		{
			name: "a method moved to another receiver is removed, and the miss confirms it",
			store: []gtypes.EntityState{
				versionedEntity(getAV1, "v1", "cmd/run.go", "Get", "method", "main", "a"),
				versionedEntity(getBV2, "v2", "cmd/run.go", "Get", "method", "main", "a"),
				goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s"),
			},
			omit:       []string{getBV2},
			wantCounts: DiffCounts{Removed: 1, Unchanged: 1},
			wantStatus: map[string]string{"Get": statusRemoved},
			wantReads:  []string{getAV2},
		},
		{
			name:       "a miss confirms a method with no receiver in its ID",
			store:      []gtypes.EntityState{versionedEntity(getV1, "v1", "cmd/run.go", "Get", "method", "main", "a"), goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s")},
			wantCounts: DiffCounts{Removed: 1, Unchanged: 1},
			wantStatus: map[string]string{"Get": statusRemoved},
			wantReads:  []string{getV2},
		},
		{
			name:       "a miss confirms an ID shortened alike at both versions",
			store:      []gtypes.EntityState{versionedEntity(longV1, "v1", longPath, "Long", "function", "main", "l"), goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s")},
			wantCounts: DiffCounts{Removed: 1, Unchanged: 1},
			wantStatus: map[string]string{"Long": statusRemoved},
			wantReads:  []string{strings.Replace(longV1, ".svc-v1.", ".svc-v2.", 1)},
		},
		{
			name:       "a miss confirms a non-Go symbol",
			store:      []gtypes.EntityState{versionedEntity(tsRunV1, "v1", "src/run.ts", "run", "function", "", "t"), goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s")},
			wantCounts: DiffCounts{Removed: 1, Unchanged: 1},
			wantStatus: map[string]string{"run": statusRemoved},
			wantReads:  []string{tsRunV2},
		},
		{
			name:       "a version whose only entity was omitted is recovered",
			store:      []gtypes.EntityState{goFunc(runV1, "v1", "Run", "a"), goFunc(runV2, "v2", "Run", "a")},
			omit:       []string{runV2},
			wantCounts: DiffCounts{Unchanged: 1},
			wantStatus: map[string]string{},
			wantReads:  []string{runV2},
		},
		{
			name:        "a truly missing version is still answered as missing",
			store:       []gtypes.EntityState{goFunc(runV1, "v1", "Run", "a")},
			wantNote:    `no indexed entities for project "svc" at version "v2" (to)`,
			wantReads:   []string{runV2},
			wantStatus:  map[string]string{},
			wantMissing: true,
		},
		{
			name:        "a system-scoped prefix reads nothing outside it",
			store:       []gtypes.EntityState{goFunc(runV1, "v1", "Run", "a"), goFunc(runV2, "v2", "Run", "b")},
			prefix:      "acme.semsource.svc-v1",
			wantNote:    `no indexed entities for project "svc" at version "v2" (to)`,
			wantStatus:  map[string]string{},
			wantMissing: true,
		},
		{
			name:       "an omitted true addition is covered only by the listing caveat",
			store:      []gtypes.EntityState{goFunc(runV1, "v1", "Run", "a"), goFunc(runV2, "v2", "Run", "a"), goFunc(newV2, "v2", "New", "n")},
			omit:       []string{newV2},
			wantCounts: DiffCounts{Unchanged: 1},
			wantStatus: map[string]string{},
		},
		{
			name:       "a failed read leaves the entry unconfirmed",
			store:      []gtypes.EntityState{goFunc(goneV1, "v1", "Gone", "g"), goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s")},
			readErr:    errors.New("nats: timeout"),
			wantCounts: DiffCounts{Removed: 1, Unchanged: 1},
			wantStatus: map[string]string{"Gone": statusRemoved},
			wantNote:   "1" + unconfirm,
			wantReads:  []string{goneV2},
		},
		{
			name:       "entries past the read budget are unconfirmed",
			store:      []gtypes.EntityState{goFunc(goneV1, "v1", "Gone", "g"), goFunc(lostV1, "v1", "Lost", "l"), goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s")},
			budget:     1,
			wantCounts: DiffCounts{Removed: 2, Unchanged: 1},
			wantStatus: map[string]string{"Gone": statusRemoved, "Lost": statusRemoved},
			wantNote:   "1" + unconfirm,
			wantReads:  []string{goneV2},
		},
		{
			name: "a hit under another key joins the diff; both one-sided entries are unconfirmed",
			store: []gtypes.EntityState{
				versionedEntity(runV1, "v1", "cmd/run.go", "Run", "function", "main", "a"),
				versionedEntity(runV2, "v2", "cmd/run.go", "Run", "function", "other", "a"),
				goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s"),
			},
			omit:       []string{runV2},
			wantCounts: DiffCounts{Added: 1, Removed: 1, Unchanged: 1},
			wantNote:   "2" + unconfirm,
			wantReads:  []string{runV2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &storeReader{store: map[string]gtypes.EntityState{}, err: tt.readErr}
			var listed []gtypes.EntityState
			for _, e := range tt.store {
				r.store[e.ID] = e
				inScope := tt.prefix == "" || e.ID == tt.prefix || strings.HasPrefix(e.ID, tt.prefix+".")
				if inScope && !slices.Contains(tt.omit, e.ID) {
					listed = append(listed, e)
				}
			}
			budget := tt.budget
			if budget == 0 {
				budget = maxConfirmReads
			}
			req := VersionDiffRequest{Project: "svc", From: "v1", To: "v2"}

			resp, pairs := diffEntities(context.Background(), r, listed, req, tt.prefix, "", budget)

			wantNote := wantCaveat
			if tt.wantNote != "" {
				wantNote += "; " + tt.wantNote
			}
			if resp.Note != wantNote {
				t.Errorf("note = %q, want %q", resp.Note, wantNote)
			}
			if !slices.Equal(r.reads, tt.wantReads) {
				t.Errorf("reads = %q, want %q", r.reads, tt.wantReads)
			}
			if (pairs == nil) != tt.wantMissing {
				t.Fatalf("missing-version answer = %v, want %v", pairs == nil, tt.wantMissing)
			}
			if resp.Counts != tt.wantCounts {
				t.Errorf("counts = %+v, want %+v", resp.Counts, tt.wantCounts)
			}
			if tt.wantStatus != nil {
				got := map[string]string{}
				for _, ch := range resp.Changes {
					got[ch.Name] = ch.Status
				}
				for name, status := range tt.wantStatus {
					if got[name] != status {
						t.Errorf("%s = %q, want %q (changes %+v)", name, got[name], status, resp.Changes)
					}
				}
				if len(got) != len(tt.wantStatus) {
					t.Errorf("changes = %+v, want only %v", resp.Changes, tt.wantStatus)
				}
			}
		})
	}
}

// spec: version-change-detection / Version changeset query
func TestVersionDiffSpendsTheReadBudgetInIDOrder(t *testing.T) {
	// A package function Run and a method T.Run in one file tie on every
	// change sort field; with one read left, the read must go to the lower ID
	// (…function… < …method…) on every call, not to whichever map order picks.
	store := []gtypes.EntityState{
		goFunc(runV1, "v1", "Run", "a"), goFunc(runV2, "v2", "Run", "b"),
		versionedEntity(tRunV1, "v1", "cmd/run.go", "Run", "method", "main", "m"),
		versionedEntity(tRunV2, "v2", "cmd/run.go", "Run", "method", "main", "m"),
		goFunc(stableV1, "v1", "Stable", "s"), goFunc(stableV2, "v2", "Stable", "s"),
	}
	req := VersionDiffRequest{Project: "svc", From: "v1", To: "v2"}
	for i := 0; i < 50; i++ {
		r := &storeReader{store: map[string]gtypes.EntityState{}}
		var listed []gtypes.EntityState
		for _, e := range store {
			r.store[e.ID] = e
			if e.ID != runV2 && e.ID != tRunV2 {
				listed = append(listed, e)
			}
		}
		resp, _ := diffEntities(context.Background(), r, listed, req, "", "", 1)
		if !slices.Equal(r.reads, []string{runV2}) {
			t.Fatalf("call %d: reads = %q, want [%s]", i, r.reads, runV2)
		}
		if want := (DiffCounts{Removed: 1, Changed: 1, Unchanged: 1}); resp.Counts != want {
			t.Fatalf("call %d: counts = %+v, want %+v", i, resp.Counts, want)
		}
		if resp.Note != wantCaveat+"; 1"+unconfirm {
			t.Fatalf("call %d: note = %q", i, resp.Note)
		}
	}
}

// spec: version-change-detection / Added and removed entries are confirmed by exact read
func TestVersionDiffTreatsAVersionOutsideThePrefixAsAbsent(t *testing.T) {
	run1, run2 := goFunc(runV1, "v1", "Run", "a"), goFunc(runV2, "v2", "Run", "b")
	for _, tt := range []struct{ from, to, side string }{{"v1", "v2", "to"}, {"v2", "v1", "from"}} {
		r := &storeReader{store: map[string]gtypes.EntityState{runV1: run1, runV2: run2}}
		req := VersionDiffRequest{Project: "svc", From: tt.from, To: tt.to}
		resp, pairs := diffEntities(context.Background(), r, []gtypes.EntityState{run1}, req, "acme.semsource.svc-v1", "", maxConfirmReads)
		if len(r.reads) != 0 {
			t.Errorf("%s to %s: reads = %q, want none", tt.from, tt.to, r.reads)
		}
		want := wantCaveat + `; no indexed entities for project "svc" at version "v2" (` + tt.side + `)`
		if resp.Note != want || pairs != nil {
			t.Errorf("%s to %s: note = %q, want %q", tt.from, tt.to, resp.Note, want)
		}
	}
}

// spec: version-change-detection / Unconfirmed entries are counted in the note
func TestVersionDiffCountsAMissUnconfirmedWhereShorteningLeavesDoubt(t *testing.T) {
	short, long := "main", strings.Repeat("0123456789", 4)
	build := func(version, instance string) string {
		return entityid.Build("acme", "semsource", storedSystem("svc", version), "golang", "method", instance)
	}
	path := strings.Repeat("d", 180) + ".go"
	fits, tooLong := "run-go-A-Get", strings.Repeat("d", 180)+"-go-A-Get"
	if strings.HasSuffix(build(long, tooLong), "-go-A-Get") || !strings.HasSuffix(build(short, tooLong), "-go-A-Get") {
		t.Fatal("fixture: want the instance cut at the long version only")
	}
	for _, tt := range []struct {
		name, at, other, title, instance string
		want                             bool // unconfirmed
	}{
		{name: "fits both", at: short, other: long, title: "Get", instance: fits},
		{name: "fits both, shorter side read", at: long, other: short, title: "Get", instance: fits},
		{name: "does not fit the other side", at: short, other: long, title: "Get", instance: tooLong, want: true},
		{name: "cut here, the other side is shorter", at: long, other: short, title: "Get", instance: tooLong, want: true},
		{name: "ends in the hash of its name, the other side is longer", at: short, other: long, title: "_get", instance: "run-go-A-get-bf5faa53"},
		{name: "ends in the hash of its name, the other side is shorter", at: long, other: short, title: "_get", instance: "run-go-A-get-bf5faa53", want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			keep := func(v string) gtypes.EntityState {
				return versionedEntity(build(v, "run-go-A-Keep"), v, "run.go", "Keep", "method", "main", "k")
			}
			gone := versionedEntity(build(tt.at, tt.instance), tt.at, path, tt.title, "method", "main", "g")
			for _, req := range []VersionDiffRequest{{Project: "svc", From: tt.at, To: tt.other}, {Project: "svc", From: tt.other, To: tt.at}} {
				resp, _ := diffEntities(context.Background(), &storeReader{}, []gtypes.EntityState{gone, keep(short), keep(long)}, req, "", "", maxConfirmReads)
				want := wantCaveat
				if tt.want {
					want += "; 1" + unconfirm
				}
				if resp.Note != want {
					t.Errorf("%s to %s: note = %q, want %q", req.From, req.To, resp.Note, want)
				}
				if resp.Counts.Added+resp.Counts.Removed != 1 || resp.Counts.Unchanged != 1 {
					t.Errorf("counts = %+v", resp.Counts)
				}
			}
		})
	}
}
