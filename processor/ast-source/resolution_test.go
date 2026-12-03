package astsource

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/entitypub"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// newGoFixture is a fold fixture over a Go module whose caller depends on a
// sibling package's field type: dep.Deps.Client is *A, and both A and B
// declare Run.
func newGoFixture(t *testing.T) *foldFixture {
	t.Helper()
	root := t.TempDir()
	f := &foldFixture{t: t, root: root, client: &recordingClient{}}
	f.write("go.mod", "module example.com/app\n")
	f.write("dep/types.go", "package dep\ntype A struct{}\nfunc (*A) Run() {}\ntype B struct{}\nfunc (*B) Run() {}\n")
	f.write("dep/deps.go", "package dep\ntype Deps struct{ Client *A }\n")
	f.write("caller/caller.go", "package caller\nimport \"example.com/app/dep\"\nfunc Call(d dep.Deps) { d.Client.Run() }\n")

	auth := entityid.Authority{Org: "acme", Platform: "test"}
	parser, err := semsourceast.DefaultRegistry.CreateParser("go", auth, "proj", root)
	if err != nil {
		t.Fatalf("create parser: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	pub, err := entitypub.New(f.client, logger)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	f.ctx = ctx
	pub.Start(ctx)
	t.Cleanup(func() { _ = pub.Stop(context.Background()) })
	f.pw = &pathWatcher{
		root:         root,
		scopedSystem: "proj",
		owner:        "ast-source",
		config:       WatchPathConfig{Org: "acme", Project: "proj"},
		parsers:      map[string]semsourceast.FileParser{"go": parser},
		routes:       map[string]string{".go": "go"},
		excludes:     map[string]bool{},
	}
	f.c = &Component{
		authority:  auth,
		logger:     logger,
		bodyStore:  newFakeStore(),
		publisher:  pub,
		distinct:   entitypub.NewDistinctTracker(),
		fileHashes: make(map[string]string),
		watchers:   []*pathWatcher{f.pw},
	}
	f.c.admitLookups(f.pw, parser)
	return f
}

// lastCalls returns the call targets of subject in the last message that
// published it.
func (f *foldFixture) lastCalls(subject string) []string {
	f.t.Helper()
	msgs := f.client.containing(subject)
	var calls []string
	for _, m := range msgs {
		var v any
		if err := json.Unmarshal(m, &v); err != nil {
			f.t.Fatalf("decode: %v", err)
		}
		var these []string
		walkTriples(v, func(s, p string, o any) {
			if s == subject && p == semsourceast.CodeCalls {
				if str, ok := o.(string); ok {
					these = append(these, str)
				}
			}
		})
		if len(these) > 0 {
			calls = these
		}
	}
	return calls
}

// TestReindex_DependencyEditReconcilesUnchangedCaller — editing only the field
// type a caller's chain walks changes the caller's resolved target without
// touching its bytes. The sweep republishes and reconciles the caller, so its
// edge moves from A.Run to B.Run; an idle sweep reconciles nothing (review
// round 1, finding 4).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestReindex_DependencyEditReconcilesUnchangedCaller(t *testing.T) {
	f := newGoFixture(t)
	rec := f.withReconcile()
	auth := entityid.Authority{Org: "acme", Platform: "test"}
	caller := semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeFunction, "Call", "caller/caller.go").ID
	runA := semsourceast.NewScopedCodeEntity(auth, "golang", "proj", semsourceast.TypeMethod, []string{"A"}, "Run", "dep/types.go").ID
	runB := semsourceast.NewScopedCodeEntity(auth, "golang", "proj", semsourceast.TypeMethod, []string{"B"}, "Run", "dep/types.go").ID

	f.seed()
	f.settle()
	if got := f.lastCalls(caller); !slices.Contains(got, runA) {
		t.Fatalf("seed: caller calls %v, want %s", got, runA)
	}
	f.reindex()
	f.settle()
	if ids := rec.reconciled(); len(ids) != 0 {
		t.Fatalf("an idle sweep reconciled %v", ids)
	}

	f.write("dep/deps.go", "package dep\ntype Deps struct{ Client *B }\n")
	f.reindex()
	f.settle()
	if !slices.Contains(rec.reconciled(), caller) {
		t.Errorf("unchanged caller was not reconciled after its target moved: %v", rec.reconciled())
	}
	got := f.lastCalls(caller)
	if !slices.Contains(got, runB) || slices.Contains(got, runA) {
		t.Errorf("after the edit the caller calls %v, want %s and not %s", got, runB, runA)
	}
}

// TestPathWatcher_AdmitsDirMatchesTheWalk — the admission rule handed to
// parsers refuses what parseDirectory skips: excluded and hidden directories
// and anything under a nested git root (finding 5).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestPathWatcher_AdmitsDirMatchesTheWalk(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"pkg/inner", "gen/x", ".hidden/x", "sub/.git", "sub/pkg"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pw := &pathWatcher{root: root, excludes: map[string]bool{"gen": true}}
	for dir, want := range map[string]bool{
		".":         true,
		"pkg":       true,
		"pkg/inner": true,
		"gen/x":     false,
		".hidden/x": false,
		"sub":       false,
		"sub/pkg":   false,
	} {
		if got := pw.admitsDir(dir); got != want {
			t.Errorf("admitsDir(%q) = %v, want %v", dir, got, want)
		}
	}
}

