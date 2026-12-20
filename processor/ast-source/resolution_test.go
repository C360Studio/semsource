package astsource

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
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
// spec: rust-symbol-extraction / Cargo build output is not source
func TestPathWatcher_AdmitsDirMatchesTheWalk(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"pkg/inner", "gen/x", ".hidden/x", "sub/.git", "sub/pkg", "target/out", "src/target"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "target", "CACHEDIR.TAG"), nil, 0o644); err != nil {
		t.Fatal(err)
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

		"target":     false, // Cargo's output, by its tag
		"target/out": false,
		"src/target": true,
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

// payloadIDs returns the subject IDs of every entity payload published so far,
// in order.
func (f *foldFixture) payloadIDs() []string {
	f.t.Helper()
	f.client.mu.Lock()
	msgs := slices.Clone(f.client.msgs)
	f.client.mu.Unlock()
	var ids []string
	for _, m := range msgs {
		var v struct {
			Payload struct {
				ID string `json:"id"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(m, &v); err != nil {
			f.t.Fatalf("decode: %v", err)
		}
		ids = append(ids, v.Payload.ID)
	}
	return ids
}

const twoFuncCaller = "package caller\nimport \"example.com/app/dep\"\nfunc Call(d dep.Deps) { d.Client.Run() }\nfunc Other() {}\n"

// TestSeed_PartialEnqueueKeepsTheReconcileOwed — the seed's publication of
// the caller is refused once the file entity and Call → A.Run fill the queue,
// and they are delivered. The dependency then becomes an interface, removing
// Call's only target while its bytes stay the same; the next healthy sweep
// still asks to reconcile Call, which withdraws the delivered edge (review
// round 3, finding 4).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestSeed_PartialEnqueueKeepsTheReconcileOwed(t *testing.T) {
	caller, runA, _ := goFixtureIDs()

	// A healthy dry run measures how many payloads the seed enqueues up to
	// and including Call, so the refusing publisher takes exactly those.
	dry := newGoFixture(t)
	dry.write("caller/caller.go", twoFuncCaller)
	dry.seed()
	dry.settle()
	room := slices.Index(dry.payloadIDs(), caller) + 1
	if room == 0 {
		t.Fatalf("dry run never published %s", caller)
	}

	// The refusal comes from the full queue, never from a timer. The buffer
	// refuses a write whose deadline has already passed before it looks for
	// space (semengine buffer.WriteWithContext), so a short send timeout that
	// expired under load refused the caller's first payload with room left
	// (#573). With an hour-long timeout the seed waits at payload room+1, and
	// it is cancelled only once the queue holds exactly room.
	f := newGoFixture(t)
	f.write("caller/caller.go", twoFuncCaller)
	refusing, err := entitypub.New(f.client, f.c.logger, entitypub.WithCapacity(room), entitypub.WithSendTimeout(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	f.c.publisher = refusing
	seedCtx, cancelSeed := context.WithCancel(f.ctx)
	filled := make(chan struct{})
	go func() {
		defer close(filled)
		for refusing.Pending() < room && seedCtx.Err() == nil {
			runtime.Gosched()
		}
		cancelSeed()
	}()
	_, _ = f.c.seedPath(seedCtx, f.pw) // refused at payload room+1, by design
	cancelSeed()
	<-filled
	if n := refusing.Pending(); n != room {
		t.Fatalf("the seed enqueued %d payloads, want exactly the measured room %d", n, room)
	}
	if fp, ok := f.c.getFileHash(f.pw, "caller/caller.go"); !ok || fp != pendingReconcile {
		t.Fatalf("a partly enqueued caller recorded %q (known=%v), want the pending marker", fp, ok)
	}
	refusing.Start(f.ctx)
	t.Cleanup(func() { _ = refusing.Stop(context.Background()) })
	f.settle()
	if got := f.lastCalls(caller); !slices.Contains(got, runA) {
		t.Fatalf("the partial seed did not deliver Call → A.Run: %v", got)
	}

	rec := f.withReconcile()
	f.write("dep/deps.go", "package dep\ntype runner interface{ Run() }\ntype Deps struct{ Client runner }\n")
	f.reindex()
	f.settle()
	if !slices.Contains(rec.reconciled(), caller) {
		t.Errorf("the healthy sweep did not reconcile Call: %v", rec.reconciled())
	}
	if got := f.payloadCalls(caller); slices.Contains(got, runA) {
		t.Errorf("after the retry Call's payload still names %s: %v", runA, got)
	}
}

// payloadCalls returns the call targets in the last payload whose subject is
// id, empty when that payload names none (lastCalls skips such payloads).
func (f *foldFixture) payloadCalls(id string) []string {
	f.t.Helper()
	return f.payloadTargets(id, semsourceast.CodeCalls)
}

// payloadTargets returns the objects of predicate in the last payload whose
// subject is id, empty when that payload names none.
func (f *foldFixture) payloadTargets(id, predicate string) []string {
	f.t.Helper()
	ids := f.payloadIDs()
	f.client.mu.Lock()
	msgs := slices.Clone(f.client.msgs)
	f.client.mu.Unlock()
	last := -1
	for i, pid := range ids {
		if pid == id {
			last = i
		}
	}
	if last < 0 {
		f.t.Fatalf("%s was never published", id)
	}
	var v any
	if err := json.Unmarshal(msgs[last], &v); err != nil {
		f.t.Fatalf("decode: %v", err)
	}
	var targets []string
	walkTriples(v, func(s, p string, o any) {
		if str, ok := o.(string); ok && s == id && p == predicate {
			targets = append(targets, str)
		}
	})
	return targets
}

// TestSweep_BodyFaultKeepsTheReconcileOwed — a sweep that republishes the
// caller onto a new target while the body store is down skips its reconcile
// (protecting the stored body handles); once the store recovers, the next sweep
// reconciles it although neither its bytes nor its targets changed since
// (finding 4).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestSweep_BodyFaultKeepsTheReconcileOwed(t *testing.T) {
	f := newGoFixture(t)
	caller, runA, runB := goFixtureIDs()
	f.seed()
	f.settle()
	rec := f.withReconcile()

	store := f.c.bodyStore
	f.c.bodyStore, f.c.bodyStoreDown = nil, true
	f.write("dep/deps.go", "package dep\ntype Deps struct{ Client *B }\n")
	f.reindex()
	f.settle()
	if got := f.lastCalls(caller); !slices.Contains(got, runB) {
		t.Fatalf("the faulted sweep did not republish the caller onto %s: %v", runB, got)
	}
	if slices.Contains(rec.reconciled(), caller) {
		t.Fatalf("a body-faulted publication reconciled the caller, risking its body handles: %v", rec.reconciled())
	}

	f.c.bodyStore, f.c.bodyStoreDown = store, false
	before := len(rec.reconciled())
	f.reindex()
	f.settle()
	if !slices.Contains(rec.reconciled()[before:], caller) {
		t.Errorf("after the store recovered the sweep did not reconcile the caller: %v", rec.reconciled()[before:])
	}
	if got := f.lastCalls(caller); !slices.Contains(got, runB) || slices.Contains(got, runA) {
		t.Errorf("after the recovery the caller calls %v, want %s only", got, runB)
	}
}

// TestFold_CallerTargetsOnlySurvivingDefinitions — a/b.go and a-b.go share a
// file ID and a/b.go survives the fold; only a-b.go declares T.Unique, so the
// seed publishes no definition of it and no caller names it, nor does a watch
// event for the caller. Once a/b.go is deleted, the sweep releases a-b.go, publishes T.Unique and republishes the
// caller with the edge (finding 5). The same holds for an implements edge to
// a-b.go's UniqueI and a qualified reference to its T (go-interface-implementers D6).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestFold_CallerTargetsOnlySurvivingDefinitions(t *testing.T) {
	f := newGoFixture(t)
	f.write("a/b.go", "package a\nfunc B() {}\n")
	f.write("a-b.go", "package app\ntype T struct{}\nfunc (T) Unique() {}\ntype UniqueI interface { Unique() }\nconst K = 1\n")
	f.write("caller/use.go", "package caller\nimport root \"example.com/app\"\nfunc UseRoot(x root.T) { x.Unique() }\n"+
		"type Impl struct{ t root.T }\nfunc (Impl) Unique() {}\nfunc UseK() int { return root.K }\n")
	auth := entityid.Authority{Org: "acme", Platform: "test"}
	unique := semsourceast.NewScopedCodeEntity(auth, "golang", "proj", semsourceast.TypeMethod, []string{"T"}, "Unique", "a-b.go").ID
	useRoot := semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeFunction, "UseRoot", "caller/use.go").ID
	impl := semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeStruct, "Impl", "caller/use.go").ID
	uniqueI := semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeInterface, "UniqueI", "a-b.go").ID
	rootT := semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeStruct, "T", "a-b.go").ID
	useK := semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeFunction, "UseK", "caller/use.go").ID
	k := semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeConst, "K", "a-b.go").ID

	f.seed()
	f.settle()
	ids := f.payloadIDs()
	if !slices.Contains(ids, useRoot) {
		t.Fatalf("the seed did not publish %s", useRoot)
	}
	if slices.Contains(ids, unique) {
		t.Fatalf("the fold published %s; the fixture is vacuous", unique)
	}
	if got := f.lastCalls(useRoot); slices.Contains(got, unique) {
		t.Errorf("the caller names a definition the fold never published: %v", got)
	}
	noFolded := func(when string) {
		t.Helper()
		if got := f.payloadTargets(impl, semsourceast.CodeImplements); slices.Contains(got, uniqueI) {
			t.Errorf("%s: Impl implements a definition the fold never published: %v", when, got)
		}
		// base's exact value for the withheld definition (review round 1, finding 1)
		if got := f.payloadTargets(impl, semsourceast.CodeReferences); !slices.Equal(got, []string{"external:example.com/app.T"}) {
			t.Errorf("%s: Impl references %v, want base's [external:example.com/app.T]", when, got)
		}
		// a checked use of a withheld definition is withheld too (#716 review 1, finding 5)
		if got := f.payloadTargets(useK, semsourceast.CodeUses); slices.Contains(got, k) {
			t.Errorf("%s: UseK uses a definition the fold never published: %v", when, got)
		}
	}
	noFolded("seed")
	f.watchModify("caller/use.go")
	f.settle()
	if got := f.payloadCalls(useRoot); slices.Contains(got, unique) {
		t.Errorf("a watch event names a definition the fold never published: %v", got)
	}
	noFolded("watch")

	if err := os.Remove(filepath.Join(f.root, "a/b.go")); err != nil {
		t.Fatal(err)
	}
	f.reindex()
	f.settle()
	if !slices.Contains(f.payloadIDs(), unique) {
		t.Fatalf("the released file did not publish %s", unique)
	}
	if got := f.lastCalls(useRoot); !slices.Contains(got, unique) {
		t.Errorf("after the release the caller calls %v, want %s", got, unique)
	}
	if got := f.payloadTargets(impl, semsourceast.CodeImplements); !slices.Contains(got, uniqueI) {
		t.Errorf("after the release Impl implements %v, want %s", got, uniqueI)
	}
	if got := f.payloadTargets(impl, semsourceast.CodeReferences); !slices.Contains(got, rootT) {
		t.Errorf("after the release Impl references %v, want %s", got, rootT)
	}
	if got := f.payloadTargets(useK, semsourceast.CodeUses); !slices.Contains(got, k) {
		t.Errorf("after the release UseK uses %v, want %s", got, k)
	}
}

// TestReindex_InterfaceEditDropsStaleImplements — A and B in dep/types.go
// implement dep.Runner at seed. Adding Stop() to Runner, in another file,
// leaves types.go's bytes unchanged; the sweep still republishes A without the
// stale implements edge, because the fingerprint covers implements targets
// (go-interface-implementers D6).
//
// spec: code-reference-resolution / Go types implement in-repo interfaces their declared methods satisfy
func TestReindex_InterfaceEditDropsStaleImplements(t *testing.T) {
	f := newGoFixture(t)
	f.write("dep/runner.go", "package dep\ntype Runner interface { Run() }\n")
	auth := entityid.Authority{Org: "acme", Platform: "test"}
	a := semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeStruct, "A", "dep/types.go").ID
	runner := semsourceast.NewCodeEntity(auth, "golang", "proj", semsourceast.TypeInterface, "Runner", "dep/runner.go").ID

	f.seed()
	f.settle()
	if got := f.payloadTargets(a, semsourceast.CodeImplements); !slices.Equal(got, []string{runner}) {
		t.Fatalf("seed: A implements %v, want [%s]", got, runner)
	}

	f.write("dep/runner.go", "package dep\ntype Runner interface { Run(); Stop() }\n")
	f.reindex()
	f.settle()
	if got := f.payloadTargets(a, semsourceast.CodeImplements); len(got) != 0 {
		t.Errorf("after Runner gained Stop() and a sweep, A implements %v, want none", got)
	}
}

// TestFold_WithheldQualifiedReferenceKeepsBaseValue — review round 1,
// finding 1. a/b.go and q/r/w.go survive the collision fold, so a-b.go's T
// and q/r-w.go's W (package oddname, imported unaliased) are never published.
// Every qualified occurrence of them in a field, an embed, a parameter and a
// result must then carry exactly the value base published: the external
// marker for an import key, the raw spelling when the qualifier is no import
// key. Occurrences that never upgrade (competing build-variant declarations,
// an undeclared name, an external package, an excluded directory, an unbound
// qualifier) keep base's value throughout. Values are literals read from
// base's typeNameToEntityID. After the release, a sweep publishes the
// upgraded definition IDs.
//
// spec: code-reference-resolution / Go package-qualified type references resolve in-repo when certain
func TestFold_WithheldQualifiedReferenceKeepsBaseValue(t *testing.T) {
	f := newGoFixture(t)
	f.pw.excludes["gen"] = true
	f.write("a/b.go", "package a\nfunc B() {}\n")
	f.write("a-b.go", "package app\ntype T struct{}\n")
	f.write("q/r/w.go", "package r\nfunc RW() {}\n")
	f.write("q/r-w.go", "package oddname\ntype W struct{}\n")
	f.write("p/v_linux.go", "package p\ntype V struct{}\n")
	f.write("p/v_windows.go", "package p\ntype V struct{}\n")
	f.write("gen/g.go", "package gen\ntype G struct{}\n")
	f.write("caller/types.go", "package caller\nimport (\n\t\"time\"\n\troot \"example.com/app\"\n"+
		"\t\"example.com/app/gen\"\n\tpp \"example.com/app/p\"\n\t\"example.com/app/q\"\n)\n"+
		"type Field struct {\n\tx root.T\n\tw oddname.W\n\td time.Duration\n\tv pp.V\n\tm root.Missing\n\tg gen.G\n\tu zz.Z\n}\n"+
		"type Embed struct{ root.T }\n"+
		"func Use(x root.T) root.T { return x }\n"+
		"func UseOdd(w oddname.W) oddname.W { return w }\n")

	auth := entityid.Authority{Org: "acme", Platform: "test"}
	id := func(kind semsourceast.CodeEntityType, name, file string) string {
		return semsourceast.NewCodeEntity(auth, "golang", "proj", kind, name, file).ID
	}
	field := id(semsourceast.TypeStruct, "Field", "caller/types.go")
	embed := id(semsourceast.TypeStruct, "Embed", "caller/types.go")
	use := id(semsourceast.TypeFunction, "Use", "caller/types.go")
	useOdd := id(semsourceast.TypeFunction, "UseOdd", "caller/types.go")
	rootT := id(semsourceast.TypeStruct, "T", "a-b.go")
	oddW := id(semsourceast.TypeStruct, "W", "q/r-w.go")

	const (
		baseT = "external:example.com/app.T"
		baseW = "oddname.W" // "oddname" is no import key in base's table: raw spelling
	)
	unchanged := []string{
		"external:time.Duration",
		"external:example.com/app/p.V",
		"external:example.com/app.Missing",
		"external:example.com/app/gen.G",
		"zz.Z",
	}
	expect := func(when, t1, w1 string) {
		t.Helper()
		checks := []struct {
			subject, predicate string
			want               []string
		}{
			{field, semsourceast.CodeReferences, append([]string{t1, w1}, unchanged...)},
			{embed, semsourceast.CodeEmbeds, []string{t1}},
			{use, semsourceast.CodeParameter, []string{t1}},
			{use, semsourceast.CodeReturns, []string{t1}},
			{useOdd, semsourceast.CodeParameter, []string{w1}},
			{useOdd, semsourceast.CodeReturns, []string{w1}},
		}
		for _, c := range checks {
			if got := f.payloadTargets(c.subject, c.predicate); !slices.Equal(got, c.want) {
				t.Errorf("%s: %s %s =\n%v\nwant\n%v", when, c.subject, c.predicate, got, c.want)
			}
		}
	}

	f.seed()
	f.settle()
	ids := f.payloadIDs()
	if slices.Contains(ids, rootT) || slices.Contains(ids, oddW) {
		t.Fatalf("the fold published %s or %s; the fixture is vacuous", rootT, oddW)
	}
	expect("seed", baseT, baseW)

	f.watchModify("caller/types.go")
	f.settle()
	expect("caller watch edit", baseT, baseW)

	for _, rel := range []string{"a/b.go", "q/r/w.go"} {
		if err := os.Remove(filepath.Join(f.root, rel)); err != nil {
			t.Fatal(err)
		}
	}
	f.reindex()
	f.settle()
	ids = f.payloadIDs()
	if !slices.Contains(ids, rootT) || !slices.Contains(ids, oddW) {
		t.Fatalf("the release did not publish %s and %s", rootT, oddW)
	}
	expect("after release and sweep", rootT, oddW)
}
