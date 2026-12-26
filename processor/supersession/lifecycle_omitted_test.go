package supersession

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	semvocab "github.com/c360studio/semengine/vocabulary"
	"github.com/c360studio/semsource/graph"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// The entities a config source publishes for svc/go.mod, and one from another
// system. Literal IDs: system is the third segment.
const (
	svcModule = "acme.semsource.svc-cfg.config.module.svc"
	svcDep    = "acme.semsource.svc-cfg.config.dependency.d1"
	svcOwner  = "cfgfile-source/svc"
	// svcManifest is the file's manifest entity, which declares the other two
	// (#421 D1).
	svcManifest = "acme.semsource.svc-cfg.config.manifest.go-mod"
)

// exactReadMutator is replayMutator with its exact-ID reads and its writes
// recorded. A read answers from the store Reconcile writes; a missing entity is
// refused as graph-ingest's entity verb refuses it (entity_not_found), and
// every read fails with readErr when that is set.
type exactReadMutator struct {
	*replayMutator
	reads   []string
	written []string
	readErr error
}

func (m *exactReadMutator) ReadAuthoritative(_ context.Context, id string) (*gtypes.ExactEntity, error) {
	m.reads = append(m.reads, id)
	if m.readErr != nil {
		return nil, m.readErr
	}
	e, ok := m.entities[id]
	if !ok {
		return nil, &projection.MutationError{
			Operation: projection.MutationOperationReadAuthoritative, Kind: projection.MutationNotFound,
			Class: errs.ErrorInvalid, Code: gtypes.ErrorCodeEntityNotFound, Commit: projection.CommitNotCommitted,
			Err: errs.ClassifiedCode(errs.ErrorInvalid, gtypes.ErrorCodeEntityNotFound, fmt.Errorf("not found: %s", id)),
		}
	}
	return &gtypes.ExactEntity{Entity: &e, KVRevision: 1}, nil
}

func (m *exactReadMutator) Reconcile(ctx context.Context, r projection.ReconcileMutation) (projection.MutationReceipt, error) {
	m.written = append(m.written, r.EntityID)
	return m.replayMutator.Reconcile(ctx, r)
}

func manifestEntity(id, manifest, owner string) gtypes.EntityState {
	return gtypes.EntityState{ID: id, Triples: []message.Triple{
		{Subject: id, Predicate: source.ConfigFilePath, Object: manifest},
		{Subject: id, Predicate: source.EntityLifecycleOwner, Object: owner},
		{Subject: id, Predicate: semvocab.EntityIndexingProfile, Object: graph.IndexingProfileContent},
	}}
}

// declaringEntity is a manifest entity declaring ids.
func declaringEntity(id, manifest, owner string, ids ...string) gtypes.EntityState {
	e := manifestEntity(id, manifest, owner)
	for _, d := range ids {
		e.Triples = append(e.Triples, message.Triple{Subject: id, Predicate: source.ConfigDeclares, Object: d, Datatype: message.EntityReferenceDatatype})
	}
	return e
}

