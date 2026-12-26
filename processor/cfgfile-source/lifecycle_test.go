package cfgfilesource

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Every published cfgfile entity names its root's lifecycle owner and its
// declaring manifest, so a sweep of that root can judge it (#393).
// spec: entity-staleness / Config-file entities go stale with their manifest
func TestCfgfileEveryPublishedEntityCarriesOwnerAndManifestPath(t *testing.T) {
	root := t.TempDir()
	f := newCfgFixture(t, root)
	gomod := writeFile(t, root, "svc/go.mod", twoDeps)
	docker := writeFile(t, root, "img/Dockerfile", "FROM golang:1.23\n")
	f.seed()

	owner := source.EntityLifecycleOwner + "=" + graph.LifecycleOwner("cfgfile-source", root)
	published := f.groupStatements()
	// Each manifest also publishes its manifest entity (#421 D1).
	if len(published) != 6 {
		t.Fatalf("published %d entities, want module + 2 deps + image + 2 manifest entities", len(published))
	}
	for subject, stmts := range published {
		if !slices.Contains(stmts, owner) {
			t.Errorf("%s carries no %s", subject, owner)
		}
		want := source.ConfigFilePath + "=" + gomod
		if strings.Contains(subject, ".config.image.") || strings.Contains(subject, ".config.manifest.dockerfile-") {
			want = source.ConfigFilePath + "=" + docker
		}
		if !slices.Contains(stmts, want) {
			t.Errorf("%s carries no %s: %v", subject, want, stmts)
		}
	}
}

// A version bump republishes the dependency under its existing ID, and the
// reconcile replaces the version fact in place (#393).
// spec: entity-identity-safety / Config-file dependency and image identity excludes the version
func TestCfgfileVersionBumpReconcilesTheDependencyInPlace(t *testing.T) {
	root := t.TempDir()
	f := newCfgFixture(t, root)
	path := writeFile(t, root, "go.mod", "module example.com/svc\n\ngo 1.22\n\nrequire github.com/a/b v1.2.0\n")
	f.seed()
	var depID string
	for subject := range f.groupStatements() {
		if strings.Contains(subject, ".config.dependency.") {
			depID = subject
		}
	}
	if depID == "" {
		t.Fatal("seed published no dependency")
	}

	writeFile(t, root, "go.mod", "module example.com/svc\n\ngo 1.22\n\nrequire github.com/a/b v1.3.0\n")
	f.client.reset()
	f.watchModify(root, path)

	if ids := f.rec.IDs(); !slices.Contains(ids, depID) {
		t.Fatalf("reconciled %v; want the bumped dependency %s reconciled in place", ids, depID)
	}
	var versions []string
	for _, st := range f.groupStatements()[depID] {
		if v, ok := strings.CutPrefix(st, source.ConfigDepVersion+"="); ok {
			versions = append(versions, v)
		}
	}
	if want := []string{"v1.3.0"}; !reflect.DeepEqual(versions, want) {
		t.Errorf("republished versions = %v, want %v", versions, want)
	}
}

// The lifecycle request is scoped by the system the entities carry and owned
// by the absolute root its entities were stamped with (#393).
// spec: entity-staleness / Config-file entities go stale with their manifest
func TestCfgfileLifecycleRequest(t *testing.T) {
	for _, tc := range []struct {
		name, project, instance, wantSystem, wantOwner string
	}{
		// 8b7f48fd82ee = first 12 hex of sha256("/workspace/svc").
		{"path-derived system", "", "", "svc", "cfgfile-source/8b7f48fd82ee"},
		{"project override", "Acme.Core", "cfgfile-source-acme", "acme-core", "cfgfile-source-acme/8b7f48fd82ee"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Component{authority: entityid.Authority{Org: "acme", Platform: "test-a1b2c3"},
				config: Config{Org: "acme", Project: tc.project, InstanceName: tc.instance}}
			got := c.lifecycleRequest("/workspace/svc", graph.LifecycleReasonFileDeleted)
			want := graph.LifecycleRunRequest{
				Org: "acme", Systems: []string{tc.wantSystem}, RootPath: "/workspace/svc",
				Reason: graph.LifecycleReasonFileDeleted, Owner: tc.wantOwner,
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("lifecycleRequest = %+v, want %+v", got, want)
			}
		})
	}
}

