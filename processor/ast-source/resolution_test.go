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
