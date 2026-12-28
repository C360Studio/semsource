package main

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	semconfig "github.com/c360studio/semengine/config"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/sourcespawn"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
)

// spec: openspec/specs/entity-identity-safety/spec.md#Requirement: Sources that would share an entity-ID system are refused
func TestCheckBootCollisions(t *testing.T) {
	checkout, sha := pinnedCheckout(t, "pinned")
	elsewhere, _ := pinnedCheckout(t, "other")
	pin := func(parent string) config.SourceEntry {
		return config.SourceEntry{Type: "ast", Path: "/" + parent + "/lib", Project: "github-com-acme-lib",
			Version: sha[:12], InstanceSuffix: "via-" + parent + "-lib"}
	}
	operator := config.SourceEntry{Type: "ast", Path: checkout, Project: "github-com-acme-lib", Version: sha[:12]}
	moved := operator
	moved.Path = elsewhere
	cases := []struct {
		name    string
		entries []config.SourceEntry
		pins    int // the first pins entries are filed as submodule pins
		refused bool
	}{
		{"two pins of one SHA", []config.SourceEntry{pin("p1"), pin("p2")}, 2, false},
		{"a pin and a standalone source at its identity", []config.SourceEntry{pin("p1"), operator}, 1, false},
		{"a pin and a standalone checkout at another commit", []config.SourceEntry{pin("p1"), moved}, 1, true},
		{"pins the record does not name are operator sources", []config.SourceEntry{pin("p1"), pin("p2")}, 0, true},
		{"one doc source over two roots of one project", []config.SourceEntry{{Type: "docs", Paths: []string{"/r/a", "/r/b"}, Project: "svc"}}, 0, true},
		{"a doc source and an object-store source under one project", []config.SourceEntry{
			{Type: "docs", Paths: []string{"/r/a"}, Project: "svc"}, {Type: "s3", Bucket: "artifacts", Project: "svc"},
		}, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			components := semconfig.ComponentConfigs{}
			var pinned []string
			for i, e := range tc.entries {
				built, err := sourcespawn.Build(e, reconcileOpts)
				if err != nil {
					t.Fatal(err)
				}
				for name, cc := range built {
					components[name] = cc
					if i < tc.pins {
						pinned = append(pinned, name)
					}
				}
			}
			components["source-manifest"] = manifestWith(t, nil, []sourcemanifest.DiscoveredRecord{
				{Parent: "/p", Kind: "submodule", Components: pinned},
			})
			err := checkBootCollisions(context.Background(), components)
			if tc.refused != (err != nil) {
				t.Fatalf("refused = %v, want %v (err %v)", err != nil, tc.refused, err)
			}
			if err != nil && !strings.Contains(err.Error(), "refusing to boot") {
				t.Errorf("boot refusal %q does not say boot stopped", err)
			}
		})
	}
}