// spec: entity-staleness / Config-file entities go stale with their manifest
func TestCfgfileRootsForPath(t *testing.T) {
	c := &Component{config: Config{Paths: []string{"/workspace/svc", "/workspace/web", "/workspace/svc"}}}
	for _, tc := range []struct {
		path string
		want []string
	}{
		{"/workspace/svc/go.mod", []string{"/workspace/svc"}},
		{"/workspace/web/sub/package.json", []string{"/workspace/web"}},
		{"/workspace/svc-extra/go.mod", nil},
		{filepath.Join("/elsewhere", "go.mod"), nil},
	} {
		if got := c.rootsForPath(tc.path); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("rootsForPath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
	// A filesystem-root source contains every absolute path (PR #422 review).
	fsRoot := &Component{config: Config{Paths: []string{"/"}}}
	if got := fsRoot.rootsForPath("/workspace/go.mod"); !reflect.DeepEqual(got, []string{"/"}) {
		t.Errorf("rootsForPath under / = %v, want [/]", got)
	}
}

// A watch:false source is a frozen snapshot that never goes stale, so its
// seed sweeps nothing; a watching source sweeps every root (#393).
// spec: entity-staleness / Config-file entities go stale with their manifest
func TestCfgfileSeedSweepOnlyWhenWatching(t *testing.T) {
	paths := []string{"/workspace/svc", "/workspace/web"}
	frozen := &Component{config: Config{Paths: paths, WatchEnabled: false}}
	if got := frozen.seedSweepRoots(); len(got) != 0 {
		t.Errorf("watch:false seed sweeps %v, want none", got)
	}
	watching := &Component{config: Config{Paths: paths, WatchEnabled: true}}
	if got := watching.seedSweepRoots(); !reflect.DeepEqual(got, paths) {
		t.Errorf("watching seed sweeps %v, want %v", got, paths)
	}
}

// The seed sweep marks its requests, and sends a refused one again every 30
// seconds until it is accepted; a watch trigger is sent once, unmarked.
// spec: entity-staleness / A seed sweep is not lost to the boot
func TestCfgfileSeedSweepSendsARefusedRequestAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent []graph.LifecycleRunRequest
		refuse := 1
		c := &Component{authority: entityid.Authority{Org: "acme", Platform: "test-a1b2c3"},
			config: Config{Org: "acme", Paths: []string{"/workspace/svc", "/workspace/web"}, WatchEnabled: true},
			logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			publishLifecycle: func(_ context.Context, req graph.LifecycleRunRequest) error {
				sent = append(sent, req)
				if len(sent) <= refuse {
					return errors.New("refused")
				}
				return nil
			}}
		start := time.Now()
		c.seedSweep(context.Background())
		if took := time.Since(start); took != 30*time.Second {
			t.Errorf("one refusal took %v, want 30s", took)
		}
		var roots []string
		for _, req := range sent {
			if !req.SeedSweep || req.Reason != graph.LifecycleReasonPathMissing {
				t.Errorf("seed sweep sent %+v, want it marked, with reason path_missing", req)
			}
			roots = append(roots, req.RootPath)
		}
		if want := []string{"/workspace/svc", "/workspace/svc", "/workspace/web"}; !reflect.DeepEqual(roots, want) {
			t.Errorf("sent %v, want %v", roots, want)
		}

		sent, refuse = nil, 1
		c.triggerLifecycleRuns(context.Background(), "/workspace/svc/go.mod")
		if err := c.workers.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(sent) != 1 || sent[0].SeedSweep {
			t.Errorf("a refused watch trigger sent %+v, want one unmarked request", sent)
		}
	})
}