// goFixtureIDs are the caller and the two candidate targets of newGoFixture.
func goFixtureIDs() (caller, runA, runB string) {
	auth := entityid.Authority{Org: "acme", Platform: "test"}
	return semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeFunction, "Call", "caller/caller.go").ID,
		semsourceast.NewScopedCodeEntity(auth, "golang", "proj", semsourceast.TypeMethod, []string{"A"}, "Run", "dep/types.go").ID,
		semsourceast.NewScopedCodeEntity(auth, "golang", "proj", semsourceast.TypeMethod, []string{"B"}, "Run", "dep/types.go").ID
}

// TestWatchThenSweep_EditRevertHistoryEndsOnTheCurrentTarget — seed X→A, move
// the dependency to B, edit and restore X through watch events (publishing X→B),
// restore the dependency to A, then sweep: X's restored bytes equal its seed
// bytes, but the recorded fingerprint names what watch last published, so the
// sweep republishes X→A (review round 2, finding 4).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestWatchThenSweep_EditRevertHistoryEndsOnTheCurrentTarget(t *testing.T) {
	f := newGoFixture(t)
	rec := f.withReconcile()
	caller, runA, runB := goFixtureIDs()
	original := "package caller\nimport \"example.com/app/dep\"\nfunc Call(d dep.Deps) { d.Client.Run() }\n"

	f.seed()
	f.write("dep/deps.go", "package dep\ntype Deps struct{ Client *B }\n")
	f.watchModify("dep/deps.go")
	f.write("caller/caller.go", original+"// edited\n")
	f.watchModify("caller/caller.go")
	f.write("caller/caller.go", original)
	f.watchModify("caller/caller.go")
	f.settle()
	if got := f.lastCalls(caller); !slices.Contains(got, runB) {
		t.Fatalf("after the watch edits the caller calls %v, want %s", got, runB)
	}

	f.write("dep/deps.go", "package dep\ntype Deps struct{ Client *A }\n")
	f.watchModify("dep/deps.go")
	before := len(rec.reconciled())
	f.reindex()
	f.settle()
	got := f.lastCalls(caller)
	if !slices.Contains(got, runA) || slices.Contains(got, runB) {
		t.Errorf("after restoring the dependency and sweeping, the caller calls %v, want %s only", got, runA)
	}
	if !slices.Contains(rec.reconciled()[before:], caller) {
		t.Errorf("the sweep did not reconcile the caller: %v", rec.reconciled()[before:])
	}
}

// TestSweep_RefusedEnqueueIsRetriedWithReconcile — a sweep whose publication
// of a changed caller is refused partway leaves it pending; the next healthy
// sweep republishes and reconciles it onto the new target (finding 4).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestSweep_RefusedEnqueueIsRetriedWithReconcile(t *testing.T) {
	f := newGoFixture(t)
	caller, runA, runB := goFixtureIDs()
	f.seed()
	f.settle()

	// An unstarted publisher with room for one entity and a 1ms wait refuses
	// the rest of the sweep.
	refusing, err := entitypub.New(f.client, f.c.logger, entitypub.WithCapacity(1), entitypub.WithSendTimeout(time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	healthy := f.c.publisher
	f.c.publisher = refusing
	f.write("dep/deps.go", "package dep\ntype Deps struct{ Client *B }\n")
	if _, _, err := f.c.reindexPath(f.ctx, f.pw); err != nil {
		t.Fatal(err)
	}
	if fp, _ := f.c.getFileHash(f.pw, "caller/caller.go"); fp != pendingReconcile {
		t.Fatalf("a refused changed caller recorded %q, want the pending marker", fp)
	}

	f.c.publisher = healthy
	rec := f.withReconcile()
	f.reindex()
	f.settle()
	if !slices.Contains(rec.reconciled(), caller) {
		t.Errorf("the retry did not reconcile the caller: %v", rec.reconciled())
	}
	if got := f.lastCalls(caller); !slices.Contains(got, runB) || slices.Contains(got, runA) {
		t.Errorf("after the retry the caller calls %v, want %s only", got, runB)
	}
}

// TestSeed_SymbolCapRemovesMethodTargets — with a per-file cap below the
// dependency file's symbol count, the source publishes that file's entity only,
// so no caller names a method in it (finding 5).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestSeed_SymbolCapRemovesMethodTargets(t *testing.T) {
	f := newGoFixture(t)
	f.c.config.MaxSymbolsPerFile = 2 // dep/types.go declares four
	caller, runA, runB := goFixtureIDs()
	f.seed()
	f.settle()
	if got := f.lastCalls(caller); slices.Contains(got, runA) || slices.Contains(got, runB) {
		t.Errorf("caller names a capped method: %v", got)
	}
	// The oracle that the cap applied: no entity is published under the
	// method's own ID.
	if n := len(f.client.containing(`"payload":{"id":"` + runA + `"`)); n != 0 {
		t.Fatalf("the cap did not strip %s (%d publications); the fixture is vacuous", runA, n)
	}
}