// omissionStep is one lifecycle pass. The listing it enumerates is the store's
// current contents less omit, the entities a prefix listing skipped although
// they exist for the whole listing (#424).
type omissionStep struct {
	system, owner string   // the request's scope; svc-cfg and svcOwner when empty
	manifest      bool     // svc/go.mod exists on disk while the pass runs
	omit          []string // live entities the listing leaves out
	drop          []string // entities deleted from the graph before the pass
	readErr       error    // every exact read fails with it
	wantReads     []string // exact-ID reads the pass makes
	wantWrites    []string // entities the pass marks or clears, sorted
	wantErr       bool
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Config-file entities go stale with their manifest
// spec: openspec/specs/entity-staleness/spec.md#Requirement: A staleness sweep judges only the entities its own root produced
func TestLifecyclePassJudgesMarkedEntitiesTheListingOmitted(t *testing.T) {
	// Every case starts as the manifest's deletion leaves it: every entity marked.
	deleted := omissionStep{wantWrites: []string{svcDep, svcManifest, svcModule}}
	unavailable := &projection.MutationError{
		Operation: projection.MutationOperationReadAuthoritative, Kind: projection.MutationUnavailable,
		Class: errs.ErrorTransient, Commit: projection.CommitNotCommitted, Err: errors.New("nats: timeout"),
	}

	tests := []struct {
		name      string
		steps     []omissionStep
		wantStale []string // entities carrying the marker after the last pass, sorted
	}{
		{
			name: "re-create clears an entity the listing omitted",
			steps: []omissionStep{deleted,
				{manifest: true, omit: []string{svcDep}, wantReads: []string{svcDep}, wantWrites: []string{svcDep, svcManifest, svcModule}},
			},
		},
		{
			name: "a pass after the clear reads nothing",
			steps: []omissionStep{deleted,
				{manifest: true, omit: []string{svcDep}, wantReads: []string{svcDep}, wantWrites: []string{svcDep, svcManifest, svcModule}},
				{manifest: true, omit: []string{svcDep}},
			},
		},
		{
			name: "an omitted entity that is gone is forgotten without a write or an error",
			steps: []omissionStep{deleted,
				{manifest: true, drop: []string{svcDep}, wantReads: []string{svcDep}, wantWrites: []string{svcManifest, svcModule}},
				{manifest: true},
			},
		},
		{
			name: "an omitted entity in another system is not read",
			steps: []omissionStep{deleted,
				{system: "web-cfg", manifest: true, omit: []string{svcDep}},
			},
			wantStale: []string{svcDep, svcManifest, svcModule},
		},
		{
			name: "an omitted entity of another owner is not read",
			steps: []omissionStep{deleted,
				{owner: "cfgfile-source/web", manifest: true, omit: []string{svcDep}},
			},
			wantStale: []string{svcDep, svcManifest, svcModule},
		},
		{
			name: "a failed exact read fails the pass and the next pass reads again",
			steps: []omissionStep{deleted,
				{manifest: true, omit: []string{svcDep}, readErr: unavailable, wantReads: []string{svcDep}, wantWrites: []string{svcManifest, svcModule}, wantErr: true},
				{manifest: true, omit: []string{svcDep}, wantReads: []string{svcDep}, wantWrites: []string{svcDep}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			manifest := filepath.Join(root, "svc", "go.mod")
			m := &exactReadMutator{replayMutator: &replayMutator{entities: map[string]gtypes.EntityState{
				svcModule:   manifestEntity(svcModule, manifest, svcOwner),
				svcDep:      manifestEntity(svcDep, manifest, svcOwner),
				svcManifest: declaringEntity(svcManifest, manifest, svcOwner, svcModule, svcDep),
			}}}
			p := &replayRequester{}
			c := replayComponent(p, nil)
			c.mutClient = m

			for i, step := range tt.steps {
				setManifest(t, manifest, step.manifest)
				for _, id := range step.drop {
					delete(m.entities, id)
				}
				p.pages = map[string]gtypes.PrefixQueryResponse{"": {Entities: listing(m.entities, step.omit)}}
				m.reads, m.written, m.readErr = nil, nil, step.readErr

				req := graph.LifecycleRunRequest{Org: "acme", Systems: []string{"svc-cfg"}, RootPath: root,
					Reason: graph.LifecycleReasonFileDeleted, Owner: svcOwner}
				if step.system != "" {
					req.Systems = []string{step.system}
				}
				if step.owner != "" {
					req.Owner = step.owner
				}
				_, err := c.runLifecyclePass(context.Background(), req)
				if (err != nil) != step.wantErr {
					t.Fatalf("pass %d: err = %v, wantErr %v", i+1, err, step.wantErr)
				}
				slices.Sort(m.written)
				if !slices.Equal(m.written, step.wantWrites) {
					t.Fatalf("pass %d: writes = %q, want %q", i+1, m.written, step.wantWrites)
				}
				if !slices.Equal(m.reads, step.wantReads) {
					t.Fatalf("pass %d: exact reads = %q, want %q", i+1, m.reads, step.wantReads)
				}
			}
			var stale []string
			for id, e := range m.entities {
				if isMarkedStale(e.Triples) {
					stale = append(stale, id)
				}
			}
			slices.Sort(stale)
			if !slices.Equal(stale, tt.wantStale) {
				t.Fatalf("still stale after the last pass: %q, want %q", stale, tt.wantStale)
			}
		})
	}
}

// A pass that learns by exact read that the graph holds more than max_entities
// is refused before any write, as a complete listing of the same graph is.
//
// spec: openspec/specs/entity-staleness/spec.md#Requirement: Config-file entities go stale with their manifest
func TestLifecyclePassCountsExactReadsAgainstMaxEntities(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "svc", "go.mod")
	m := &exactReadMutator{replayMutator: &replayMutator{entities: map[string]gtypes.EntityState{
		svcDep: manifestEntity(svcDep, manifest, svcOwner),
	}}}
	p := &replayRequester{}
	c := replayComponent(p, nil)
	c.mutClient = m
	c.config.MaxEntities = 1
	req := graph.LifecycleRunRequest{Org: "acme", Systems: []string{"svc-cfg"}, RootPath: root,
		Reason: graph.LifecycleReasonFileDeleted, Owner: svcOwner}

	// Pass 1: one entity, manifest gone: within the limit, marked.
	p.pages = map[string]gtypes.PrefixQueryResponse{"": {Entities: listing(m.entities, nil)}}
	if _, err := c.runLifecyclePass(context.Background(), req); err != nil {
		t.Fatalf("pass 1: %v", err)
	}
	if !slices.Equal(m.written, []string{svcDep}) {
		t.Fatalf("pass 1: writes = %q, want the dependency marked", m.written)
	}

	// Pass 2: the graph now holds two entities; the listing shows only the new one.
	setManifest(t, manifest, true)
	m.entities[svcModule] = manifestEntity(svcModule, manifest, svcOwner)
	p.pages = map[string]gtypes.PrefixQueryResponse{"": {Entities: listing(m.entities, []string{svcDep})}}
	m.written = nil
	if _, err := c.runLifecyclePass(context.Background(), req); err == nil {
		t.Fatal("pass 2: no error, want the max_entities refusal")
	}
	if len(m.written) != 0 {
		t.Fatalf("pass 2: writes = %q, want none", m.written)
	}
}

// listing is the store's entities in ID order, less omit.
func listing(store map[string]gtypes.EntityState, omit []string) []gtypes.EntityState {
	var out []gtypes.EntityState
	for id, e := range store {
		if !slices.Contains(omit, id) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b gtypes.EntityState) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func setManifest(t *testing.T, path string, present bool) {
	t.Helper()
	if !present {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("module example.com/svc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestNamedConfigDeleteUnderARelativeRoot(t *testing.T) {
	// Review round 4, finding 2: a config entity's path is absolute. A named
	// delete of go.mod gives it file_deleted whether the request spells its
	// root absolute or relative ("." for the working directory), through
	// admission and the pass.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	manifest := filepath.Join(root, "go.mod") // never created: deleted
	for name, spelling := range map[string]string{"absolute": root, "relative": "."} {
		t.Run(name, func(t *testing.T) {
			m := &exactReadMutator{replayMutator: &replayMutator{entities: map[string]gtypes.EntityState{
				svcModule: manifestEntity(svcModule, manifest, svcOwner),
			}}}
			p := &replayRequester{pages: map[string]gtypes.PrefixQueryResponse{"": {Entities: listing(m.entities, nil)}}}
			c := replayComponent(p, nil)
			c.mutClient = m
			req := graph.LifecycleRunRequest{Org: "acme", Systems: []string{"svc-cfg"}, RootPath: spelling,
				Reason: graph.LifecycleReasonFileDeleted, Owner: svcOwner, Deleted: []string{"./go.mod"}}
			if err := c.validateLifecycleRequest(req); err != nil {
				t.Fatalf("admission: %v", err)
			}
			if _, err := c.runLifecyclePass(context.Background(), normalizeLifecycleRequest(req)); err != nil {
				t.Fatalf("pass: %v", err)
			}
			if got := staleReason(m.entities[svcModule].Triples); got != graph.LifecycleReasonFileDeleted {
				t.Errorf("go.mod under root %q = %q, want file_deleted", spelling, got)
			}
		})
	}
}
