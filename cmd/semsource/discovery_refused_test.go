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
	"github.com/c360studio/semsource/workspace"
)

// repoWithFeatureBranch creates a repository with one commit and a
// feature/a branch, and a plain subdirectory notes/ inside it.
func repoWithFeatureBranch(t *testing.T) (top, notes string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in PATH")
	}
	top = t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"commit", "-q", "--allow-empty", "-m", "c"},
		{"branch", "feature/a"},
	} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = top
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	notes = filepath.Join(top, "notes")
	if err := os.Mkdir(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	return top, notes
}

// branchChildren builds the components discovery admitted for feature/a of
// src when its worktree was created beside src's path, as a build before
// #507 did for a subdirectory: the worktree is the enclosing checkout's.
func branchChildren(t *testing.T, src config.SourceEntry) semconfig.ComponentConfigs {
	t.Helper()
	wt := filepath.Join(filepath.Dir(src.Path), ".semsource-worktrees", "feature-a")
	out := semconfig.ComponentConfigs{}
	for _, entry := range config.BranchEntries(src, workspace.BranchState{Branch: "feature/a", Slug: "feature-a", WorktreePath: wt}) {
		built, err := sourcespawn.Build(entry, reconcileOpts)
		if err != nil {
			t.Fatal(err)
		}
		maps.Copy(out, built)
	}
	return out
}

