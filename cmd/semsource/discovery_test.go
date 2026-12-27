package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	semconfig "github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/sourcespawn"
	"github.com/c360studio/semsource/internal/testutil"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
	"github.com/c360studio/semsource/workspace"
)

type reconcileStore struct {
	components semconfig.ComponentConfigs
	puts, dels []string
}

func (s *reconcileStore) GetConfig() *semconfig.SafeConfig {
	return semconfig.NewSafeConfig(&semconfig.Config{Components: s.components})
}

func (s *reconcileStore) PutComponentToKV(_ context.Context, name string, cfg types.ComponentConfig) error {
	s.puts = append(s.puts, name)
	s.components[name] = cfg
	return nil
}

func (s *reconcileStore) DeleteComponentFromKV(_ context.Context, name string) error {
	s.dels = append(s.dels, name)
	delete(s.components, name)
	return nil
}

var reconcileOpts = sourcespawn.Options{Org: "acme"}

// docComponent builds the docs component sourcespawn makes for /r/<slug>,
// whose instance name is doc-source-<slug>.
func docComponent(t *testing.T, slug string) (string, config.SourceEntry, types.ComponentConfig) {
	t.Helper()
	entry := config.SourceEntry{Type: "docs", Paths: []string{"/r/" + slug}}
	built, err := sourcespawn.Build(entry, reconcileOpts)
	if err != nil || len(built) != 1 {
		t.Fatalf("build %s: %v %v", slug, built, err)
	}
	for name, cc := range built {
		return name, entry, cc
	}
	return "", entry, types.ComponentConfig{}
}