// spec: openspec/specs/entity-identity-safety/spec.md#Requirement: Sources that would share an entity-ID system are refused
func TestLoadAndExpandConfigRefusesSourcesSharingASystem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "semsource.json")
	body := `{"namespace":"acme","sources":[` +
		`{"type":"ast","path":"./a","project":"svc"},{"type":"ast","path":"./b","project":"svc"}]}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err := loadAndExpandConfig(context.Background(), path)
	if err == nil || !strings.Contains(err.Error(), `system "svc"`) {
		t.Fatalf("run accepted two ast sources under one project: err = %v", err)
	}
}

// spec: openspec/specs/entity-identity-safety/spec.md#Requirement: Sources that would share an entity-ID system are refused
func TestReconcileDiscoveryRefusesABranchReplacingARetainedSource(t *testing.T) {
	retainedEntry := config.SourceEntry{Type: "ast", Path: "/retained/standalone", Project: "svc-feature"}
	discoveredEntry := config.SourceEntry{Type: "ast", Path: "/discovered/worktree", Project: "svc", BranchSlug: "feature"}
	retained, err := sourcespawn.Build(retainedEntry, reconcileOpts)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	planOf := func(t *testing.T, entry config.SourceEntry) *discoveryPlan {
		t.Helper()
		plan := &discoveryPlan{desired: semconfig.ComponentConfigs{}, entries: map[string]config.SourceEntry{}}
		if err := plan.add(plan.owner("/discovered", "branch", false), entry, reconcileOpts); err != nil {
			t.Fatal(err)
		}
		return plan
	}

	t.Run("a discovered branch building a retained source's instance from another root", func(t *testing.T) {
		plan := planOf(t, discoveredEntry)
		if got, want := slices.Sorted(maps.Keys(plan.desired)), slices.Sorted(maps.Keys(retained)); !slices.Equal(got, want) {
			t.Fatalf("fixture drift: discovered %v and retained %v build different instances", got, want)
		}
		components := maps.Clone(retained)
		components["source-manifest"] = manifestWith(t, nil, nil)
		before := maps.Clone(components)
		store := &reconcileStore{components: components}
		err := reconcileDiscovery(context.Background(), store, plan, nil, reconcileOpts, logger)
		if err == nil {
			t.Fatal("a discovered branch replacing a retained source was admitted")
		}
		for _, want := range []string{"refusing to boot", "(root /retained/standalone)", "(root /discovered/worktree)"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("refusal %q does not name %q", err, want)
			}
		}
		if len(store.puts)+len(store.dels) != 0 {
			t.Errorf("a refused discovery wrote puts=%v deletes=%v", store.puts, store.dels)
		}
		for name, want := range before {
			if got := store.components[name]; !got.Equal(want) {
				t.Errorf("%s changed: %s, want %s", name, got.Config, want.Config)
			}
		}
	})

	t.Run("a planned source building a retained instance under another system", func(t *testing.T) {
		// Discovery plans no object-store source today; the pair is the one
		// whose instance names meet across systems (bucket b-x versus
		// bucket b, prefix x), driven through boot's discovery check.
		retainedOther, err := sourcespawn.Build(config.SourceEntry{Type: "s3", Bucket: "b-x"}, reconcileOpts)
		if err != nil {
			t.Fatal(err)
		}
		plan := planOf(t, config.SourceEntry{Type: "s3", Bucket: "b", Prefix: "x"})
		if got, want := slices.Sorted(maps.Keys(plan.desired)), slices.Sorted(maps.Keys(retainedOther)); !slices.Equal(got, want) {
			t.Fatalf("fixture drift: planned %v and retained %v build different instances", got, want)
		}
		components := maps.Clone(retainedOther)
		components["source-manifest"] = manifestWith(t, nil, nil)
		store := &reconcileStore{components: components}
		err = reconcileDiscovery(context.Background(), store, plan, nil, reconcileOpts, logger)
		if err == nil || !strings.Contains(err.Error(), "instance objectstore-source-b-x would be built from root b-x and from root b/x") {
			t.Fatalf("a planned source replacing a retained instance under another system: err = %v", err)
		}
		if len(store.puts)+len(store.dels) != 0 {
			t.Errorf("a refused discovery wrote puts=%v deletes=%v", store.puts, store.dels)
		}
	})

	t.Run("a refresh of the same discovered root is admitted", func(t *testing.T) {
		plan := planOf(t, discoveredEntry)
		components := maps.Clone(plan.desired)
		components["source-manifest"] = manifestWith(t, nil, []sourcemanifest.DiscoveredRecord{
			{Parent: "/discovered", Kind: "branch", Components: slices.Collect(maps.Keys(plan.desired))},
		})
		store := &reconcileStore{components: components}
		if err := reconcileDiscovery(context.Background(), store, plan, nil, reconcileOpts, logger); err != nil {
			t.Fatalf("a refresh of a discovered root was refused: %v", err)
		}
	})

	t.Run("a discovered pin and a retained standalone source", func(t *testing.T) {
		checkout, sha := pinnedCheckout(t, "pinned")
		elsewhere, _ := pinnedCheckout(t, "other")
		pinEntry := config.SourceEntry{Type: "ast", Path: "/parent/lib", Project: "github-com-acme-lib",
			Version: sha[:12], InstanceSuffix: "via-parent-lib"}
		for _, tc := range []struct {
			root    string
			refused bool
		}{{checkout, false}, {elsewhere, true}} {
			standalone, err := sourcespawn.Build(config.SourceEntry{Type: "ast", Path: tc.root,
				Project: "github-com-acme-lib", Version: sha[:12]}, reconcileOpts)
			if err != nil {
				t.Fatal(err)
			}
			plan := &discoveryPlan{desired: semconfig.ComponentConfigs{}, entries: map[string]config.SourceEntry{}}
			if err := plan.add(plan.owner("/parent", "submodule", false), pinEntry, reconcileOpts); err != nil {
				t.Fatal(err)
			}
			components := maps.Clone(standalone)
			components["source-manifest"] = manifestWith(t, nil, nil)
			store := &reconcileStore{components: components}
			err = reconcileDiscovery(context.Background(), store, plan, nil, reconcileOpts, logger)
			if tc.refused != (err != nil) {
				t.Fatalf("standalone at %s: refused = %v, want %v (err %v)", tc.root, err != nil, tc.refused, err)
			}
			if tc.refused && len(store.puts) != 0 {
				t.Errorf("a refused discovery wrote %v", store.puts)
			}
		}
	})

	t.Run("a runtime source at the discovered root is the same writer", func(t *testing.T) {
		plan := planOf(t, discoveredEntry)
		components := maps.Clone(plan.desired)
		components["source-manifest"] = manifestWith(t, nil, nil)
		store := &reconcileStore{components: components}
		if err := reconcileDiscovery(context.Background(), store, plan, nil, reconcileOpts, logger); err != nil {
			t.Fatalf("a discovered root already registered at the same root was refused: %v", err)
		}
	})
}

// One checkout discovered twice with versions V and "V." builds one instance
// under one system, but its entities would carry whichever version triple
// the last listing wrote (#645). Discovery must refuse that in either order
// before any write; an identical repeat is one source.
//
// spec: openspec/specs/entity-identity-safety/spec.md#Requirement: Sources that would share an entity-ID system are refused
func TestReconcileDiscoveryRefusesARepeatDeclaringAnotherVersion(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	entry := func(version string) config.SourceEntry {
		return config.SourceEntry{Type: "ast", Path: "/r/lib", Project: "github-com-acme-lib", Version: version}
	}
	for _, tc := range []struct {
		name          string
		first, second string
		refused       bool
	}{
		{"V then V.", "b1256521ee39", "b1256521ee39.", true},
		{"V. then V", "b1256521ee39.", "b1256521ee39", true},
		{"an identical repeat", "b1256521ee39", "b1256521ee39", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := &discoveryPlan{desired: semconfig.ComponentConfigs{}, entries: map[string]config.SourceEntry{}}
			owner := plan.owner("/r", "branch", false)
			for _, v := range []string{tc.first, tc.second} {
				if err := plan.add(owner, entry(v), reconcileOpts); err != nil {
					t.Fatal(err)
				}
			}
			if len(plan.desired) != 1 {
				t.Fatalf("precondition: both listings should build one instance, got %d", len(plan.desired))
			}
			store := &reconcileStore{components: semconfig.ComponentConfigs{"source-manifest": manifestWith(t, nil, nil)}}
			err := reconcileDiscovery(context.Background(), store, plan, nil, reconcileOpts, logger)
			if !tc.refused {
				if err != nil {
					t.Fatalf("an identical repeat was refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("a repeat declaring another version was admitted")
			}
			want := `declares project "github-com-acme-lib" version "` + tc.second + `", earlier project "github-com-acme-lib" version "` + tc.first + `"`
			if !strings.Contains(err.Error(), want) {
				t.Errorf("refusal %q does not name %q", err, want)
			}
			if len(store.puts)+len(store.dels) != 0 {
				t.Errorf("a refused discovery wrote puts=%v deletes=%v", store.puts, store.dels)
			}
		})
	}
}

// spec: openspec/specs/entity-identity-safety/spec.md#Requirement: Sources that would share an entity-ID system are refused
func TestReconcileDiscoveryRefusesSameSHAPinsIndexingOtherLanguages(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	// Pins inherit each parent's languages (internal/subwatch pinEntries).
	pin := func(parent string, langs ...string) config.SourceEntry {
		return config.SourceEntry{Type: "ast", Path: "/" + parent + "/lib", Project: "github-com-acme-lib",
			Version: "b1256521ee39", Languages: langs, InstanceSuffix: "via-" + parent + "-lib"}
	}
	for _, tc := range []struct {
		name    string
		p1, p2  []string
		refused bool
	}{
		{"parents indexing go and python", []string{"go"}, []string{"python"}, true},
		{"parents indexing the same languages", []string{"go", "python"}, []string{"python", "go"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := &discoveryPlan{desired: semconfig.ComponentConfigs{}, entries: map[string]config.SourceEntry{}}
			for parent, langs := range map[string][]string{"p1": tc.p1, "p2": tc.p2} {
				if err := plan.add(plan.owner("/"+parent, "submodule", false), pin(parent, langs...), reconcileOpts); err != nil {
					t.Fatal(err)
				}
			}
			store := &reconcileStore{components: semconfig.ComponentConfigs{"source-manifest": manifestWith(t, nil, nil)}}
			before := maps.Clone(store.components)
			err := reconcileDiscovery(context.Background(), store, plan, nil, reconcileOpts, logger)
			if !tc.refused {
				if err != nil {
					t.Fatalf("same-SHA, same-language pins refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("same-SHA pins indexing different languages were admitted")
			}
			for _, want := range []string{"refusing to boot", "(root /p1/lib)", "(root /p2/lib)", "indexes [go]", "indexes [python]"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q does not name %q", err, want)
				}
			}
			if len(store.puts)+len(store.dels) != 0 {
				t.Errorf("a refused discovery wrote puts=%v deletes=%v", store.puts, store.dels)
			}
			if got := store.components["source-manifest"]; !got.Equal(before["source-manifest"]) {
				t.Errorf("a refused discovery rewrote the manifest: %s", got.Config)
			}
		})
	}
}

// spec: openspec/specs/entity-identity-safety/spec.md#Requirement: Sources that would share an entity-ID system are refused
func TestRemovedDiscoveredNameCannotBeTakenOverAcrossBoots(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	plan := func(t *testing.T) *discoveryPlan {
		t.Helper()
		p := &discoveryPlan{desired: semconfig.ComponentConfigs{}, entries: map[string]config.SourceEntry{}}
		entry := config.SourceEntry{Type: "ast", Path: "/discovered/worktree", Project: "svc", BranchSlug: "feature"}
		if err := p.add(p.owner("/discovered", "branch", false), entry, reconcileOpts); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const name = "ast-source-svc-feature"
	store := &reconcileStore{components: semconfig.ComponentConfigs{"source-manifest": manifestWith(t, nil, nil)}}

	// Boot 1 discovers the worktree; the record owns the name.
	if err := reconcileDiscovery(ctx, store, plan(t), nil, reconcileOpts, logger); err != nil {
		t.Fatalf("boot 1: %v", err)
	}
	discovered, ok := store.components[name]
	if !ok {
		t.Fatalf("fixture drift: boot 1 admitted %v, not %s", slices.Sorted(maps.Keys(store.components)), name)
	}
	// An operator removes it: the envelope is disabled and the name kept.
	if err := sourcespawn.Remove(ctx, name, store); err != nil {
		t.Fatalf("remove: %v", err)
	}
	removed := store.components[name]
	// add_source from another root under the same name is refused.
	_, err := sourcespawn.AddWithChecker(ctx, config.SourceEntry{Type: "ast", Path: "/retained/standalone", Project: "svc-feature"},
		store, nil, reconcileOpts)
	if sourcespawn.CodeOf(err) != sourcespawn.CodeValidationFailed || !strings.Contains(err.Error(), "/discovered/worktree") {
		t.Fatalf("a takeover of a discovered name was not refused naming the discovered root: %v", err)
	}
	if got := store.components[name]; !got.Equal(removed) {
		t.Fatalf("a refused add changed %s: %s", name, got.Config)
	}

	// Boot 2 rediscovers the worktree: the removal stands and nothing is
	// written over the name.
	store.puts = nil
	if err := reconcileDiscovery(ctx, store, plan(t), nil, reconcileOpts, logger); err != nil {
		t.Fatalf("boot 2: %v", err)
	}
	if slices.Contains(store.puts, name) {
		t.Errorf("boot 2 wrote %s over the operator's removal", name)
	}
	got := store.components[name]
	if got.Enabled || !strings.Contains(string(got.Config), "/discovered/worktree") || string(got.Config) != string(discovered.Config) {
		t.Errorf("boot 2 left %s as enabled=%v %s, want the removed discovered source", name, got.Enabled, got.Config)
	}
}

// pinnedCheckout is a git repository in a temp dir with one commit whose
// message is msg (distinct messages give distinct commits), and its SHA.
func pinnedCheckout(t *testing.T, msg string) (dir, sha string) {
	t.Helper()
	dir = t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@e.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", msg)
	return dir, git("rev-parse", "HEAD")
}

// spec: openspec/specs/entity-identity-safety/spec.md#Requirement: Sources that would share an entity-ID system are refused
func TestDiscoveryRefusesPinsOfOneInstanceFromDifferentParents(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	lib, _ := pinnedCheckout(t, "lib")
	parent := func(t *testing.T) string {
		t.Helper()
		dir, _ := pinnedCheckout(t, "parent")
		runGit(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", lib, "lib")
		runGit(t, dir, "commit", "-q", "-m", "link lib")
		return dir
	}
	for _, tc := range []struct {
		name               string
		project1, project2 string
		langs1, langs2     string
		refused            bool
		astPins            int // ast pin components persisted when admitted
	}{
		{"one project, go and python", "same-parent", "same-parent", `["go"]`, `["python"]`, true, 0},
		// One SHA and parse scope from two parents: one entity-ID space, but
		// each parent builds its own instance name (#914), so two components.
		{"one project, the same languages", "same-parent", "same-parent", `["go"]`, `["go"]`, false, 2},
		{"two projects, the same languages", "parent-a", "parent-b", `["go"]`, `["go"]`, false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := parent(t), parent(t)
			path := filepath.Join(t.TempDir(), "semsource.json")
			body := `{"namespace":"acme","sources":[` +
				`{"type":"git","path":"` + a + `","project":"` + tc.project1 + `","languages":` + tc.langs1 + `},` +
				`{"type":"git","path":"` + b + `","project":"` + tc.project2 + `","languages":` + tc.langs2 + `}]}`
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			// The file check skips git parents; discovery is where the pins meet.
			cfg, expand, err := loadAndExpandConfig(ctx, path)
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			opts := sourcespawn.Options{Org: cfg.Namespace, WorkspaceDir: cfg.WorkspaceDir}
			plan, err := planDiscovery(ctx, cfg, expand, opts)
			if err != nil {
				t.Fatalf("plan: %v", err)
			}
			store := &reconcileStore{components: semconfig.ComponentConfigs{"source-manifest": manifestWith(t, nil, nil)}}
			before := maps.Clone(store.components)
			err = reconcileDiscovery(ctx, store, plan, nil, opts, logger)
			if !tc.refused {
				if err != nil {
					t.Fatalf("pins of one SHA and parse scope refused: %v", err)
				}
				pins := 0
				for name, cc := range store.components {
					if cc.Name == "ast-source" && strings.Contains(name, "-via-") {
						pins++
					}
				}
				if pins != tc.astPins {
					t.Errorf("ast pins persisted = %d, want %d", pins, tc.astPins)
				}
				return
			}
			if err == nil {
				t.Fatal("pins of one instance from two parents with different languages were admitted")
			}
			for _, want := range []string{"refusing to boot", "(root " + filepath.Join(a, "lib") + ")",
				"(root " + filepath.Join(b, "lib") + ")", "indexes [go]", "indexes [python]"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q does not name %q", err, want)
				}
			}
			if len(store.puts)+len(store.dels) != 0 {
				t.Errorf("a refused discovery wrote puts=%v deletes=%v", store.puts, store.dels)
			}
			if got := store.components["source-manifest"]; !got.Equal(before["source-manifest"]) {
				t.Errorf("a refused discovery rewrote the manifest: %s", got.Config)
			}
		})
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@e.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