// TestAdmitDiscovered_RefusedParentRetiresItsSoleChildren: a store kept from
// a build before #507 can record branch children that discovery under a
// subdirectory admitted for the enclosing repository. Boot reports the parent
// `refused` and removes those children from the configuration the service
// manager starts, unless the lookup could not be confirmed, the file
// generates the component, or another parent keeps it (#507 review round 2).
//
// spec: source-discovery / A confirmed refusal retires the refused parent's sole components
func TestAdmitDiscovered_RefusedParentRetiresItsSoleChildren(t *testing.T) {
	top, notes := repoWithFeatureBranch(t)
	physicalTop, err := filepath.EvalSymlinks(top)
	if err != nil {
		t.Fatal(err)
	}
	unlistable := t.TempDir() // no repository here or above it

	type boot struct {
		state      string
		components semconfig.ComponentConfigs
		record     []sourcemanifest.DiscoveredRecord
		children   []string
		errText    string
	}
	run := func(t *testing.T, parent string, file func([]string) semconfig.ComponentConfigs, other string) boot {
		t.Helper()
		src := config.SourceEntry{Type: "repo", Path: parent, Branches: []string{"feature/*"}}
		children := branchChildren(t, src)
		names := slices.Sorted(maps.Keys(children))
		record := []sourcemanifest.DiscoveredRecord{{Parent: parent, Kind: "branch", Components: names}}
		cfg := &config.Config{Namespace: "acme", WorkspaceDir: t.TempDir(), Sources: []config.SourceEntry{src}}
		if other != "" {
			// Another parent whose listing fails keeps what it recorded,
			// which includes the first child.
			cfg.Sources = append(cfg.Sources, config.SourceEntry{Type: "repo", Path: other, Branches: []string{"feature/*"}})
			record = append(record, sourcemanifest.DiscoveredRecord{Parent: other, Kind: "branch", Components: names[:1]})
		}
		kept := maps.Clone(children)
		kept["source-manifest"] = manifestWith(t, nil, record)
		expand, err := config.ExpandRepoSources(context.Background(), cfg.Sources, cfg.WorkspaceDir)
		if err != nil {
			t.Fatalf("expansion failed boot: %v", err)
		}
		var generated semconfig.ComponentConfigs
		if file != nil {
			generated = file(names)
		}
		store := &reconcileStore{components: maps.Clone(kept)}
		watches, err := admitDiscovered(context.Background(), cfg, expand, generated, store,
			slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatalf("boot failed: %v", err)
		}
		return boot{
			state:      watches[0].State,
			errText:    watches[0].Error,
			components: store.GetConfig().Get().Components,
			record:     recordOf(t, store),
			children:   names,
		}
	}
	present := func(b boot) []string {
		var out []string
		for _, name := range b.children {
			if _, ok := b.components[name]; ok {
				out = append(out, name)
			}
		}
		return out
	}
	recorded := func(b boot, parent string) []string {
		for _, r := range b.record {
			if r.Parent == parent {
				return r.Components
			}
		}
		return nil
	}

	t.Run("a confirmed subdirectory is refused and its children do not start", func(t *testing.T) {
		b := run(t, notes, nil, "")
		if b.state != "refused" || !strings.Contains(b.errText, physicalTop) {
			t.Errorf("state = %q, error %q; want refused naming %s", b.state, b.errText, physicalTop)
		}
		if got := present(b); len(got) != 0 {
			t.Errorf("components the service manager starts include %v; want none of the 4 recorded children", got)
		}
		if got := recorded(b, notes); len(got) != 0 {
			t.Errorf("next record names %v for the refused parent; want none", got)
		}
	})

	t.Run("an unlistable path that is not a mismatch keeps them", func(t *testing.T) {
		b := run(t, unlistable, nil, "")
		if b.state != config.DiscoveryListingFailed {
			t.Errorf("state = %q; want listing_failed", b.state)
		}
		if got := present(b); len(got) != 4 {
			t.Errorf("kept %v; want all 4 recorded children", got)
		}
	})

	t.Run("a top level that cannot be confirmed keeps them", func(t *testing.T) {
		// A git that names a top level which does not exist when stat'd,
		// as when the checkout moves between the probe and the stat.
		bin := t.TempDir()
		stub := "#!/bin/sh\necho /nonexistent-507/top\n"
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(stub), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
		b := run(t, notes, nil, "")
		if b.state != config.DiscoveryListingFailed || !strings.Contains(b.errText, "/nonexistent-507/top") {
			t.Errorf("state = %q, error %q; want listing_failed naming the reported top level", b.state, b.errText)
		}
		if got := present(b); len(got) != 4 {
			t.Errorf("kept %v; want all 4 recorded children", got)
		}
	})

	t.Run("a component the file also generates stays", func(t *testing.T) {
		b := run(t, notes, func(names []string) semconfig.ComponentConfigs {
			return semconfig.ComponentConfigs{names[0]: {}}
		}, "")
		if b.state != "refused" {
			t.Errorf("state = %q; want refused", b.state)
		}
		if got := present(b); !slices.Equal(got, b.children[:1]) {
			t.Errorf("present = %v; want only the file-generated %s", got, b.children[0])
		}
	})

	t.Run("a component another parent keeps stays", func(t *testing.T) {
		b := run(t, notes, nil, unlistable)
		if b.state != "refused" {
			t.Errorf("state = %q; want refused", b.state)
		}
		if got := present(b); !slices.Equal(got, b.children[:1]) {
			t.Errorf("present = %v; want only %s, which the listing_failed parent keeps", got, b.children[0])
		}
	})

	t.Run("a refused submodule parent's children do not start", func(t *testing.T) {
		// A .gitmodules in the subdirectory made an earlier build read the
		// enclosing index's gitlinks.
		if err := os.WriteFile(filepath.Join(notes, ".gitmodules"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove(filepath.Join(notes, ".gitmodules")) })
		name, _, cc := docComponent(t, "notes-lib")
		cfg := &config.Config{Namespace: "acme", WorkspaceDir: t.TempDir(),
			Sources: []config.SourceEntry{{Type: "git", Path: notes}}}
		store := &reconcileStore{components: semconfig.ComponentConfigs{name: cc,
			"source-manifest": manifestWith(t, nil, []sourcemanifest.DiscoveredRecord{{Parent: notes, Kind: "submodule", Components: []string{name}}})}}
		expand, err := config.ExpandRepoSources(context.Background(), cfg.Sources, cfg.WorkspaceDir)
		if err != nil {
			t.Fatal(err)
		}
		watches, err := admitDiscovered(context.Background(), cfg, expand, nil, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatalf("boot failed: %v", err)
		}
		if len(watches) != 1 || watches[0].Kind != "submodule" || watches[0].State != "refused" {
			t.Fatalf("watches = %+v; want one refused submodule parent", watches)
		}
		if _, ok := store.GetConfig().Get().Components[name]; ok {
			t.Errorf("%s still starts; want it retired with its refused parent", name)
		}
	})
}