func manifestOf(t *testing.T, s *reconcileStore) sourcemanifest.Config {
	t.Helper()
	var m sourcemanifest.Config
	if err := json.Unmarshal(s.components["source-manifest"].Config, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func recordOf(t *testing.T, s *reconcileStore) []sourcemanifest.DiscoveredRecord {
	t.Helper()
	return manifestOf(t, s).Discovered
}

func manifestWith(t *testing.T, sources []sourcemanifest.ManifestSource, record []sourcemanifest.DiscoveredRecord) types.ComponentConfig {
	t.Helper()
	raw, err := json.Marshal(sourcemanifest.Config{Namespace: "acme", Sources: sources, Discovered: record})
	if err != nil {
		t.Fatal(err)
	}
	return types.ComponentConfig{Name: "source-manifest", Type: types.ComponentTypeProcessor, Enabled: true, Config: raw}
}

// TestReconcileDiscovery pins task 3.2 against the ownership record: a
// discovered component that is missing is put; a recorded one nothing
// discovers any more is deleted, including one whose parent left the
// configuration; a runtime-disabled one is neither re-enabled nor deleted
// (Q1); a failed parent's recorded names are kept and recorded again; a
// file-generated or unrecorded component is untouched, even one whose name a
// branch could have produced; and the record and manifest are rewritten.
func TestReconcileDiscovery(t *testing.T) {
	newName, newEntry, _ := docComponent(t, "new")
	staleName, staleEntry, staleCC := docComponent(t, "stale")
	goneName, goneEntry, goneCC := docComponent(t, "gone")
	offName, offEntry, offCC := docComponent(t, "off")
	keptName, _, keptCC := docComponent(t, "kept")
	fileName, _, fileCC := docComponent(t, "filegen")
	sibling := "git-source-github-com-acme-app-v2" // a branch "v2" of acme/app would build this name
	disabled := offCC
	disabled.Enabled = false

	prev := []sourcemanifest.DiscoveredRecord{
		{Parent: "/r/a", Kind: "branch", Components: []string{fileName, offName, staleName}},
		{Parent: "/r/b", Kind: "submodule", Components: []string{keptName}},
		{Parent: "/r/removed", Kind: "branch", Components: []string{goneName}},
	}
	store := &reconcileStore{components: semconfig.ComponentConfigs{
		"source-manifest": manifestWith(t, []sourcemanifest.ManifestSource{
			sourcemanifest.ManifestSourceFromEntry(staleEntry), sourcemanifest.ManifestSourceFromEntry(goneEntry),
		}, prev),
		staleName: staleCC, goneName: goneCC, offName: disabled, keptName: keptCC, fileName: fileCC, sibling: staleCC,
	}}
	plan := &discoveryPlan{desired: semconfig.ComponentConfigs{}, entries: map[string]config.SourceEntry{}}
	a := plan.owner("/r/a", "branch", false)
	plan.owner("/r/b", "submodule", true)
	for _, entry := range []config.SourceEntry{newEntry, offEntry} {
		if err := plan.add(a, entry, reconcileOpts); err != nil {
			t.Fatal(err)
		}
	}
	file := semconfig.ComponentConfigs{fileName: fileCC}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	if err := reconcileDiscovery(context.Background(), store, plan, file, reconcileOpts, logger); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(store.puts, []string{"source-manifest", newName, "source-manifest"}) {
		t.Errorf("puts = %v; want the pending record, the new component, then the manifest", store.puts)
	}
	slices.Sort(store.dels)
	if want := slices.Sorted(slices.Values([]string{staleName, goneName})); !slices.Equal(store.dels, want) {
		t.Errorf("deletes = %v; want the stale and the removed parent's components %v", store.dels, want)
	}
	if store.components[offName].Enabled {
		t.Error("a runtime-disabled discovered component was re-enabled")
	}
	for _, name := range []string{keptName, fileName, sibling} {
		if _, ok := store.components[name]; !ok {
			t.Errorf("%s was removed; want it untouched", name)
		}
	}
	wantRecord := []sourcemanifest.DiscoveredRecord{
		{Parent: "/r/a", Kind: "branch", Components: slices.Sorted(slices.Values([]string{newName, offName}))},
		{Parent: "/r/b", Kind: "submodule", Components: []string{keptName}},
	}
	if got := recordOf(t, store); !reflect.DeepEqual(got, wantRecord) {
		t.Errorf("record = %+v; want %+v", got, wantRecord)
	}
	var paths []string
	for _, src := range manifestOf(t, store).Sources {
		paths = append(paths, src.Paths...)
	}
	if !slices.Equal(paths, []string{"/r/new"}) {
		t.Errorf("manifest sources = %v; want only the new entry", paths)
	}

	store.puts, store.dels = nil, nil
	if err := reconcileDiscovery(context.Background(), store, plan, file, reconcileOpts, logger); err != nil {
		t.Fatal(err)
	}
	if len(store.puts)+len(store.dels) != 0 {
		t.Errorf("a second reconcile wrote puts=%v deletes=%v; want none", store.puts, store.dels)
	}
}

// TestPlanDiscovery_RemoteCloneComponentStays: a remote multi-branch source
// always admits its clone component, so a checkout whose remote has no
// matching branch keeps ingesting the default branch (owner ruling
// 2026-11-18), and its runtime watch lists that remote (#303).
//
// spec: source-discovery / Discovery failures are typed status and never fail boot
// spec: source-discovery / The runtime check lists a remote multi-branch source from the remote at its own interval
func TestPlanDiscovery_RemoteCloneComponentStays(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	served := t.TempDir()
	testutil.InitGitRepo(t, filepath.Join(served, "acme", "app"), "main")
	src := config.SourceEntry{Type: "repo", URL: testutil.ServeGitRepos(t, served) + "/acme/app", Branches: []string{"feature/*"}}
	cfg := &config.Config{Namespace: "acme", WorkspaceDir: t.TempDir(), Sources: []config.SourceEntry{src}}
	if _, err := workspace.EnsureRepo(context.Background(), src.URL, "", cfg.WorkspaceDir); err != nil {
		t.Fatal(err)
	}
	expand, err := config.ExpandRepoSources(context.Background(), cfg.Sources, cfg.WorkspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	if expand.Discovery[0].State != config.DiscoveryOK || len(expand.Watchers[0].Entries) != 0 {
		t.Fatalf("expansion = %+v; want ok with no matching branch", expand.Discovery[0])
	}
	plan, err := planDiscovery(context.Background(), cfg, expand, reconcileOpts)
	if err != nil {
		t.Fatal(err)
	}
	for name := range instanceNames([]config.SourceEntry{config.ParentCloneEntry(src)}, reconcileOpts) {
		if _, ok := plan.desired[name]; !ok {
			t.Errorf("clone component %s not admitted with the checkout present", name)
		}
	}
	if len(plan.watches) == 0 || plan.watches[0].URL != src.URL {
		t.Errorf("watches = %+v; want the branch watch to carry the remote URL", plan.watches)
	}
}

// TestReconcileDiscovery_RemoteOriginMismatchKeepsBranches: a remote source
// whose checkout was cloned from another repository under the same slug
// (widgets-core for widgets_core) is listing_failed at boot; the branch
// components an earlier boot admitted are kept and recorded again, and
// nothing is fetched into the checkout.
//
// spec: source-discovery / Boot discovers a remote multi-branch source's branches from the remote
func TestReconcileDiscovery_RemoteOriginMismatchKeepsBranches(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	served := t.TempDir()
	for _, name := range []string{"widgets-core", "widgets_core"} {
		upstream := filepath.Join(served, "acme", name)
		testutil.InitGitRepo(t, upstream, "main")
		testutil.Git(t, upstream, "branch", "feature/a")
	}
	base := testutil.ServeGitRepos(t, served)
	src := config.SourceEntry{Type: "repo", URL: base + "/acme/widgets_core", Branches: []string{"feature/*"}}
	cfg := &config.Config{Namespace: "acme", WorkspaceDir: t.TempDir(), Sources: []config.SourceEntry{src}}
	checkout, err := workspace.EnsureRepo(context.Background(), base+"/acme/widgets-core", "", cfg.WorkspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	expand, err := config.ExpandRepoSources(context.Background(), cfg.Sources, cfg.WorkspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	if expand.Discovery[0].State != config.DiscoveryListingFailed {
		t.Fatalf("state = %+v; want listing_failed", expand.Discovery[0])
	}

	kept := semconfig.ComponentConfigs{}
	for _, entry := range config.BranchEntries(src, workspace.BranchState{Branch: "feature/a", Slug: "feature-a",
		WorktreePath: filepath.Join(expand.Watchers[0].WorktreeBase, "feature-a")}) {
		built, err := sourcespawn.Build(entry, reconcileOpts)
		if err != nil {
			t.Fatal(err)
		}
		maps.Copy(kept, built)
	}
	recorded := slices.Sorted(maps.Keys(kept))
	kept["source-manifest"] = manifestWith(t, nil, []sourcemanifest.DiscoveredRecord{
		{Parent: src.URL, Kind: "branch", Components: recorded},
	})
	store := &reconcileStore{components: maps.Clone(kept)}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := admitDiscovered(context.Background(), cfg, expand, semconfig.ComponentConfigs{}, store, logger); err != nil {
		t.Fatal(err)
	}
	if len(store.dels) != 0 {
		t.Errorf("deleted %v; want the admitted branch kept", store.dels)
	}
	record := recordOf(t, store)
	if len(record) != 1 {
		t.Fatalf("record = %+v; want one parent", record)
	}
	for _, name := range recorded {
		if !slices.Contains(record[0].Components, name) {
			t.Errorf("record %v lacks %s; want the branch components recorded again", record[0].Components, name)
		}
	}
	if _, err := os.Stat(filepath.Join(checkout, ".git", "FETCH_HEAD")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("FETCH_HEAD exists (err %v); want nothing fetched", err)
	}
}

// failingPutStore fails every component put after the first n.
type failingPutStore struct {
	*reconcileStore
	n int
}

func (s *failingPutStore) PutComponentToKV(ctx context.Context, name string, cfg types.ComponentConfig) error {
	if s.n == 0 {
		return errors.New("kv unavailable")
	}
	s.n--
	return s.reconcileStore.PutComponentToKV(ctx, name, cfg)
}

// TestReconcileDiscovery_PartialFailureLeavesNoUnrecordedName: a boot that
// fails after putting a discovered component has already recorded it, so a
// later boot that no longer discovers it retires it.
func TestReconcileDiscovery_PartialFailureLeavesNoUnrecordedName(t *testing.T) {
	aName, aEntry, _ := docComponent(t, "a")
	_, bEntry, _ := docComponent(t, "b")
	inner := &reconcileStore{components: semconfig.ComponentConfigs{"source-manifest": manifestWith(t, nil, nil)}}
	plan := &discoveryPlan{desired: semconfig.ComponentConfigs{}, entries: map[string]config.SourceEntry{}}
	o := plan.owner("/r", "branch", false)
	for _, entry := range []config.SourceEntry{aEntry, bEntry} {
		if err := plan.add(o, entry, reconcileOpts); err != nil {
			t.Fatal(err)
		}
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	// The pending-record write and one component put succeed, the next fails.
	if err := reconcileDiscovery(context.Background(), &failingPutStore{inner, 2}, plan, nil, reconcileOpts, logger); err == nil {
		t.Fatal("want the failed put to fail the reconcile")
	}
	recorded := map[string]bool{}
	for _, r := range recordOf(t, inner) {
		for _, name := range r.Components {
			recorded[name] = true
		}
	}
	for name := range inner.components {
		if name != "source-manifest" && !recorded[name] {
			t.Errorf("%s was put but no record names it", name)
		}
	}
	if !recorded[aName] {
		t.Errorf("record = %+v; want both pending names recorded before the puts", recordOf(t, inner))
	}
}

// TestReconcileDiscovery_SkippedBranchKeepsItsComponents: a branch whose
// worktree could not be created this boot keeps the components recorded for
// it, rather than being retired on a transient git error.
func TestReconcileDiscovery_SkippedBranchKeepsItsComponents(t *testing.T) {
	repo := t.TempDir()
	src := config.SourceEntry{Type: "repo", Path: repo, Branches: []string{"feature/*"}}
	base := filepath.Join(filepath.Dir(repo), ".semsource-worktrees")
	kept := semconfig.ComponentConfigs{}
	for _, entry := range config.BranchEntries(src, workspace.BranchState{Branch: "feature/a", Slug: "feature-a", WorktreePath: filepath.Join(base, "feature-a")}) {
		built, err := sourcespawn.Build(entry, reconcileOpts)
		if err != nil {
			t.Fatal(err)
		}
		maps.Copy(kept, built)
	}
	// A branch admitted earlier from an external worktree: its names derive
	// from that path, which nothing in this boot can rebuild.
	externalName, _, externalCC := docComponent(t, "custom-external")
	kept[externalName] = externalCC
	kept["source-manifest"] = manifestWith(t, nil, []sourcemanifest.DiscoveredRecord{
		{Parent: repo, Kind: "branch", Components: slices.Sorted(maps.Keys(kept))},
	})
	expand := &config.ExpandResult{
		Watchers:  []config.BranchWatcherRef{{RepoPath: repo, WorktreeBase: base, Source: src}},
		Discovery: []config.DiscoveryState{{Source: repo, Kind: "branch", State: config.DiscoveryOK, Skipped: []string{"feature/a"}}},
	}
	plan, err := planDiscovery(context.Background(), &config.Config{Namespace: "acme"}, expand, reconcileOpts)
	if err != nil {
		t.Fatal(err)
	}
	store := &reconcileStore{components: maps.Clone(kept)}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := reconcileDiscovery(context.Background(), store, plan, nil, reconcileOpts, logger); err != nil {
		t.Fatal(err)
	}
	if len(store.dels) != 0 {
		t.Errorf("deleted %v; want a skipped branch's components kept", store.dels)
	}
	if got := recordOf(t, store); len(got) != 1 || len(got[0].Components) != len(kept)-1 {
		t.Errorf("record = %+v; want the skipped branch's names recorded again", got)
	}
}

// TestPlanDiscovery_CloneComponentIsNotASubmoduleParent: during an awaiting
// boot the clone component of a remote multi-branch source is a configured
// source too; it must not become a submodule parent (a non-goal), even when
// the source set submodules: false.
func TestPlanDiscovery_CloneComponentIsNotASubmoduleParent(t *testing.T) {
	off := false
	src := config.SourceEntry{Type: "repo", URL: "https://example.com/acme/app.git", Branches: []string{"feature/*"}, Submodules: &off}
	cfg := &config.Config{Namespace: "acme", WorkspaceDir: t.TempDir()}
	expand, err := config.ExpandRepoSources(context.Background(), []config.SourceEntry{src}, cfg.WorkspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Sources = expand.Sources // as loadAndExpandConfig does: holds the clone entry
	plan, err := planDiscovery(context.Background(), cfg, expand, reconcileOpts)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range plan.states {
		if st.Kind == "submodule" {
			t.Errorf("state %+v; want no submodule discovery for a multi-branch source's clone", st)
		}
	}
}

// failManifestStore fails the source-manifest put once failManifest reaches
// zero, counting down on each manifest put.
type failManifestStore struct {
	*reconcileStore
	okManifestPuts int
}

func (s *failManifestStore) PutComponentToKV(ctx context.Context, name string, cfg types.ComponentConfig) error {
	if name == "source-manifest" {
		if s.okManifestPuts == 0 {
			return errors.New("kv unavailable")
		}
		s.okManifestPuts--
	}
	return s.reconcileStore.PutComponentToKV(ctx, name, cfg)
}

// TestReconcileDiscovery_RetryRepairsTheManifest: a boot that committed its
// component puts or deletes and then failed the final manifest write leaves
// the manifest's sources and expected count wrong; the next, healthy boot
// with the same plan repairs them from the configuration in effect.
func TestReconcileDiscovery_RetryRepairsTheManifest(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	t.Run("committed puts", func(t *testing.T) {
		_, entry, _ := docComponent(t, "new")
		inner := &reconcileStore{components: semconfig.ComponentConfigs{"source-manifest": manifestWith(t, nil, nil)}}
		plan := &discoveryPlan{desired: semconfig.ComponentConfigs{}, entries: map[string]config.SourceEntry{}}
		if err := plan.add(plan.owner("/r", "branch", false), entry, reconcileOpts); err != nil {
			t.Fatal(err)
		}
		// The pending-record write succeeds, the final manifest write fails.
		if err := reconcileDiscovery(context.Background(), &failManifestStore{inner, 1}, plan, nil, reconcileOpts, logger); err == nil {
			t.Fatal("want the failed manifest write to fail the reconcile")
		}
		if err := reconcileDiscovery(context.Background(), inner, plan, nil, reconcileOpts, logger); err != nil {
			t.Fatal(err)
		}
		m := manifestOf(t, inner)
		if len(m.Sources) != 1 || m.ExpectedSourceCount != 1 {
			t.Errorf("after retry sources=%d expected_source_count=%d; want 1, 1", len(m.Sources), m.ExpectedSourceCount)
		}
	})
	t.Run("committed deletes", func(t *testing.T) {
		staleName, staleEntry, staleCC := docComponent(t, "stale")
		inner := &reconcileStore{components: semconfig.ComponentConfigs{
			"source-manifest": manifestWith(t, []sourcemanifest.ManifestSource{sourcemanifest.ManifestSourceFromEntry(staleEntry)},
				[]sourcemanifest.DiscoveredRecord{{Parent: "/r", Kind: "branch", Components: []string{staleName}}}),
			staleName: staleCC,
		}}
		plan := &discoveryPlan{desired: semconfig.ComponentConfigs{}, entries: map[string]config.SourceEntry{}}
		plan.owner("/r", "branch", false)
		if err := reconcileDiscovery(context.Background(), &failManifestStore{inner, 0}, plan, nil, reconcileOpts, logger); err == nil {
			t.Fatal("want the failed manifest write to fail the reconcile")
		}
		if _, ok := inner.components[staleName]; ok {
			t.Fatal("the stale component was not deleted before the manifest write")
		}
		if err := reconcileDiscovery(context.Background(), inner, plan, nil, reconcileOpts, logger); err != nil {
			t.Fatal(err)
		}
		if m := manifestOf(t, inner); len(m.Sources) != 0 || m.ExpectedSourceCount != 0 || len(m.Discovered) != 0 {
			t.Errorf("after retry manifest = %+v; want no sources, count 0, empty record", m)
		}
	})
}

// TestRuntimeDiscoveryPathsStayDeleted is the task 5.1 grep gate: the runtime
// branch and submodule watchers and their "capability: blocked" warnings are
// gone, and no Go file reintroduces them. Discovery happens at boot only
// (source-discovery spec). The needles are split so this file does not match.
func TestRuntimeDiscoveryPathsStayDeleted(t *testing.T) {
	needles := []string{
		"start" + "BranchWatchers", "start" + "SubmoduleWatchers",
		"publish" + "BranchComponents", "remove" + "BranchComponents",
		"subwatch" + ".New(", "parse" + "BranchPollInterval",
		"dynamic branch discovery " + "unavailable", "dynamic submodule discovery " + "unavailable",
	}
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".worktrees" || d.Name() == "node_modules" || d.Name() == ".git") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, n := range needles {
			if strings.Contains(string(body), n) {
				t.Errorf("%s reintroduces %q", path, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestReconcileDiscovery_AwaitingCheckoutKeepsBranches: a remote multi-branch
// source whose checkout is gone (a wiped workspace on a retained store) keeps
// the branch components admitted before and gets its clone placeholder back,
// so the next boot can rediscover; nothing is deleted.
func TestReconcileDiscovery_AwaitingCheckoutKeepsBranches(t *testing.T) {
	src := config.SourceEntry{Type: "repo", URL: "https://example.com/acme/app.git", Branches: []string{"feature/*"}}
	cfg := &config.Config{Namespace: "acme", WorkspaceDir: t.TempDir(), Sources: []config.SourceEntry{src}}
	expand, err := config.ExpandRepoSources(context.Background(), cfg.Sources, cfg.WorkspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	if expand.Discovery[0].State != config.DiscoveryAwaitingCheckout {
		t.Fatalf("state = %s; want awaiting_checkout", expand.Discovery[0].State)
	}
	cfg.Sources = []config.SourceEntry{src}

	kept := semconfig.ComponentConfigs{}
	entries := config.BranchEntries(src, workspace.BranchState{Branch: "feature/a", Slug: "feature-a",
		WorktreePath: filepath.Join(expand.Watchers[0].WorktreeBase, "feature-a")})
	for _, entry := range entries {
		built, err := sourcespawn.Build(entry, reconcileOpts)
		if err != nil {
			t.Fatal(err)
		}
		maps.Copy(kept, built)
	}
	kept["source-manifest"] = manifestWith(t, nil, []sourcemanifest.DiscoveredRecord{
		{Parent: src.URL, Kind: "branch", Components: slices.Sorted(maps.Keys(kept))},
	})
	store := &reconcileStore{components: maps.Clone(kept)}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	watches, err := admitDiscovered(context.Background(), cfg, expand, semconfig.ComponentConfigs{}, store, logger)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.dels) != 0 {
		t.Errorf("deleted %v; want the admitted branch kept while the checkout is missing", store.dels)
	}
	for name := range instanceNames([]config.SourceEntry{config.ParentCloneEntry(src)}, reconcileOpts) {
		if _, ok := store.components[name]; !ok {
			t.Errorf("clone placeholder %s not admitted", name)
		}
	}
	// The kept branch is not in this boot's admitted set, so the runtime
	// check must not compare against it as if it were complete.
	if len(watches) != 1 || !watches[0].Partial {
		t.Errorf("watches = %+v; want the branch watch marked partial", watches)
	}

	// A genuine first clone has nothing recorded: its watch is complete, so
	// the branches the clone brings are reported as pending additions.
	fresh := &reconcileStore{components: semconfig.ComponentConfigs{"source-manifest": manifestWith(t, nil, nil)}}
	watches, err = admitDiscovered(context.Background(), cfg, expand, semconfig.ComponentConfigs{}, fresh, logger)
	if err != nil {
		t.Fatal(err)
	}
	if len(watches) != 1 || watches[0].Partial {
		t.Errorf("first-clone watches = %+v; want a complete watch", watches)
	}
	// A second boot before the clone exists has only the clone recorded: its
	// membership is still known, so the watch stays complete and the
	// branches the clone brings are still reported pending.
	watches, err = admitDiscovered(context.Background(), cfg, expand, semconfig.ComponentConfigs{}, fresh, logger)
	if err != nil {
		t.Fatal(err)
	}
	if len(watches) != 1 || watches[0].Partial {
		t.Errorf("second pre-clone boot watches = %+v; want a complete watch", watches)
	}
}
